package editor

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type gitChange struct {
	status, path, original string
}

func (change gitChange) staged() bool {
	return len(change.status) == 2 && change.status[0] != ' ' && change.status[0] != '?' && change.status[0] != '!'
}

func (change gitChange) unstaged() bool {
	return len(change.status) == 2 && change.status[1] != ' ' && change.status[1] != '!'
}

func (change gitChange) paths() []string {
	if change.original != "" {
		return []string{change.path, change.original}
	}
	return []string{change.path}
}

type gitStatus struct {
	root, branch, tracking   string
	operation, operationHead string
	remotes                  []string
	changes                  []gitChange
	hasCommit                bool
	pullBackupFile           string
	pullBackup               gitPullBackup
}

func (status gitStatus) hasStaged() bool {
	for _, change := range status.changes {
		if change.staged() {
			return true
		}
	}
	return false
}

type gitAction string

const (
	gitRefresh             gitAction = "刷新"
	gitInit                gitAction = "初始化"
	gitStage               gitAction = "暂存"
	gitResolveConflict     gitAction = "标记冲突已解决"
	gitRestoreWorktree     gitAction = "还原未暂存改动"
	gitRestoreRevision     gitAction = "还原到历史版本"
	gitRestoreHunk         gitAction = "还原此块"
	gitApplyPatch          gitAction = "应用补丁"
	gitStageAll            gitAction = "全部暂存"
	gitUnstage             gitAction = "取消暂存"
	gitCommit              gitAction = "提交"
	gitAmend               gitAction = "修改上次提交"
	gitCommitSelected      gitAction = "提交所选文件"
	gitCherryPickCommit    gitAction = "拣选提交"
	gitRevertCommit        gitAction = "撤销提交"
	gitAmendSelected       gitAction = "用所选文件修改上次提交"
	gitListMessages        gitAction = "读取提交说明"
	gitListIgnored         gitAction = "读取忽略文件"
	gitListStashes         gitAction = "读取贮藏"
	gitStashSave           gitAction = "贮藏变更"
	gitTaskStash           gitAction = "贮藏任务列表"
	gitStashApply          gitAction = "应用贮藏"
	gitStashPop            gitAction = "弹出贮藏"
	gitStashDrop           gitAction = "删除贮藏"
	gitFetch               gitAction = "获取"
	gitPull                gitAction = "拉取"
	gitPullRebase          gitAction = "拉取并变基"
	gitPullBatch           gitAction = "批量更新仓库"
	gitPullWithStash       gitAction = "贮藏并拉取"
	gitPullRebaseWithStash gitAction = "贮藏后拉取并变基"
	gitRestorePullStash    gitAction = "恢复拉取前的改动"
	gitPush                gitAction = "推送"
	gitCreateTag           gitAction = "创建标签"
	gitDeleteTag           gitAction = "删除本地标签"
	gitPushTag             gitAction = "推送标签"
	gitAddRemote           gitAction = "添加远程"
	gitEditRemote          gitAction = "修改远程地址"
	gitRenameRemote        gitAction = "重命名远端"
	gitRemoveRemote        gitAction = "移除远端"
	gitListBranches        gitAction = "读取分支"
	gitCreateBranch        gitAction = "新建分支"
	gitSwitchBranch        gitAction = "切换分支"
	gitSwitchBranchRef     gitAction = "签出分支"
	gitSwitchRevision      gitAction = "签出版本"
	gitSwitchBranches      gitAction = "批量切换分支"
	gitCompareBranch       gitAction = "比对分支"
	gitCompareWorking      gitAction = "比对工作区"
	gitComparePushTarget   gitAction = "比对远端"
	gitSwitchUpdate        gitAction = "签出并更新"
	gitUpdateBranch        gitAction = "更新分支"
	gitSwitchRebase        gitAction = "签出并变基"
	gitMergeBranch         gitAction = "合并分支"
	gitRebaseBranch        gitAction = "变基分支"
	gitInteractiveRebase   gitAction = "交互式变基"
	gitRenameBranch        gitAction = "重命名分支"
	gitDeleteBranch        gitAction = "删除分支"
	gitPushBranch          gitAction = "推送分支"
	gitContinueBranch      gitAction = "继续 Git 操作"
	gitAbortBranch         gitAction = "中止 Git 操作"
	gitSkipBranch          gitAction = "跳过当前提交"
)

func (action gitAction) reportsResult() bool {
	switch action {
	case gitRefresh, gitListMessages, gitListIgnored, gitListStashes, gitListBranches:
		return false
	}
	return action != ""
}

func (action gitAction) updatesOpenFiles() bool {
	return action == gitPull || action == gitPullRebase || action == gitPullWithStash || action == gitPullRebaseWithStash || action == gitRestorePullStash || action == gitCreateBranch || action == gitSwitchBranch || action == gitSwitchBranchRef ||
		action == gitSwitchRevision || action == gitSwitchUpdate || action == gitUpdateBranch || action == gitSwitchRebase ||
		action == gitMergeBranch || action == gitRebaseBranch || action == gitInteractiveRebase || action == gitContinueBranch || action == gitAbortBranch || action == gitSkipBranch ||
		action == gitCherryPickCommit || action == gitRevertCommit || action == gitApplyPatch ||
		action == gitStashSave || action == gitTaskStash || action == gitStashApply || action == gitStashPop || action == gitResolveConflict || action == gitRestoreWorktree || action == gitRestoreHunk || action == gitRestoreRevision
}

// Keep the normal fast-forward when available and use a merge when histories diverge.
func gitPullArgs() []string {
	return []string{"pull", "--no-rebase", "--ff", "--no-edit", "--no-autostash"}
}

func gitRebasePullArgs() []string {
	return []string{"pull", "--rebase", "--ff", "--no-autostash"}
}

type gitResult struct {
	status                       gitStatus
	action                       gitAction
	updated                      map[string]document
	missing                      []string
	branches                     []gitBranchRef
	branchComparison             gitBranchComparison
	pushTarget                   gitPushDestination
	switched                     []string
	affectedRepositories         []string
	items                        []string
	batch                        []gitBatchOutcome
	fail                         string
	committed                    bool
	pullBlocked                  []string
	note                         string
	restoringPullBackup          bool
	statusValid                  bool
	statusReadAt                 time.Time
	commitProblem, commitWarning string
}

func runGitCommand(ctx context.Context, git, directory string, args ...string) (string, error) {
	return runGitCommandInput(ctx, git, directory, "", 4<<20, args...)
}

func runGitCommandInput(ctx context.Context, git, directory, input string, limit int, args ...string) (string, error) {
	return runGitCommandEnvironment(ctx, git, directory, input, limit, nil, args...)
}

func runGitCommandEnvironment(ctx context.Context, git, directory, input string, limit int, environment []string, args ...string) (string, error) {
	options := []string{"--no-pager", "-c", "core.quotepath=false", "-C", directory}
	// Stash push takes no pathspec here. Git's own cleanup uses :/ to remove
	// the untracked paths it saved, and that pathspec must not be literal.
	if len(args) < 2 || args[0] != "stash" || args[1] != "push" {
		options = append(options, "--literal-pathspecs")
	}
	cmd := exec.CommandContext(ctx, git, append(options, args...)...)
	cmd.Dir = directory
	cmd.Env = append(cmd.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=Never", "LC_ALL=C")
	cmd.Env = append(cmd.Env, environment...)
	configureBackgroundCommand(cmd)
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdin = strings.NewReader(input)
	stdout, stderr := aiCLICapture{limit: limit}, aiCLICapture{limit: 16 << 10}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := runEditorTool(cmd)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return "", errors.New(detail)
		}
		return "", err
	}
	if stdout.overflow {
		return "", errors.New(uiText("Git 输出过大，请缩小项目范围"))
	}
	return stdout.String(), nil
}

func gitRepositoryRoot(ctx context.Context, git, directory string) (string, error) {
	root, err := runGitCommand(ctx, git, directory, "rev-parse", "--show-toplevel")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return "", nil
		}
		return "", err
	}
	return gitResolvedRoot(root, directory), nil
}

func gitResolvedRoot(root, directory string) string {
	root = filepath.Clean(strings.TrimSpace(root))
	// Git reports a physical working tree. Keep the user's spelling when the
	// project was opened through a directory alias, e.g. /var on macOS.
	if !gitPathWithin(root, directory) {
		if rootInfo, err := os.Stat(root); err == nil {
			for path := filepath.Clean(directory); filepath.IsAbs(path); path = filepath.Dir(path) {
				if info, err := os.Stat(path); err == nil && os.SameFile(info, rootInfo) {
					return path
				}
				if filepath.Dir(path) == path {
					break
				}
			}
		}
	}
	return root
}

func readGitStatus(ctx context.Context, git, directory string) (gitStatus, error) {
	return readGitStatusAt(ctx, git, directory, gitCommitLocation{})
}

func readGitStatusAt(ctx context.Context, git, directory string, location gitCommitLocation) (gitStatus, error) {
	var status gitStatus
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type statusOutput struct {
		text string
		err  error
	}
	// Porcelain paths are relative to the repository root even when opened from a subfolder.
	changes := make(chan statusOutput, 1)
	go func() {
		output, err := runGitCommand(ctx, git, directory, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--branch", "--no-ahead-behind", "--untracked-files=all")
		changes <- statusOutput{text: output, err: err}
	}()

	remotes := make(chan statusOutput, 1)
	go func() {
		output, err := runGitCommand(ctx, git, directory, "remote")
		remotes <- statusOutput{text: output, err: err}
	}()

	status.root = location.root
	operationPaths := location.operations
	if status.root == "" {
		paths, err := gitOperationPaths(ctx, git, directory, "--show-toplevel")
		if err != nil {
			if strings.Contains(err.Error(), "not a git repository") {
				return status, nil
			}
			return status, err
		}
		if len(paths) != 4 {
			return status, errors.New(uiText("无法读取 Git 工作树位置"))
		}
		status.root, operationPaths = gitResolvedRoot(paths[0], directory), paths[1:]
	}
	output := <-changes
	if output.err != nil {
		return status, output.err
	}
	header, entries, _ := strings.Cut(output.text, "\x00")
	if !status.readHeading(header) {
		entries = output.text
	}
	for entries != "" {
		var entry string
		entry, entries, _ = strings.Cut(entries, "\x00")
		if len(entry) < 4 || entry[2] != ' ' {
			continue
		}
		change := gitChange{status: entry[:2], path: entry[3:]}
		if strings.ContainsAny(change.status, "RC") {
			change.original, entries, _ = strings.Cut(entries, "\x00")
		}
		status.changes = append(status.changes, change)
	}
	remote := <-remotes
	if remote.err != nil {
		return status, remote.err
	}
	status.remotes = strings.Fields(remote.text)
	status.operation = gitOperationAt(status.root, operationPaths)
	status.operationHead = gitStoppedCommit(status.root, operationPaths, status.operation)
	if len(operationPaths) == 3 {
		status.pullBackupFile = filepath.Join(filepath.Dir(gitMetadataPath(status.root, strings.TrimSpace(operationPaths[2]))), "editorx-pull-backup")
		status.pullBackup = readGitPullBackup(status.pullBackupFile)
	}
	return status, nil
}

func (status *gitStatus) readHeading(header string) bool {
	heading, present := strings.CutPrefix(header, "## ")
	if !present {
		return false
	}
	status.hasCommit = !strings.HasPrefix(heading, "No commits yet on ") && !strings.HasPrefix(heading, "Initial commit on ")
	heading = strings.TrimPrefix(heading, "No commits yet on ")
	heading = strings.TrimPrefix(heading, "Initial commit on ")
	status.branch, status.tracking, _ = strings.Cut(heading, "...")
	status.tracking, _, _ = strings.Cut(status.tracking, " ")
	return true
}

func gitPathWithin(root, file string) bool {
	if file == "" {
		return false
	}
	relative, err := filepath.Rel(root, file)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// Commit selection is local UI state until the user submits. Git's --only
// transaction commits each selected working-tree file while retaining unrelated
// staged entries. An alternate index keeps the real index unchanged on failure.
type gitCommitLocation struct {
	root, index string
	operations  []string
}

func readGitCommitLocation(ctx context.Context, git, directory string) (gitCommitLocation, error) {
	output, err := runGitCommand(ctx, git, directory, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-path", "index",
		"--git-path", "rebase-merge", "--git-path", "rebase-apply/rebasing", "--git-path", "MERGE_HEAD")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return gitCommitLocation{}, nil
		}
		return gitCommitLocation{}, err
	}
	paths := strings.Split(strings.TrimRight(output, "\r\n"), "\n")
	if len(paths) != 5 {
		return gitCommitLocation{}, errors.New(uiText("无法读取 Git 工作树位置"))
	}
	for i, path := range paths {
		paths[i] = filepath.Clean(strings.TrimSuffix(path, "\r"))
		if !filepath.IsAbs(paths[i]) {
			return gitCommitLocation{}, errors.New(uiText("无法读取 Git 工作树位置"))
		}
	}
	return gitCommitLocation{root: gitResolvedRoot(paths[0], directory), index: paths[1], operations: paths[2:]}, nil
}

func runSelectedGitCommit(ctx context.Context, git, directory string, location gitCommitLocation, action gitAction, message string, paths []string) gitResult {
	result := gitResult{action: action, status: gitStatus{root: location.root}}
	var err error
	result.committed, err = commitSelectedGitFiles(ctx, git, location, message, paths, action == gitAmendSelected)
	if err != nil {
		result.fail = err.Error()
	}
	statusLocation := gitCommitLocation{}
	if result.committed && err == nil {
		statusLocation = location
		result.statusReadAt = time.Now()
	}
	refresh, refreshErr := readGitStatusAt(ctx, git, directory, statusLocation)
	result.statusValid = refreshErr == nil
	if refreshErr == nil {
		result.status = refresh
	} else if result.fail == "" {
		result.fail = "操作完成，刷新状态失败：" + refreshErr.Error()
	}
	return result
}

func commitSelectedGitFiles(ctx context.Context, git string, location gitCommitLocation, message string, paths []string, amend bool) (bool, error) {
	root, indexPath := location.root, location.index
	if strings.TrimSpace(message) == "" || len(paths) == 0 && !amend {
		return false, errors.New(uiText("请选择文件并填写提交说明"))
	}
	for _, name := range paths {
		if name == "" || strings.ContainsRune(name, 0) || filepath.VolumeName(name) != "" || filepath.IsAbs(name) || filepath.Clean(name) == "." || !gitPathWithin(root, filepath.Join(root, name)) {
			return false, errors.New(uiText("Git 路径不属于当前仓库"))
		}
	}
	lock, err := os.OpenFile(indexPath+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false, fmt.Errorf("%s: %w", uiText("无法锁定 Git 暂存区，请等待其他 Git 操作完成"), err)
	}
	lockOwned := true
	defer func() {
		_ = lock.Close()
		if lockOwned {
			_ = os.Remove(indexPath + ".lock")
		}
	}()
	temporary, err := os.CreateTemp(filepath.Dir(indexPath), "editorx-commit-index-*")
	if err != nil {
		return false, err
	}
	temporaryPath := temporary.Name()
	defer func() {
		_ = temporary.Close()
		_ = os.Remove(temporaryPath)
		_ = os.Remove(temporaryPath + ".lock")
	}()
	original, err := os.Open(indexPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if original != nil {
		_, err = io.Copy(temporary, original)
		_ = original.Close()
		if err != nil {
			return false, err
		}
	}
	if err := temporary.Close(); err != nil {
		return false, err
	}
	if original == nil {
		// Git initializes an absent index, but rejects an empty index file.
		if err := os.Remove(temporaryPath); err != nil {
			return false, err
		}
	}
	environment := []string{"GIT_INDEX_FILE=" + temporaryPath}
	var indexReady <-chan bool
	if original != nil {
		indexReady = checkSelectedGitIndex(ctx, git, root, paths, environment)
	}
	previousHead, err := runGitCommand(ctx, git, root, "rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return false, err
		}
	}
	pathspec := strings.Join(paths, "\x00") + "\x00"
	ready := indexReady != nil && <-indexReady
	if len(paths) > 0 && !ready {
		// Restore HEAD entries only in the temporary index before adding. An
		// already-staged deletion or rename no longer has its old path in index.
		if previousHead != "" {
			if _, err := runGitCommandEnvironment(ctx, git, root, pathspec, 4<<20, environment,
				"reset", "-q", "--no-refresh", "HEAD", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
				return false, err
			}
		}
		if _, err := runGitCommandEnvironment(ctx, git, root, pathspec, 4<<20, environment,
			"add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			return false, err
		}
	}
	args := []string{"commit", "--only", "-m", strings.TrimSpace(message)}
	if amend {
		args = append(args, "--amend")
	}
	if len(paths) > 0 {
		args = append(args, "--pathspec-from-file=-", "--pathspec-file-nul")
	} else {
		pathspec = ""
	}
	_, commitErr := runGitCommandEnvironment(ctx, git, root, pathspec, 4<<20, environment, args...)
	if commitErr != nil {
		// A post-commit hook can time out after Git has updated HEAD and index.
		// Verify with a fresh bounded context before reporting a failed commit.
		verifyContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		head, verifyErr := runGitCommand(verifyContext, git, root, "rev-parse", "--verify", "HEAD")
		cancel()
		if verifyErr != nil || strings.TrimSpace(head) == strings.TrimSpace(previousHead) {
			return false, commitErr
		}
	}
	err = lock.Close()
	if err == nil {
		// Replace the still-held lock with Git's completed index, then publish
		// it like a regular Git index transaction.
		err = os.Rename(temporaryPath, indexPath+".lock")
	}
	if err == nil {
		err = os.Rename(indexPath+".lock", indexPath)
	}
	if err != nil {
		return true, fmt.Errorf("%s: %w", uiText("提交已完成，但暂存区同步失败，请刷新后检查"), err)
	}
	lockOwned = false
	if commitErr != nil {
		return true, fmt.Errorf("%s: %w", uiText("提交已完成，但后续处理失败，请刷新后检查"), commitErr)
	}
	return true, nil
}

func checkSelectedGitIndex(ctx context.Context, git, root string, paths, environment []string) <-chan bool {
	if len(paths) == 0 {
		return nil
	}
	expected := make(map[string]bool, len(paths))
	argumentBytes := 0
	for _, name := range paths {
		argumentBytes += len(name) + 3
		if argumentBytes > 8000 {
			// Keep argv safely below the Windows process limit. Preparation
			// through the NUL-delimited pathspec still supports long selections.
			return nil
		}
		info, err := os.Lstat(filepath.Join(root, name))
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		expected[filepath.ToSlash(filepath.Clean(name))] = true
	}
	ready := make(chan bool, 1)
	go func() {
		unchanged := make(chan bool, 1)
		go func() {
			args := append([]string{"diff-index", "--cached", "--quiet", "--ita-visible-in-index", "HEAD", "--"}, paths...)
			_, err := runGitCommandEnvironment(ctx, git, root, "", 4<<20, environment, args...)
			unchanged <- err == nil
		}()
		args := append([]string{"ls-files", "-v", "--stage", "-z", "--"}, paths...)
		output, err := runGitCommandEnvironment(ctx, git, root, "", 4<<20, environment, args...)
		isUnchanged := <-unchanged
		if err != nil || !isUnchanged {
			ready <- false
			return
		}
		for record := range strings.SplitSeq(strings.TrimSuffix(output, "\x00"), "\x00") {
			info, path, ok := strings.Cut(record, "\t")
			if !ok || !expected[path] ||
				!(strings.HasPrefix(info, "H 100644 ") || strings.HasPrefix(info, "H 100755 ")) ||
				!strings.HasSuffix(info, " 0") {
				ready <- false
				return
			}
			delete(expected, path)
		}
		ready <- len(expected) == 0
	}()
	return ready
}

func runProjectGit(ctx context.Context, directory string, action gitAction, input string, paths, openFiles []string) gitResult {
	result := gitResult{action: action}
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		result.fail = "找不到 Git，请安装 Git"
		return result
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if action == gitCommitSelected || action == gitAmendSelected {
		location, err := readGitCommitLocation(ctx, git, directory)
		if err != nil {
			result.fail = err.Error()
		} else if location.root == "" {
			result.fail = "此目录还没有 Git 仓库"
		} else {
			return runSelectedGitCommit(ctx, git, directory, location, action, input, paths)
		}
		return result
	}
	if action == gitRefresh {
		result.status, err = readGitStatus(ctx, git, directory)
		result.statusValid = err == nil
	} else {
		result.status.root, err = gitRepositoryRoot(ctx, git, directory)
	}
	if err != nil {
		result.fail = err.Error()
		return result
	}
	if action == gitRefresh {
		return result
	}
	if action != gitInit && result.status.root == "" {
		result.fail = "此目录还没有 Git 仓库"
		return result
	}
	repo := result.status.root
	if action == gitPull || action == gitPullRebase || action == gitPush {
		output, err := runGitCommand(ctx, git, repo, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--branch", "--untracked-files=no", "--no-ahead-behind")
		if err != nil {
			result.fail = err.Error()
			return result
		}
		header, _, _ := strings.Cut(output, "\x00")
		result.status.readHeading(header)
	}
	branch := result.status.branch
	switch action {
	case gitListIgnored, gitListMessages, gitListStashes:
		var args []string
		switch action {
		case gitListIgnored:
			args = []string{"ls-files", "--others", "--ignored", "--exclude-standard", "--directory", "-z"}
		case gitListMessages:
			args = []string{"log", "-12", "--format=%B", "-z"}
		case gitListStashes:
			args = []string{"stash", "list", "--format=%gd%x00%H%x00%gs", "-z"}
		}
		output, err := runGitCommand(ctx, git, repo, args...)
		if err != nil {
			result.fail = err.Error()
		} else {
			result.items = strings.Split(strings.TrimRight(output, "\x00"), "\x00")
			if output == "" {
				result.items = nil
			}
		}
		return result
	}
	if action == gitComparePushTarget {
		result.branchComparison, err = compareGitPushTarget(ctx, git, repo, input, paths)
		if err != nil {
			result.fail = err.Error()
		}
		return result
	}
	if action == gitListBranches || action == gitCompareBranch || action == gitCompareWorking {
		if action == gitListBranches {
			result.branches, err = readGitBranches(ctx, git, repo)
		} else {
			name := strings.TrimPrefix(strings.TrimPrefix(input, "refs/heads/"), "refs/remotes/")
			ref := gitBranchRef{name: name, ref: input}
			if action == gitCompareWorking {
				result.branchComparison, err = compareGitWorkingTree(ctx, git, repo, ref)
			} else {
				result.branchComparison, err = compareGitBranch(ctx, git, repo, ref)
			}
		}
		if err != nil {
			result.fail = err.Error()
		}
		return result
	}
	if action == gitInit {
		repo = directory
	}
	var args, follow []string
	var commandInput string
	var backup gitPullBackup
	switch action {
	case gitInit:
		if result.status.root == "" {
			args = []string{"init"}
		}
	case gitCreateBranch:
		if input == "" || strings.HasPrefix(input, "-") || strings.HasPrefix(input, "@{") {
			result.fail = "请输入有效的新分支名称"
			return result
		}
		args = []string{"switch", "-c", input}
		if len(paths) > 0 {
			base, err := gitBranchCommit(ctx, git, repo, paths[0])
			if err != nil {
				result.fail = err.Error()
				return result
			}
			args = append(args, base)
		}
	case gitSwitchBranch:
		if input == "" || strings.HasPrefix(input, "-") {
			result.fail = "请选择要切换的本地分支"
			return result
		}
		args = []string{"switch", "--no-guess", "--", input}
	case gitSwitchBranchRef:
		args, err = gitBranchSwitchArgs(ctx, git, repo, gitBranchRef{ref: input})
		if err != nil {
			result.fail = err.Error()
			return result
		}
	case gitInteractiveRebase:
		err = runGitInteractiveRebase(ctx, git, repo, input, paths)
		if err != nil {
			result.fail = err.Error()
		}
	case gitSwitchUpdate, gitUpdateBranch, gitSwitchRebase, gitMergeBranch, gitRebaseBranch, gitRenameBranch, gitDeleteBranch, gitPushBranch, gitContinueBranch, gitAbortBranch, gitSkipBranch:
		args, follow, err = gitSelectedBranchCommands(ctx, git, repo, action, input, paths)
		if err != nil {
			result.fail = err.Error()
			return result
		}
	case gitSwitchRevision:
		revision, err := gitBranchCommit(ctx, git, repo, input)
		if err != nil {
			result.fail = err.Error()
			return result
		}
		args = []string{"switch", "--detach", "--", revision}
	case gitCherryPickCommit, gitRevertCommit:
		args, err = gitReplayCommitArgs(ctx, git, repo, action, input, paths)
		if err != nil {
			result.fail = err.Error()
		}
	case gitResolveConflict:
		args, follow, err = gitConflictCommands(ctx, git, repo, input, paths)
		if err != nil {
			result.fail = err.Error()
		}
	case gitApplyPatch:
		status, readErr := readGitStatus(ctx, git, repo)
		if readErr != nil {
			result.fail = readErr.Error()
			return result
		}
		if status.operation != "" || status.hasConflicts() {
			result.fail = uiText("请先完成或中止当前 Git 操作")
			return result
		}
		if input == "" || len(input) > gitPatchSizeLimit {
			result.fail = uiText("请选择有效的 Git 补丁")
			return result
		}
		mapping := gitPatchMapping{strip: 1}
		if len(paths) != 0 {
			if len(paths) < 2 {
				result.fail = uiText("请重新检查补丁的目标路径")
				return result
			}
			var mappingErr error
			mapping, mappingErr = parseGitPatchMapping(paths[0], paths[1])
			if mappingErr != nil {
				result.fail = mappingErr.Error()
				return result
			}
		}
		var filters []string
		if len(paths) > 2 {
			files, readErr := readGitPatchFiles(ctx, git, repo, input, mapping, nil)
			if readErr == nil {
				filters, readErr = gitPatchFileFilters(ctx, git, repo, input, mapping, files, paths[2:])
			}
			if readErr != nil {
				result.fail = readErr.Error()
				return result
			}
		}
		args, commandInput = mapping.args(append(filters, "--whitespace=nowarn")...), input
	case gitRestoreRevision:
		args, err = gitRestoreRevisionArgs(ctx, git, repo, input, paths)
		if err != nil {
			result.fail = err.Error()
			return result
		}
	case gitRestoreHunk:
		err = restoreGitWorktreeHunk(ctx, git, repo, input, paths)
		if err != nil {
			result.fail = err.Error()
		}
	case gitRestoreWorktree:
		if len(paths) != 1 {
			result.fail = uiText("请选择一个已跟踪的文件")
			return result
		}
		fingerprint, err := gitRestoreFingerprint(ctx, git, repo, paths[0])
		if err != nil {
			result.fail = err.Error()
			return result
		}
		if fingerprint != input {
			result.fail = uiText("确认后文件或暂存版本已变更，请重新查看差异")
			return result
		}
		args = []string{"restore", "--worktree", "--", paths[0]}
	case gitStage, gitUnstage:
		for _, name := range paths {
			if filepath.IsAbs(name) || !gitPathWithin(repo, filepath.Join(repo, name)) {
				result.fail = "Git 路径不属于当前仓库"
				return result
			}
		}
		if len(paths) > 0 && action == gitStage {
			args = append([]string{"add", "-A", "--"}, paths...)
		}
		if len(paths) > 0 && action == gitUnstage {
			args = append([]string{"reset", "-q", "--"}, paths...)
		}
	case gitStageAll:
		args = []string{"add", "-A"}
	case gitCommit, gitAmend:
		if message := strings.TrimSpace(input); message != "" {
			args = []string{"commit"}
			if action == gitAmend {
				args = append(args, "--amend")
			}
			args = append(args, "-m", message)
		}
	case gitTaskStash:
		err = stashGitTask(ctx, git, repo, input, paths)
		if err != nil {
			result.fail = err.Error()
		}
	case gitStashSave:
		args = []string{"stash", "push", "-u"}
		if input := strings.TrimSpace(input); input != "" {
			args = append(args, "-m", input)
		}
	case gitStashApply, gitStashPop, gitStashDrop:
		ref, oid, _ := strings.Cut(input, "\x00")
		number := strings.TrimSuffix(strings.TrimPrefix(ref, "stash@{"), "}")
		index, refErr := strconv.Atoi(number)
		_, hashErr := hex.DecodeString(oid)
		if refErr != nil || index < 0 || ref != fmt.Sprintf("stash@{%d}", index) || hashErr != nil || len(oid) != 40 && len(oid) != 64 {
			result.fail = uiText("请选择有效的贮藏记录")
			return result
		}
		if action == gitStashDrop {
			status, err := readGitStatus(ctx, git, repo)
			if err != nil {
				result.fail = err.Error()
				return result
			}
			if status.pullBackup.oid == oid {
				result.fail = uiText("这条贮藏仍用于恢复拉取前的改动")
				return result
			}
		}
		current, err := runGitCommand(ctx, git, repo, "rev-parse", "--verify", ref)
		if err != nil || strings.TrimSpace(current) != oid {
			result.fail = uiText("贮藏列表已变更，请刷新后重试")
			return result
		}
		args = []string{"stash", "apply", "--", oid}
		if action == gitStashPop {
			args = []string{"stash", "pop", "--", ref}
		} else if action == gitStashDrop {
			args = []string{"stash", "drop", "--", ref}
		}
	case gitFetch:
		args = []string{"fetch", "--all", "--prune"}
	case gitPull, gitPullRebase:
		branch, upstream, batchUpdate := strings.Cut(input, "\x00")
		if batchUpdate && (branch != result.status.branch || upstream != result.status.tracking) {
			result.fail = uiText("分支或上游已变化，请重新发起拉取。")
			return result
		}
		if result.status.tracking == "" {
			result.fail = "当前分支没有上游，请先推送此分支或在终端设置上游"
			return result
		}
		args = gitPullArgs()
		if action == gitPullRebase {
			args = gitRebasePullArgs()
		} else if batchUpdate {
			args = append(args, "--no-recurse-submodules")
		}
	case gitPullWithStash, gitPullRebaseWithStash:
		backup, err = stashGitPullChanges(ctx, git, repo, input)
		if err != nil {
			result.fail = err.Error()
		}
		args = gitPullArgs()
		if action == gitPullRebaseWithStash {
			args = gitRebasePullArgs()
		}
	case gitRestorePullStash:
		var status gitStatus
		status, err = readGitStatus(ctx, git, repo)
		if err == nil {
			result.restoringPullBackup = true
			result.note, err = restoreGitPullBackup(ctx, git, status, status.pullBackup, true)
		}
		if err != nil {
			result.fail = err.Error()
		}
	case gitPush:
		if branch == "" || strings.HasPrefix(branch, "HEAD ") {
			result.fail = "请先在终端切换到要推送的分支"
			return result
		}
		remote := input
		if remote == "" {
			result.fail = "请先选择远程仓库"
			return result
		}
		if !strings.HasPrefix(remote, "-") {
			target := branch
			if qualified, _, ok := strings.Cut(result.status.tracking, " "); ok || qualified != "" {
				if name, ok := strings.CutPrefix(qualified, remote+"/"); ok {
					target = name
				}
			}
			args = []string{"push", "--set-upstream", "--", remote, "HEAD:refs/heads/" + target}
		}
	case gitCreateTag, gitDeleteTag, gitPushTag:
		args, err = gitTagArgs(ctx, git, repo, action, input, paths)
		if err != nil {
			result.fail = err.Error()
			return result
		}
	case gitRenameRemote, gitRemoveRemote:
		args, err = gitRemoteManageArgs(ctx, git, repo, action, input, paths)
		if err != nil {
			result.fail = err.Error()
			return result
		}
	case gitEditRemote:
		args, err = gitRemoteEditArgs(ctx, git, repo, input, paths)
		if err != nil {
			result.fail = err.Error()
			return result
		}
	case gitAddRemote:
		address := strings.TrimSpace(input)
		name := "origin"
		if len(paths) == 1 {
			name = paths[0]
		}
		if name != "" && !strings.HasPrefix(name, "-") && validGitRemoteAddress(address) {
			args = []string{"remote", "add", "--", name, address}
		}
	}
	direct := action == gitRestorePullStash || action == gitTaskStash || action == gitRestoreHunk || action == gitInteractiveRebase
	if len(args) == 0 && result.fail == "" && !direct {
		result.fail = fmt.Sprintf(uiText("缺少%s所需的参数"), action)
		return result
	}
	executed := direct && result.fail == ""
	if result.fail == "" && !direct {
		_, err = runGitCommandEnvironment(ctx, git, repo, commandInput, 4<<20, []string{"GIT_EDITOR=true"}, args...)
		executed = err == nil
	}
	if executed && len(follow) > 0 {
		_, err = runGitCommandEnvironment(ctx, git, repo, "", 4<<20, []string{"GIT_EDITOR=true"}, follow...)
	}
	if err != nil {
		result.fail = err.Error()
	} else if action == gitCommit || action == gitAmend || action == gitCherryPickCommit || action == gitRevertCommit {
		result.committed = true
	}
	refresh, refreshErr := readGitStatus(ctx, git, directory)
	result.statusValid = refreshErr == nil
	if refreshErr == nil {
		result.status = refresh
	} else if result.fail == "" {
		result.fail = "操作完成，刷新状态失败：" + refreshErr.Error()
	}
	if action == gitPull || action == gitPullRebase || action == gitUpdateBranch || action == gitSwitchUpdate {
		result.pullBlocked = gitPullOverwritePaths(result.fail)
		if action == gitPullRebase && result.pullBlocked == nil && result.statusValid {
			result.pullBlocked = gitRebaseBlockedPaths(result.fail, refresh.changes)
		}
	}
	if backup.oid != "" {
		if !result.statusValid || refresh.operation != "" || refresh.hasConflicts() {
			if saveErr := saveGitPullBackup(backup); saveErr != nil {
				result.fail = strings.TrimSpace(result.fail + "\n" + saveErr.Error())
			} else {
				result.status.pullBackup = backup
			}
		} else {
			result.restoringPullBackup = true
			note, restoreErr := restoreGitPullBackup(ctx, git, refresh, backup, false)
			result.note = note
			if restoreErr != nil {
				result.fail = strings.TrimSpace(result.fail + "\n" + restoreErr.Error())
			}
		}
	} else if result.fail == "" && result.statusValid && refresh.operation == "" && refresh.branch == refresh.pullBackup.branch &&
		(action == gitContinueBranch || action == gitAbortBranch || action == gitSkipBranch) && refresh.pullBackup.oid != "" {
		result.restoringPullBackup = true
		result.note, err = restoreGitPullBackup(ctx, git, refresh, refresh.pullBackup, true)
		if err != nil {
			result.fail = err.Error()
		}
	}
	if result.restoringPullBackup {
		if status, refreshErr := readGitStatus(ctx, git, directory); refreshErr == nil {
			result.status, result.statusValid = status, true
		} else {
			result.statusValid = false
			result.fail = strings.TrimSpace(result.fail + "\n" + refreshErr.Error())
		}
	}
	if action.updatesOpenFiles() && (executed || action == gitTaskStash || backup.oid != "" || result.restoringPullBackup || result.status.operation != "" || result.status.hasConflicts()) {
		result.updated = make(map[string]document)
		for _, file := range openFiles {
			if !gitPathWithin(repo, file) {
				continue
			}
			if doc, err := readDocument(file); err == nil {
				result.updated[file] = doc
			} else if errors.Is(err, os.ErrNotExist) {
				result.missing = append(result.missing, file)
			}
		}
	}
	return result
}
