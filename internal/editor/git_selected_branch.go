package editor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func gitOperationPaths(ctx context.Context, git, directory string, options ...string) ([]string, error) {
	args := append([]string{"rev-parse", "--path-format=absolute"}, options...)
	args = append(args, "--git-path", "rebase-merge", "--git-path", "rebase-apply/rebasing", "--git-path", "MERGE_HEAD")
	output, err := runGitCommand(ctx, git, directory, args...)
	return strings.Split(strings.TrimSpace(output), "\n"), err
}

func gitBranchOperation(ctx context.Context, git, root string) string {
	paths, err := gitOperationPaths(ctx, git, root)
	if err != nil {
		return ""
	}
	return gitOperationAt(root, paths)
}

func gitOperationAt(root string, paths []string) string {
	if len(paths) != 3 {
		return ""
	}
	for index, path := range paths {
		path = filepath.Clean(strings.TrimSuffix(path, "\r"))
		if _, err := os.Stat(gitMetadataPath(root, path)); err == nil {
			if index < 2 {
				return "rebase"
			}
			return "merge"
		}
	}
	return ""
}

func gitSelectedBranchCommands(ctx context.Context, git, root string, action gitAction, ref string, values []string) (args, follow []string, err error) {
	status, err := readGitStatus(ctx, git, root)
	if err != nil {
		return nil, nil, err
	}
	if action == gitContinueBranch || action == gitAbortBranch {
		if status.operation == "" {
			return nil, nil, errors.New(uiText("没有正在执行的合并或变基"))
		}
		switch action {
		case gitContinueBranch:
			if slices.ContainsFunc(status.changes, func(change gitChange) bool { return change.conflicted() }) {
				return nil, nil, errors.New(uiText("请解决冲突并暂存文件后继续"))
			}
			return []string{status.operation, "--continue"}, nil, nil
		case gitAbortBranch:
			return []string{status.operation, "--abort"}, nil, nil
		}
	}
	if status.operation != "" && action.updatesOpenFiles() {
		return nil, nil, errors.New(uiText("请先完成或中止当前 Git 操作"))
	}
	branches, err := readGitBranches(ctx, git, root)
	if err != nil {
		return nil, nil, err
	}
	index := slices.IndexFunc(branches, func(branch gitBranchRef) bool { return branch.ref == ref })
	if index < 0 {
		return nil, nil, errors.New(uiText("所选 Git 分支已经变更，请刷新后重试"))
	}
	branch := branches[index]
	switch action {
	case gitSwitchUpdate, gitSwitchRebase, gitMergeBranch, gitRebaseBranch:
		if len(status.changes) > 0 {
			return nil, nil, errors.New(uiText("请先提交或贮藏工作区变更"))
		}
		if action == gitSwitchUpdate {
			if !branch.remote() && branch.upstream == "" {
				return nil, nil, errors.New(uiText("所选分支没有上游"))
			}
			args, err = gitBranchSwitchArgs(ctx, git, root, branch)
			return args, []string{"pull", "--ff-only"}, err
		}
		if action == gitSwitchRebase {
			current, err := gitBranchCommit(ctx, git, root, "HEAD")
			if err != nil {
				return nil, nil, err
			}
			args, err = gitBranchSwitchArgs(ctx, git, root, branch)
			return args, []string{"rebase", "--", current}, err
		}
		commit, err := gitBranchCommit(ctx, git, root, branch.ref)
		if err != nil {
			return nil, nil, err
		}
		if action == gitMergeBranch {
			return []string{"merge", "--no-edit", "--", commit}, nil, nil
		}
		return []string{"rebase", "--", commit}, nil, nil
	case gitUpdateBranch:
		if branch.remote() || branch.upstream == "" {
			return nil, nil, errors.New(uiText("所选分支没有上游"))
		}
		if branch.name == status.branch {
			return []string{"pull", "--ff-only"}, nil, nil
		}
		remote, err := runGitCommand(ctx, git, root, "config", "--get", "branch."+branch.name+".remote")
		if err != nil {
			return nil, nil, err
		}
		remote = strings.TrimSpace(remote)
		upstream, ok := strings.CutPrefix(branch.upstream, "refs/remotes/"+remote+"/")
		if !ok || !slices.Contains(status.remotes, remote) {
			return nil, nil, errors.New(uiText("所选分支没有远程上游"))
		}
		return []string{"fetch", "--no-tags", "--", remote, "refs/heads/" + upstream + ":" + branch.ref}, nil, nil
	case gitRenameBranch, gitDeleteBranch, gitPushBranch:
		if branch.remote() {
			return nil, nil, errors.New(uiText("请选择本地分支"))
		}
		if action == gitDeleteBranch {
			return []string{"branch", "-d", "--", branch.name}, nil, nil
		}
		if action == gitRenameBranch {
			if len(values) != 1 || values[0] == "" || strings.HasPrefix(values[0], "-") || strings.HasPrefix(values[0], "@{") {
				return nil, nil, errors.New(uiText("请输入有效的新分支名称"))
			}
			return []string{"branch", "-m", "--", branch.name, values[0]}, nil, nil
		}
		if len(values) != 1 || !slices.Contains(status.remotes, values[0]) {
			return nil, nil, errors.New(uiText("请选择远程仓库"))
		}
		remote := values[0]
		target := branch.name
		if tracked, ok := strings.CutPrefix(branch.upstream, "refs/remotes/"+remote+"/"); ok {
			target = tracked
		}
		return []string{"push", "--set-upstream", "--", remote, branch.ref + ":refs/heads/" + target}, nil, nil
	}
	return nil, nil, errors.New(uiText("无法执行此 Git 分支操作"))
}
