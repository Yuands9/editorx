package editor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func (p *gitRepoPlan) describeReset(ctx context.Context, git string) error {
	titles, err := runGitCommand(ctx, git, p.root, "show", "-s", "--format=%h %s", "--no-notes", p.head, p.revision, "--")
	if err != nil {
		return err
	}
	current, target, _ := strings.Cut(strings.TrimSpace(titles), "\n")
	if target == "" {
		target = current
	}
	count, err := runGitCommand(ctx, git, p.root, "rev-list", "--count", p.revision+".."+p.head, "--")
	if err != nil {
		return err
	}
	raw, err := runGitCommand(ctx, git, p.root, "diff", "--no-renames", "--name-status", "-z", p.head, p.revision, "--")
	if err != nil {
		return err
	}
	var files strings.Builder
	n := 0
	for raw != "" {
		var kind, name string
		kind, raw, _ = strings.Cut(raw, "\x00")
		name, raw, _ = strings.Cut(raw, "\x00")
		if !filepath.IsLocal(name) {
			return os.ErrInvalid
		}
		if kind == "A" || kind == "M" || kind == "D" || kind == "T" {
			p.added = append(p.added, name)
		}
		if n < 100 {
			fmt.Fprintf(&files, "\n%s  %s", kind, name)
			p.resetFiles = append(p.resetFiles, gitChange{status: kind, path: name})
		}
		n++
	}
	if n > 100 {
		files.WriteString("\n…")
	}
	p.resetCurrent, p.resetTarget = current, target
	p.resetFileCount = n
	p.resetSummary = fmt.Sprintf(uiText("移出当前分支 %s 条提交 · 版本间差异 %d 个文件"), strings.TrimSpace(count), n)
	p.detail = strings.TrimSpace(p.detail + "\n" + p.resetSummary + files.String())
	if err := p.checkResetPaths(ctx, git); err != nil {
		p.resetProblem = err.Error()
	}
	return nil
}

func (d *gitRepoDialog) previewReset(change gitChange) {
	p := d.plan
	d.preview = &gitReviewState{auditOnly: true, fixedComparison: true, root: p.root, parent: p.head,
		revision: p.revision, change: change, commitPair: &[2]gitCommitRecord{
			{hash: p.head, subject: uiText("当前提交")}, {hash: p.revision, subject: uiText("目标提交")},
		}}
	if change.path == "" {
		d.preview.readCommitComparison()
	} else {
		d.preview.reload()
	}
}

func (p gitRepoPlan) checkResetPaths(ctx context.Context, git string) error {
	if err := checkGitTargetNames(ctx, git, p.root, p.revision); err != nil {
		return err
	}
	return checkGitCheckoutPaths(ctx, git, p.root, p.added)
}

func checkGitTargetNames(ctx context.Context, git, root, revision string) error {
	mode := projectPathModeFor(root)
	if !mode.caseSensitive {
		// Include trees so a file named Config also conflicts with config/a.
		paths, err := runGitCommandInput(ctx, git, root, "", 32<<20, "ls-tree", "-r", "-t", "--name-only", "-z", revision, "--")
		if err != nil {
			return err
		}
		seen := make(map[string]string)
		for path := range strings.SplitSeq(paths, "\x00") {
			if path == "" {
				continue
			}
			key := mode.key(path)
			if prior, ok := seen[key]; ok && prior != path {
				return fmt.Errorf(uiText("目标版本的路径「%s」和「%s」在当前文件系统中重名，无法同时检出。"), prior, path)
			}
			seen[key] = path
		}
	}
	return nil
}

// Every path present at an intermediate step but missing from the tip
// has a deletion in the replay range. Include both sides of renames.
func gitReplayPaths(ctx context.Context, git, root, base, head string) ([]string, error) {
	span := head
	if base != "" {
		span = base + ".." + head
	}
	// Include merge diffs. An intermediate file can disappear only in the
	// merge result and be absent at both endpoints of the update.
	raw, err := runGitCommandInput(ctx, git, root, "", 32<<20, "log", "--diff-merges=first-parent", "--format=", "--no-renames", "--name-only", "--diff-filter=DMT", "-z", span, "--")
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(raw, func(r rune) bool { return r == 0 }), nil
}

type gitLocalPathConflict struct {
	paths []string
}

func (e *gitLocalPathConflict) Error() string {
	return fmt.Sprintf(uiText("操作会覆盖本地文件或目录「%s」，请先移走或备份。"), strings.Join(e.paths, "、"))
}

// ls-files -v marks assume-unchanged with a lowercase letter and
// skip-worktree with S. Status can be clean even after a local edit.
func checkGitHiddenFile(ctx context.Context, git, root, path, entry string) error {
	if entry[0] != 'S' && (entry[0] < 'a' || entry[0] > 'z') {
		return nil
	}
	fields := strings.Fields(entry)
	oid, err := runGitCommand(ctx, git, root, "hash-object", "--path="+path, "--", path)
	if err != nil || len(fields) != 4 || strings.TrimSpace(oid) != fields[2] {
		return fmt.Errorf(uiText("「%s」有 Git 状态未显示的本地修改，请先备份并检查索引标记。"), path)
	}
	return nil
}

// Status omits ignored files. A case-insensitive filesystem can resolve
// a path which Git's literal pathspec does not match. Require positive
// evidence of tracking before allowing an existing path to be replaced.
func checkGitCheckoutPaths(ctx context.Context, git, root string, names []string) error {
	checked := make(map[string]bool)
	var files []string
	var unmatched []string
	var conflicts []string
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !filepath.IsLocal(name) {
			return os.ErrInvalid
		}
		part := ""
		for segment := range strings.SplitSeq(name, "/") {
			part = filepath.Join(part, segment)
			info, err := os.Lstat(filepath.Join(root, part))
			if os.IsNotExist(err) {
				break
			}
			if err != nil {
				return err
			}
			if filepath.ToSlash(part) != name && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
				continue
			}
			if checked[part] {
				break
			}
			checked[part] = true
			if info.Mode().IsRegular() {
				files = append(files, filepath.ToSlash(part))
				break
			}
			tracked, err := runGitCommand(ctx, git, root, "ls-files", "--cached", "-z", "--", filepath.ToSlash(part))
			if err != nil {
				return err
			}
			safe := false
			if info.IsDir() && info.Mode()&os.ModeSymlink == 0 && strings.HasPrefix(tracked, filepath.ToSlash(part)+"/") {
				others, err := runGitCommand(ctx, git, root, "ls-files", "--others", "--directory", "-z", "--", filepath.ToSlash(part))
				if err != nil {
					return err
				}
				safe = others == ""
			}
			if !safe {
				conflicts = append(conflicts, part)
			}
			break
		}
		if len(conflicts) >= 8 {
			break
		}
	}
	// One literal pathspec batch per command, keeping the argument length
	// below the Windows limit. A case-folded filesystem match is not enough.
	for len(files) > 0 && len(conflicts) < 8 {
		count, size := 0, 0
		for count < len(files) && size < 8000 {
			size += len(files[count]) + 3
			count++
		}
		batch := files[:count]
		files = files[count:]
		tracked, err := runGitCommand(ctx, git, root, append([]string{"ls-files", "--stage", "-v", "-z", "--"}, batch...)...)
		if err != nil {
			return err
		}
		index := make(map[string]bool, len(batch))
		for record := range strings.SplitSeq(tracked, "\x00") {
			entry, path, ok := strings.Cut(record, "\t")
			if !ok || entry == "" {
				continue
			}
			if err := checkGitHiddenFile(ctx, git, root, path, entry); err != nil {
				return err
			}
			index[path] = true
		}
		for _, path := range batch {
			if !index[path] {
				unmatched = append(unmatched, path)
			}
		}
	}
	if len(unmatched) > 0 {
		mode := projectPathModeFor(root)
		// A previous spelling of a tracked file is safe only when exactly
		// one index entry resolves to the very same file on this volume.
		aliases := make(map[string]string, len(unmatched))
		if !mode.caseSensitive {
			for _, path := range unmatched {
				aliases[mode.key(path)] = ""
			}
			all, err := runGitCommandInput(ctx, git, root, "", 32<<20, "ls-files", "--stage", "-v", "-z")
			if err != nil {
				return err
			}
			for record := range strings.SplitSeq(all, "\x00") {
				entry, path, ok := strings.Cut(record, "\t")
				key := mode.key(path)
				if prior, wanted := aliases[key]; ok && wanted && entry != "" {
					if prior != "" {
						return fmt.Errorf(uiText("目标版本的路径「%s」和「%s」在当前文件系统中重名，无法同时检出。"), prior, path)
					}
					if err := checkGitHiddenFile(ctx, git, root, path, entry); err != nil {
						return err
					}
					aliases[key] = path
				}
			}
		}
		for _, path := range unmatched {
			if prior := aliases[mode.key(path)]; prior != "" {
				old, a := os.Lstat(filepath.Join(root, prior))
				now, b := os.Lstat(filepath.Join(root, path))
				if a == nil && b == nil && old.Mode().IsRegular() && os.SameFile(old, now) {
					continue
				}
			}
			conflicts = append(conflicts, path)
			if len(conflicts) >= 8 {
				break
			}
		}
	}
	if len(conflicts) != 0 {
		return &gitLocalPathConflict{paths: conflicts}
	}
	return nil
}
