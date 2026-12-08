package editor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const gitPatchSizeLimit = 32 << 20

type gitPatchSource struct {
	root, base, revision, scope string
	paths                       []string
}

type gitPatchFile struct {
	path, added, deleted string
}

type gitPatchData struct {
	text, problem string
	files         []gitPatchFile
	mapping       gitPatchMapping
	unchecked     map[string]bool
	selected      []string
}

type gitPatchMapping struct {
	strip     int
	directory string
}

func parseGitPatchMapping(strip, directory string) (gitPatchMapping, error) {
	depth, err := strconv.ParseUint(strings.TrimSpace(strip), 10, 31)
	if err != nil {
		return gitPatchMapping{}, errors.New(uiText("剥离层数必须是非负整数"))
	}
	directory = strings.ReplaceAll(strings.TrimSpace(directory), "\\", "/")
	if directory != "" {
		if !filepath.IsLocal(filepath.FromSlash(directory)) || strings.ContainsAny(directory, ":\x00\r\n") ||
			slices.Contains(strings.Split(directory, "/"), "..") {
			return gitPatchMapping{}, errors.New(uiText("目标目录必须是仓库内的相对路径"))
		}
		directory = path.Clean(directory)
		if directory == "." {
			directory = ""
		}
	}
	return gitPatchMapping{strip: int(depth), directory: directory}, nil
}

func (m gitPatchMapping) args(options ...string) []string {
	args := []string{"apply", "-p" + strconv.Itoa(m.strip)}
	if m.directory != "" {
		args = append(args, "--directory="+m.directory)
	}
	args = append(args, options...)
	return append(args, "-")
}

func createGitPatch(ctx context.Context, git string, source gitPatchSource) (string, error) {
	root := source.root
	args := []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "--binary", "--full-index", "--find-renames", "--src-prefix=a/", "--dst-prefix=b/"}
	var environment []string
	if source.revision != "" {
		target, err := gitBranchCommit(ctx, git, root, source.revision)
		if err != nil {
			return "", err
		}
		base := source.base
		if base != "" {
			base, err = gitBranchCommit(ctx, git, root, base)
			if err != nil {
				return "", err
			}
		} else {
			parents, err := runGitCommand(ctx, git, root, "rev-list", "--parents", "-n", "1", target, "--")
			if err != nil {
				return "", err
			}
			if fields := strings.Fields(parents); len(fields) > 1 {
				base = fields[1]
			}
		}
		if base == "" {
			// diff-tree understands a root commit without hardcoding a hash algorithm.
			args[0] = "diff-tree"
			args = append(args, "--root", "--no-commit-id", "-p", "-r", target)
		} else {
			args = append(args, base, target)
		}
		args = append(args, "--")
		if source.scope != "" {
			relative, err := filepath.Rel(root, source.scope)
			if err != nil || !filepath.IsLocal(relative) {
				return "", errors.New(uiText("Git 路径不属于当前仓库"))
			}
			args = append(args, filepath.ToSlash(relative))
		}
	} else {
		status, err := readGitStatus(ctx, git, root)
		if err != nil {
			return "", err
		}
		if status.hasConflicts() {
			return "", errors.New(uiText("请先解决冲突再导出工作区补丁"))
		}
		var paths []string
		for _, change := range status.changes {
			// A newly staged file deleted again on disk has no net disk change.
			if change.status == "AD" || len(source.paths) != 0 &&
				!slices.Contains(source.paths, change.path) && !slices.Contains(source.paths, change.original) {
				continue
			}
			paths = append(paths, change.paths()...)
		}
		if len(paths) == 0 {
			return "", errors.New(uiText("没有可导出的 Git 变更"))
		}
		temp, err := os.MkdirTemp("", "editorx-patch-index-")
		if err != nil {
			return "", err
		}
		defer os.Remove(temp)
		index := filepath.Join(temp, "index")
		defer os.Remove(index)
		environment = []string{"GIT_INDEX_FILE=" + index}
		base := "--empty"
		if status.hasCommit {
			base, err = gitBranchCommit(ctx, git, root, "HEAD")
			if err != nil {
				return "", err
			}
		}
		if _, err := runGitCommandEnvironment(ctx, git, root, "", 4<<20, environment, "read-tree", base); err != nil {
			return "", err
		}
		if _, err := runGitCommandEnvironment(ctx, git, root, strings.Join(paths, "\x00")+"\x00", 4<<20, environment,
			"add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			return "", err
		}
		args = append(args, "--cached")
		if status.hasCommit {
			args = append(args, base)
		}
		args = append(args, "--")
	}
	patch, err := runGitCommandEnvironment(ctx, git, root, "", gitPatchSizeLimit, environment, args...)
	if err == nil && patch == "" {
		err = errors.New(uiText("没有可导出的 Git 变更"))
	}
	return patch, err
}

func readGitPatch(ctx context.Context, root, path string, mapping gitPatchMapping, previous gitPatchData, unchecked map[string]bool) (gitPatchData, error) {
	var data gitPatchData
	info, err := os.Stat(path)
	if err != nil {
		return data, err
	}
	if !info.Mode().IsRegular() {
		return data, errors.New(uiText("请选择普通的补丁文件"))
	}
	file, err := os.Open(path)
	if err != nil {
		return data, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, gitPatchSizeLimit+1))
	if err != nil {
		return data, err
	}
	return checkGitPatch(ctx, root, string(content), mapping, previous, unchecked)
}

func checkGitPatch(ctx context.Context, root, content string, mapping gitPatchMapping, previous gitPatchData, unchecked map[string]bool) (gitPatchData, error) {
	data := gitPatchData{mapping: mapping}
	if len(content) > gitPatchSizeLimit {
		return data, fmt.Errorf(uiText("补丁超过 %d MiB"), gitPatchSizeLimit>>20)
	}
	data.text = strings.TrimPrefix(content, "\uFEFF")
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return data, err
	}
	data.files, err = readGitPatchFiles(ctx, git, root, data.text, mapping, nil)
	if err != nil {
		return data, err
	}
	data.unchecked = make(map[string]bool)
	if previous.mapping == mapping {
		for _, file := range data.files {
			if unchecked[file.path] {
				data.unchecked[file.path] = true
			}
		}
	} else if previous.text == data.text && len(previous.files) == len(data.files) {
		for i, file := range data.files {
			if unchecked[previous.files[i].path] {
				data.unchecked[file.path] = true
			}
		}
	}
	data.selected = gitPatchSelectedPaths(data.files, data.unchecked)
	if len(data.selected) == 0 {
		return data, nil
	}
	filters, err := gitPatchFileFilters(ctx, git, root, data.text, mapping, data.files, data.selected)
	if err != nil {
		data.problem = err.Error()
		return data, nil
	}
	status, err := readGitStatus(ctx, git, root)
	if err != nil {
		return data, err
	}
	if status.hasConflicts() || status.operation != "" {
		data.problem = uiText("请先完成或中止当前 Git 操作")
		return data, nil
	}
	if _, err := runGitCommandInput(ctx, git, root, data.text, 4<<20, mapping.args(append(filters, "--check", "--whitespace=nowarn")...)...); err != nil {
		data.problem = err.Error()
	}
	return data, nil
}

func readGitPatchFiles(ctx context.Context, git, root, text string, mapping gitPatchMapping, filters []string) ([]gitPatchFile, error) {
	output, err := runGitCommandInput(ctx, git, root, text, 4<<20, mapping.args(append(slices.Clone(filters), "--numstat", "-z")...)...)
	if err != nil {
		if strings.Contains(err.Error(), "No valid patches in input") {
			err = errors.New(uiText("补丁里没有可应用的文件"))
		}
		return nil, err
	}
	var files []gitPatchFile
	for entry := range strings.SplitSeq(output, "\x00") {
		fields := strings.SplitN(entry, "\t", 3)
		if len(fields) == 3 && fields[2] != "" {
			files = append(files, gitPatchFile{path: fields[2], added: fields[0], deleted: fields[1]})
		}
	}
	if len(files) == 0 {
		return nil, errors.New(uiText("补丁里没有可应用的文件"))
	}
	return files, nil
}

func gitPatchSelectedPaths(files []gitPatchFile, unchecked map[string]bool) []string {
	var paths []string
	seen := make(map[string]bool)
	for _, file := range files {
		if !unchecked[file.path] && !seen[file.path] {
			seen[file.path] = true
			paths = append(paths, file.path)
		}
	}
	return paths
}

func gitPatchFileFilters(ctx context.Context, git, root, text string, mapping gitPatchMapping, files []gitPatchFile, selected []string) ([]string, error) {
	mismatch := uiText("Git 识别的补丁目标与勾选文件不一致，请重新检查")
	want := make(map[string]bool, len(selected))
	for _, name := range selected {
		want[name] = true
	}
	all := gitPatchSelectedPaths(files, nil)
	var unchecked []string
	for _, name := range all {
		if !want[name] {
			unchecked = append(unchecked, name)
		}
	}
	if len(want) == 0 || len(all)-len(unchecked) != len(want) {
		return nil, errors.New(mismatch)
	}
	if len(unchecked) == 0 {
		return nil, nil
	}
	option, names := "--include=", selected
	if len(unchecked) < len(selected) {
		option, names = "--exclude=", unchecked
	}
	escape := strings.NewReplacer("\\", "\\\\", "*", "\\*", "?", "\\?", "[", "\\[", "]", "\\]")
	var filters []string
	for _, name := range names {
		filters = append(filters, option+escape.Replace(name))
	}
	// Git's apply filters are glob patterns even with global literal pathspecs.
	// Verify their exact mapped file list, including repeated entries and renames.
	actual, err := readGitPatchFiles(ctx, git, root, text, mapping, filters)
	if err != nil {
		return nil, err
	}
	expected := slices.DeleteFunc(slices.Clone(files), func(file gitPatchFile) bool { return !want[file.path] })
	if !slices.Equal(actual, expected) {
		return nil, errors.New(mismatch)
	}
	return filters, nil
}
