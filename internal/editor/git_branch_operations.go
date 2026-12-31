package editor

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

type gitBranchRef struct {
	name, ref, upstream string
	pushDefault         string
	mapping, push       gitUpstream
}

func readGitBranchRef(ctx context.Context, git, root, ref string) (gitBranchRef, error) {
	value, err := runGitCommand(ctx, git, root, "for-each-ref", "--format="+gitUpstreamFormat+"%00"+gitPushMappingFormat, ref)
	branch := gitBranchRef{ref: ref, name: strings.TrimPrefix(ref, "refs/heads/")}
	if err != nil || value == "" {
		return branch, err
	}
	fields := strings.Split(strings.TrimRight(value, "\r\n"), "\x00")
	if len(fields) != 6 {
		return branch, errors.New(uiText("无法确认分支的上游或推送映射。"))
	}
	branch.upstream = fields[0]
	branch.mapping = gitUpstream{fields[0], fields[1], fields[2]}
	branch.push = gitUpstream{fields[3], fields[4], fields[5]}
	branch.pushDefault = readGitPushDefault(ctx, git, root)
	return branch, nil
}

func (branch gitBranchRef) remote() bool {
	return strings.HasPrefix(branch.ref, "refs/remotes/")
}

func readGitBranches(ctx context.Context, git, root string) ([]gitBranchRef, error) {
	output, err := runGitCommand(ctx, git, root, "for-each-ref", "--format=%(refname)%00%(symref)%00"+gitUpstreamFormat+"%00"+gitPushMappingFormat, "refs/heads", "refs/remotes")
	if err != nil {
		return nil, err
	}
	var branches []gitBranchRef
	pushDefault := readGitPushDefault(ctx, git, root)
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "\x00")
		if len(fields) != 8 || fields[1] != "" {
			continue
		}
		ref := fields[0]
		name := strings.TrimPrefix(ref, "refs/heads/")
		if name == ref {
			name = strings.TrimPrefix(ref, "refs/remotes/")
		}
		branches = append(branches, gitBranchRef{name: name, ref: ref, upstream: fields[2], pushDefault: pushDefault,
			mapping: gitUpstream{fields[2], fields[3], fields[4]}, push: gitUpstream{fields[5], fields[6], fields[7]}})
	}
	return branches, nil
}

type gitBranchComparison struct {
	name, source, base, target string
	ahead, behind              int
	working                    bool
	changes                    []gitChange
}

func compareGitBranch(ctx context.Context, git, root string, branch gitBranchRef) (gitBranchComparison, error) {
	return compareGitBranchFrom(ctx, git, root, "HEAD", branch)
}

func compareGitBranchFrom(ctx context.Context, git, root, source string, branch gitBranchRef) (gitBranchComparison, error) {
	comparison := gitBranchComparison{name: branch.name, source: strings.TrimPrefix(source, "refs/heads/")}
	var err error
	comparison.base, err = gitBranchCommit(ctx, git, root, source)
	if err != nil {
		return comparison, err
	}
	comparison.target, err = gitBranchCommit(ctx, git, root, branch.ref)
	if err != nil {
		return comparison, err
	}
	counts, err := runGitCommand(ctx, git, root, "rev-list", "--left-right", "--count", comparison.base+"..."+comparison.target)
	if err != nil {
		return comparison, err
	}
	if values := strings.Fields(counts); len(values) == 2 {
		comparison.ahead, _ = strconv.Atoi(values[0])
		comparison.behind, _ = strconv.Atoi(values[1])
	}
	output, err := runGitCommand(ctx, git, root, "diff", "--name-status", "-z", "--no-renames", comparison.base, comparison.target, "--")
	if err != nil {
		return comparison, err
	}
	comparison.changes = parseGitBranchChanges(output)
	return comparison, nil
}

func compareGitWorkingTree(ctx context.Context, git, root string, branch gitBranchRef) (gitBranchComparison, error) {
	comparison := gitBranchComparison{name: branch.name, working: true}
	base, err := gitBranchCommit(ctx, git, root, branch.ref)
	if err != nil {
		return comparison, err
	}
	comparison.base = base
	output, err := runGitCommand(ctx, git, root, "diff", "--name-status", "-z", "--no-renames", base, "--")
	if err != nil {
		return comparison, err
	}
	comparison.changes = parseGitBranchChanges(output)
	existing := make(map[string]int, len(comparison.changes))
	for index, change := range comparison.changes {
		existing[change.path] = index
	}
	untracked, err := runGitCommand(ctx, git, root, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return comparison, err
	}
	for path := range strings.SplitSeq(untracked, "\x00") {
		if path == "" {
			continue
		}
		if index, found := existing[path]; found {
			if comparison.changes[index].status == "D" {
				comparison.changes[index].status = "M"
			}
			continue
		}
		comparison.changes = append(comparison.changes, gitChange{status: "A", path: path})
	}
	return comparison, nil
}

func parseGitBranchChanges(output string) []gitChange {
	var changes []gitChange
	parts := strings.Split(output, "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		if parts[i] != "" && parts[i+1] != "" {
			changes = append(changes, gitChange{status: parts[i], path: parts[i+1]})
		}
	}
	return changes
}

func gitBranchCommit(ctx context.Context, git, root, ref string) (string, error) {
	output, err := runGitCommand(ctx, git, root, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	return strings.TrimSpace(output), err
}

func gitBranchSwitchArgs(ctx context.Context, git, root string, branch gitBranchRef) ([]string, error) {
	branches, err := readGitBranches(ctx, git, root)
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(branches, func(item gitBranchRef) bool { return item.ref == branch.ref })
	if index < 0 {
		return nil, errors.New(uiText("此仓库没有所选分支，请刷新或先获取远程更新"))
	}
	branch = branches[index]
	if branch.remote() {
		var tracking string
		for _, item := range branches {
			if item.remote() || item.upstream != branch.ref {
				continue
			}
			if tracking != "" {
				return nil, errors.New(uiText("有多个本地分支跟踪此远程分支，请选择本地分支切换"))
			}
			tracking = item.name
		}
		if tracking != "" {
			return []string{"switch", "--no-overwrite-ignore", "--no-guess", "--", tracking}, nil
		}
		return []string{"switch", "--no-overwrite-ignore", "--track", "--", branch.ref}, nil
	}
	return []string{"switch", "--no-overwrite-ignore", "--no-guess", "--", branch.name}, nil
}

func switchGitBranches(ctx context.Context, active string, roots []string, branch gitBranchRef, openFiles []string) gitResult {
	result := gitResult{action: gitSwitchBranches}
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		result.fail = err.Error()
		return result
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	statuses := make([]gitStatus, len(roots))
	var problems []string
	for i, root := range roots {
		status, err := readGitStatus(ctx, git, root)
		switch {
		case err != nil:
			problems = append(problems, root+" · "+err.Error())
		case !strings.EqualFold(status.root, root):
			problems = append(problems, root+" · "+uiText("Git 仓库路径已变更"))
		case len(status.changes) > 0:
			problems = append(problems, root+" · "+uiText("请先提交或贮藏工作区变更"))
		default:
			if _, err := gitBranchSwitchArgs(ctx, git, root, branch); err != nil {
				problems = append(problems, root+" · "+err.Error())
			}
		}
		statuses[i] = status
	}
	if len(problems) > 0 {
		result.fail = strings.Join(problems, "\n")
		return result
	}
	result.updated = make(map[string]document)
	for _, status := range statuses {
		if ctx.Err() != nil {
			problems = append(problems, status.root+" · "+ctx.Err().Error())
			continue
		}
		currentRoot := status.root
		files := slices.DeleteFunc(slices.Clone(openFiles), func(path string) bool {
			if !gitPathWithin(currentRoot, path) {
				return true
			}
			return slices.ContainsFunc(roots, func(root string) bool {
				return !strings.EqualFold(root, currentRoot) && gitPathWithin(currentRoot, root) && gitPathWithin(root, path)
			})
		})
		item := runProjectGit(ctx, currentRoot, gitSwitchBranchRef, branch.ref, nil, files)
		result.affectedRepositories = append(result.affectedRepositories, currentRoot)
		if strings.EqualFold(active, currentRoot) {
			result.status, result.statusValid = item.status, item.statusValid
		}
		if item.fail != "" {
			problems = append(problems, currentRoot+" · "+item.fail)
			continue
		}
		result.switched = append(result.switched, currentRoot)
		maps.Copy(result.updated, item.updated)
		result.missing = append(result.missing, item.missing...)
	}
	if len(problems) > 0 {
		result.fail = fmt.Sprintf(uiText("已切换 %d 个仓库。其余仓库见下方。"), len(result.switched)) + "\n" + strings.Join(problems, "\n")
	}
	return result
}
