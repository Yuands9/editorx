package editor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

type gitPullBackup struct {
	file, branch, oid string
}

type gitPullResult struct {
	tip, source, method string
}

func gitPullMethodLabel(method string) string {
	switch method {
	case "merge":
		return uiText("合并更新")
	case "rebase":
		return uiText("变基更新")
	case "ff-only":
		return uiText("仅快进")
	default:
		return uiText("按仓库配置更新")
	}
}

// Fetch once, check the actual incoming tree, then integrate that object.
// Running pull after checking would fetch again and could change the target.
func pullGitBranch(ctx context.Context, git, root, branch, before string, source gitUpstream, method string, result *gitPullResult) error {
	changed := errors.New(uiText("分支或上游已变化，请重新发起拉取。"))
	current, err := runGitCommand(ctx, git, root, "branch", "--show-current")
	current = strings.TrimSpace(current)
	if err != nil || before == "" || current == "" || branch != "" && current != branch {
		return changed
	}
	tracking := source.remote == ""
	if tracking {
		source, err = readGitUpstream(ctx, git, root, "refs/heads/"+current)
		if err != nil || source.remote == "" || !strings.HasPrefix(source.ref, "refs/heads/") {
			return errors.New(uiText("无法确认上游映射，请检查远程配置。"))
		}
	}
	fastForward := "--ff"
	switch method {
	case "", "default":
		configured, err := runGitCommand(ctx, git, root, "config", "--type=bool-or-str", "--get", "pull.ff")
		var exit *exec.ExitError
		if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
			return err
		}
		method = "merge"
		switch strings.TrimSpace(configured) {
		case "", "true":
		case "false":
			fastForward = "--no-ff"
		case "only":
			method, fastForward = "ff-only", "--ff-only"
		default:
			return errors.New(uiText("pull.ff 配置无效，请检查 Git 配置。"))
		}
	case "ff-only":
		fastForward = "--ff-only"
	}
	if _, err := runGitCommand(ctx, git, root, "fetch", "--no-recurse-submodules", "--", source.remote, source.ref); err != nil {
		return err
	}
	incoming, err := gitBranchCommit(ctx, git, root, "FETCH_HEAD")
	if err != nil {
		return err
	}
	if source.local != "" {
		fetched, err := gitBranchCommit(ctx, git, root, source.local)
		if err != nil || fetched != incoming {
			return changed
		}
	}
	if err := checkGitIntegration(ctx, git, root, before, incoming, method == "rebase"); err != nil {
		return err
	}
	if tracking {
		if actual, err := readGitUpstream(ctx, git, root, "refs/heads/"+current); err != nil || actual != source {
			return changed
		}
	}
	if name, err := runGitCommand(ctx, git, root, "branch", "--show-current"); err != nil || strings.TrimSpace(name) != current {
		return changed
	}
	if head, err := gitBranchCommit(ctx, git, root, "HEAD"); err != nil || head != before {
		return changed
	}
	args := []string{"merge", "--no-overwrite-ignore", fastForward, "--no-edit", "--no-autostash", "--", incoming}
	if method == "rebase" {
		args = gitUpdateRebaseArgs(incoming)
	}
	_, err = runGitCommandEnvironment(ctx, git, root, "", 4<<20, []string{"GIT_EDITOR=true"}, args...)
	if err == nil && result != nil {
		*result = gitPullResult{tip: incoming, source: source.remote + "/" + source.branch(), method: method}
	}
	return err
}

func gitUpdateRebaseArgs(upstream string) []string {
	// Updating one branch must leave other branch tips where the user left them.
	return []string{"rebase", "--no-autostash", "--no-update-refs", "--", upstream}
}

func checkGitIntegration(ctx context.Context, git, root, before, incoming string, rebase bool) error {
	before, err := gitBranchCommit(ctx, git, root, before)
	if err != nil {
		return err
	}
	if before == incoming {
		return nil
	}
	if err := checkGitTargetNames(ctx, git, root, incoming); err != nil {
		return err
	}
	raw, err := runGitCommandInput(ctx, git, root, "", 32<<20, "diff", "--no-renames", "--name-only", "-z", before, incoming, "--")
	if err != nil {
		return err
	}
	paths := strings.FieldsFunc(raw, func(r rune) bool { return r == 0 })
	if rebase {
		replay, err := gitReplayPaths(ctx, git, root, incoming, before)
		if err != nil {
			return err
		}
		paths = append(paths, replay...)
	}
	return checkGitCheckoutPaths(ctx, git, root, paths)
}

func gitPullOverwritePaths(problem string) []string {
	var paths []string
	reading := false
	for line := range strings.SplitSeq(problem, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.Contains(line, "would be overwritten by merge:") || strings.Contains(line, "would be overwritten by checkout:") {
			reading = true
			if paths == nil {
				paths = []string{}
			}
			continue
		}
		if !reading {
			continue
		}
		path, ok := strings.CutPrefix(line, "\t")
		if !ok {
			reading = false
			continue
		}
		if strings.HasPrefix(path, "\"") {
			if decoded, err := strconv.Unquote(path); err == nil {
				path = decoded
			}
		}
		if path != "" && !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}
	return paths
}

func gitRebaseBlockedPaths(problem string, changes []gitChange) []string {
	if !strings.Contains(problem, "cannot pull with rebase:") && !strings.Contains(problem, "cannot rebase:") {
		return nil
	}
	paths := []string{}
	for _, change := range changes {
		if change.status != "??" && (change.staged() || change.unstaged()) {
			paths = append(paths, change.path)
		}
	}
	return paths
}

func readGitPullBackup(path string) gitPullBackup {
	file, err := os.Open(path)
	if err != nil {
		return gitPullBackup{}
	}
	defer file.Close()
	var data [2048]byte
	n, _ := file.Read(data[:])
	branch, oid, ok := strings.Cut(strings.TrimSuffix(string(data[:n]), "\n"), "\n")
	if !ok || branch == "" || len(oid) != 40 && len(oid) != 64 {
		return gitPullBackup{}
	}
	if _, err := hex.DecodeString(oid); err != nil {
		return gitPullBackup{}
	}
	return gitPullBackup{file: path, branch: branch, oid: oid}
}

func stashGitPullChanges(ctx context.Context, git, root, selection string) (gitPullBackup, error) {
	branch, upstream, _ := strings.Cut(selection, "\x00")
	status, err := readGitStatus(ctx, git, root)
	if err != nil {
		return gitPullBackup{}, err
	}
	if status.branch != branch || branch == "" || strings.HasPrefix(branch, "HEAD ") || upstream == "" || status.tracking != upstream {
		return gitPullBackup{}, errors.New(uiText("分支或上游已变化，请重新发起拉取。"))
	}
	if status.operation != "" || status.hasConflicts() {
		return gitPullBackup{}, errors.New(uiText("请先完成或中止当前 Git 操作"))
	}
	if status.pullBackup.oid != "" {
		return gitPullBackup{}, errors.New(uiText("请先恢复上一次拉取前的改动。"))
	}
	if len(status.changes) == 0 {
		return gitPullBackup{}, nil
	}
	var token [8]byte
	if _, err := rand.Read(token[:]); err != nil {
		return gitPullBackup{}, err
	}
	message := fmt.Sprintf("EditorX pull %x", token[:])
	if _, err := runGitCommand(ctx, git, root, "stash", "push", "--include-untracked", "-m", message); err != nil {
		return gitPullBackup{}, err
	}
	list, err := runGitCommand(ctx, git, root, "stash", "list", "-16", "--format=%H%x00%gs")
	if err == nil {
		for entry := range strings.SplitSeq(list, "\n") {
			oid, subject, _ := strings.Cut(entry, "\x00")
			if strings.HasSuffix(strings.TrimSpace(subject), ": "+message) {
				return gitPullBackup{file: status.pullBackupFile, branch: branch, oid: strings.TrimSpace(oid)}, nil
			}
		}
	}
	return gitPullBackup{}, fmt.Errorf(uiText("无法定位本次贮藏，请在 Git 贮藏列表查找 %s。"), message)
}

func saveGitPullBackup(backup gitPullBackup) error {
	file, err := os.OpenFile(backup.file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		_, err = fmt.Fprintln(file, backup.branch+"\n"+backup.oid)
		err = errors.Join(err, file.Close())
	}
	if err != nil {
		return fmt.Errorf(uiText("无法记录待恢复状态，备份 %s 仍在 Git 贮藏中。"), backup.oid[:min(len(backup.oid), 12)])
	}
	return nil
}

// Claim a recorded restore before applying it. The stash remains reachable
// from Git's stash list, including when apply fails or the process is stopped.
func restoreGitPullBackup(ctx context.Context, git string, status gitStatus, backup gitPullBackup, recorded bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if backup.oid == "" || status.branch != backup.branch || status.operation != "" || status.hasConflicts() {
		return "", errors.New(uiText("请在原分支完成合并后再恢复拉取前的改动。"))
	}
	if recorded {
		if readGitPullBackup(backup.file) != backup {
			return "", errors.New(uiText("待恢复的贮藏已变化，请刷新 Git 状态。"))
		}
		if err := os.Remove(backup.file); err != nil {
			return "", err
		}
	}
	_, err := runGitCommand(ctx, git, status.root, "stash", "apply", "--index", "--", backup.oid)
	note := "本地改动已恢复，备份保留在 Git 贮藏中。"
	if err != nil && strings.Contains(err.Error(), "conflicts in index. Try without --index.") {
		// Git reports this before applying the working tree changes.
		_, err = runGitCommand(ctx, git, status.root, "stash", "apply", "--", backup.oid)
		note = "本地改动已恢复，请核对暂存区。备份保留在 Git 贮藏中。"
	}
	if err != nil {
		return "", fmt.Errorf(uiText("恢复本地改动失败，备份仍在 Git 贮藏中。\n%w"), err)
	}
	return uiText(note), nil
}
