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
	mapping, push            gitUpstream
	pushDefault              string
	sources                  map[string]gitFetchSource
	root, branch, tracking   string
	operation, operationHead string
	remotes                  []string
	changes                  []gitChange
	hasCommit                bool
	pullBackupFile           string
	pullBackup               gitPullBackup
}

func (status gitStatus) branchRef() gitBranchRef {
	upstream := status.mapping.local
	if upstream == "" {
		upstream = status.tracking
	}
	return gitBranchRef{name: status.branch, ref: "refs/heads/" + status.branch,
		upstream: upstream, mapping: status.mapping, push: status.push, pushDefault: status.pushDefault}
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
	switch action {
	case gitShelfSave, gitShelfFile, gitUndoLocal, gitResetTo, gitFixup, gitReverseFile, gitRestoreMany, gitFromStash, gitChoosePull, gitIgnorePath, gitSubmodules:
		return true
	}
	return action == gitPull || action == gitPullRebase || action == gitPullWithStash || action == gitPullRebaseWithStash || action == gitRestorePullStash || action == gitCreateBranch || action == gitSwitchBranch || action == gitSwitchBranchRef ||
		action == gitSwitchRevision || action == gitSwitchUpdate || action == gitUpdateBranch || action == gitSwitchRebase ||
		action == gitMergeBranch || action == gitRebaseBranch || action == gitInteractiveRebase || action == gitContinueBranch || action == gitAbortBranch || action == gitSkipBranch ||
		action == gitCherryPickCommit || action == gitRevertCommit || action == gitApplyPatch ||
		action == gitStashSave || action == gitTaskStash || action == gitStashApply || action == gitStashPop || action == gitResolveConflict || action == gitRestoreWorktree || action == gitRestoreHunk || action == gitRestoreRevision
}

type gitResult struct {
	fixup                        *gitRepoPlan
	status                       gitStatus
	action                       gitAction
	updated                      map[string]document
	missing                      []string
	branches                     []gitBranchRef
	branchComparison             gitBranchComparison
	pushTarget                   gitPushDestination
	pushChecks                   []gitPushCheck
	report                       *gitSyncReport
	switched                     []string
	affectedRepositories         []string
	items                        []string
	batch                        []gitBatchOutcome
	fail                         string
	committed                    bool
	pullBlocked                  []string
	localCollision               bool
	pullPlan                     *gitRepoPlan
	note                         string
	backupRef                    string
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
	start := time.Now()
	err := runEditorTool(cmd)
	if log, ok := ctx.Value(gitConsoleKey{}).(*gitConsole); ok {
		log.record(directory, args, start, err != nil || stdout.overflow)
	}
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
		output, err := runGitCommand(ctx, git, directory, "remote", "-v")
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
	status.remotes, status.sources = gitRemoteSources(remote.text)
	if status.hasCommit && status.branch != "" && !strings.HasPrefix(status.branch, "HEAD ") &&
		(status.tracking != "" || len(status.remotes) > 0) {
		branch, _ := readGitBranchRef(ctx, git, status.root, "refs/heads/"+status.branch)
		status.mapping, status.push, status.pushDefault = branch.mapping, branch.push, branch.pushDefault
	}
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
	reviewed    *[32]byte
	branch      *string
	partial     string
	staged      bool
	fixup       string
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
	result.committed, err = commitSelectedGitFiles(ctx, git, location, message, paths, action == gitAmendSelected || action == gitAmend)
	if err != nil {
		result.fail = err.Error()
	}
	statusLocation := gitCommitLocation{}
	if result.committed && err == nil {
		statusLocation = location
		result.statusReadAt = time.Now()
	}
	if result.committed && result.fail == "" {
		result.report = gitCommitReport(ctx, git, location.root)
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
	if !location.staged && (strings.TrimSpace(message) == "" || len(paths) == 0 && !amend) {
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
	if location.branch != nil {
		current, err := runGitCommand(ctx, git, root, "branch", "--show-current")
		if err != nil || strings.TrimSpace(current) != *location.branch {
			return false, errors.New(uiText("当前分支已变化，请刷新后重新提交。"))
		}
	}
	attempt := gitCommitAttempt{root: root, paths: paths}
	if location.staged {
		attempt.action = gitCommit
	}
	if location.reviewed != nil {
		version, err := readGitCommitReviewVersion(ctx, git, attempt)
		if err != nil {
			return false, err
		}
		if version != *location.reviewed {
			return false, errors.New(uiText("提交内容已变化，请重新审阅。"))
		}
	}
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
	if location.staged {
		// The real index already contains this tree. Leave it intact even
		// when a hook writes extra files to the temporary index.
		head, err := gitCommitHead(ctx, git, root)
		if err != nil {
			return false, err
		}
		args := []string{"commit"}
		if amend {
			args = append(args, "--amend")
		}
		if location.fixup != "" {
			args = append(args, "--fixup="+location.fixup)
		} else if message != "" {
			args = append(args, "-m", strings.TrimSpace(message))
		}
		commit, err := runCheckedGitCommit(ctx, git, root, head, "", environment, environment, args)
		return commit != "", err
	}
	var commitErr error
	if location.partial != "" {
		if len(paths) != 1 || amend {
			return false, os.ErrInvalid
		}
		head, err := runGitCommand(ctx, git, root, "rev-parse", "--verify", "HEAD")
		if err != nil {
			return false, err
		}
		var committed bool
		committed, commitErr = commitGitPartial(ctx, git, root, temporaryPath, head, paths[0], message, location.partial)
		if !committed {
			return false, commitErr
		}
	} else {
		var indexReady <-chan bool
		if original != nil {
			indexReady = checkSelectedGitIndex(ctx, git, root, paths, environment)
		}
		previousHead, err := gitCommitHead(ctx, git, root)
		if err != nil {
			return false, err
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
		// --only constructs its own index. Exclude unrelated staged entries
		// from the expected tree even when a hook re-adds them.
		review := temporaryPath + ".review"
		defer os.Remove(review)
		defer os.Remove(review + ".lock")
		expected := []string{"GIT_INDEX_FILE=" + review}
		if previousHead != "" {
			if _, err := runGitCommandEnvironment(ctx, git, root, "", 4<<20, expected, "read-tree", previousHead); err != nil {
				return false, err
			}
		}
		if pathspec != "" {
			if _, err := runGitCommandEnvironment(ctx, git, root, pathspec, 4<<20, expected, "add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
				return false, err
			}
		}
		// Git's --only command will independently read these paths again.
		// If the files changed during staging, keep the previous review stale.
		if location.reviewed != nil {
			version, err := readGitCommitReviewVersion(ctx, git, attempt)
			if err != nil {
				return false, err
			}
			if version != *location.reviewed {
				return false, errors.New(uiText("提交内容已变化，请重新审阅。"))
			}
		}
		commit, issue := runCheckedGitCommit(ctx, git, root, previousHead, pathspec, environment, expected, args)
		if commit == "" {
			return false, issue
		}
		commitErr = issue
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
	if action == gitPull || action == gitPullRebase || action == gitPullWithStash || action == gitPullRebaseWithStash {
		branch, selection, _ := strings.Cut(input, "\x00")
		if tracking, key, ok := strings.Cut(selection, "\x00"); ok {
			if err := checkGitFetchSource(ctx, git, repo, tracking, key); err != nil {
				result.fail = err.Error()
				return result
			}
			input = branch + "\x00" + tracking
		}
	}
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
			if action == gitListStashes {
				shelves, err := readGitShelves(ctx, git, repo)
				if err != nil {
					result.fail = err.Error()
				} else {
					result.items = append(result.items, shelves...)
				}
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
		args = []string{"switch", "--no-overwrite-ignore", "--no-guess", "--", input}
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
	case gitSwitchUpdate, gitUpdateBranch, gitSwitchRebase, gitMergeBranch, gitRebaseBranch, gitRenameBranch, gitDeleteBranch, gitContinueBranch, gitAbortBranch, gitSkipBranch:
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
		args = []string{"switch", "--no-overwrite-ignore", "--detach", "--", revision}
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
		if strings.TrimSpace(input) == "" {
			result.fail = uiText("请选择文件并填写提交说明")
			return result
		}
		location, err := readGitCommitLocation(ctx, git, repo)
		if err != nil {
			result.fail = err.Error()
			return result
		}
		location.staged = true
		return runSelectedGitCommit(ctx, git, directory, location, action, input, nil)
	case gitTaskStash:
		err = stashGitTask(ctx, git, repo, input, paths)
		if err != nil {
			result.fail = err.Error()
		}
	case gitShelfSave:
		err = saveGitShelf(ctx, git, repo, input)
	case gitStashSave:
		args = []string{"stash", "push", "-u"}
		if input := strings.TrimSpace(input); input != "" {
			args = append(args, "-m", input)
		}
	case gitStashApply, gitStashPop, gitStashDrop:
		ref, oid, _ := strings.Cut(input, "\x00")
		if strings.HasPrefix(ref, gitShelfActive) || strings.HasPrefix(ref, gitShelfApplied) {
			err = applyGitShelf(ctx, git, repo, ref, oid, action)
			break
		}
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
	case gitPullWithStash, gitPullRebaseWithStash:
		branch, _, _ = strings.Cut(input, "\x00")
		backup, err = stashGitPullChanges(ctx, git, repo, input)
		if err != nil {
			result.fail = err.Error()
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
	case gitPush, gitPushBranch:
		ref, remote := "refs/heads/"+branch, input
		if action == gitPushBranch {
			if len(paths) != 1 || !strings.HasPrefix(input, "refs/heads/") {
				result.fail = uiText("请选择本地分支")
				return result
			}
			ref, remote = input, paths[0]
		} else if branch == "" || strings.HasPrefix(branch, "HEAD ") {
			result.fail = "请先在终端切换到要推送的分支"
			return result
		}
		if remote == "" || strings.HasPrefix(remote, "-") {
			result.fail = "请先选择远程仓库"
			return result
		}
		sourceBranch, readErr := readGitBranchRef(ctx, git, repo, ref)
		upstream := sourceBranch.mapping
		target := gitPushTarget(sourceBranch, remote)
		if readErr != nil || target == "" {
			result.fail = uiText("无法确认上游映射，请检查远程配置。")
			return result
		}
		plan, err := readGitPushPlan(ctx, repo, ref, remote, target)
		if err != nil {
			result.fail = err.Error()
			return result
		}
		if plan.upstream != upstream {
			result.fail = uiText("上游映射已变化，请刷新仓库后重新审阅。")
			return result
		}
		result = runReviewedGitPush(ctx, plan)
		result.action = action
		return result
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
	pull := action == gitPull || action == gitPullRebase || action == gitPullWithStash || action == gitPullRebaseWithStash || action == gitUpdateBranch && len(args) == 0
	direct := pull || action == gitRestorePullStash || action == gitTaskStash || action == gitRestoreHunk || action == gitInteractiveRebase || action == gitShelfSave ||
		(action == gitStashApply || action == gitStashPop || action == gitStashDrop) && (strings.HasPrefix(input, gitShelfActive) || strings.HasPrefix(input, gitShelfApplied))
	if len(args) == 0 && result.fail == "" && !direct {
		result.fail = fmt.Sprintf(uiText("缺少%s所需的参数"), action)
		return result
	}
	var before, updateRef string
	var update gitPullResult
	if result.fail == "" {
		switch action {
		case gitPull, gitPullRebase, gitPullWithStash, gitPullRebaseWithStash:
			updateRef = "HEAD"
		case gitUpdateBranch, gitSwitchUpdate:
			updateRef = input
			if pull {
				updateRef = "HEAD"
				branch = strings.TrimPrefix(input, "refs/heads/")
			}
		}
		if updateRef != "" {
			before, _ = gitBranchCommit(ctx, git, repo, updateRef)
		}
	}
	executed := direct && result.fail == ""
	if result.fail == "" && !direct {
		_, err = runGitCommandEnvironment(ctx, git, repo, commandInput, 4<<20, []string{"GIT_EDITOR=true"}, args...)
		executed = err == nil
	}
	if executed && action == gitSwitchUpdate {
		updateRef = "HEAD"
		before, _ = gitBranchCommit(ctx, git, repo, updateRef)
	}
	if executed && (pull || action == gitSwitchUpdate) {
		method := "default"
		if action == gitPullRebase || action == gitPullRebaseWithStash {
			method = "rebase"
		}
		err = pullGitBranch(ctx, git, repo, branch, before, gitUpstream{}, method, &update)
	}
	if executed && action == gitSwitchRebase && len(follow) > 0 {
		err = checkGitIntegration(ctx, git, repo, "HEAD", follow[len(follow)-1], true)
	}
	if executed && err == nil && len(follow) > 0 {
		_, err = runGitCommandEnvironment(ctx, git, repo, "", 4<<20, []string{"GIT_EDITOR=true"}, follow...)
	}
	if err != nil {
		result.fail = err.Error()
	} else if action == gitCherryPickCommit || action == gitRevertCommit {
		result.committed = true
		result.report = gitCommitReport(ctx, git, repo)
	}
	if before != "" && result.fail == "" {
		result.report = gitUpdateReport(ctx, git, repo, before, updateRef, update)
	}
	refresh, refreshErr := readGitStatus(ctx, git, directory)
	result.statusValid = refreshErr == nil
	if refreshErr == nil {
		result.status = refresh
	} else if result.fail == "" {
		result.fail = "操作完成，刷新状态失败：" + refreshErr.Error()
	}
	var collision *gitLocalPathConflict
	if (pull || action == gitSwitchUpdate) && errors.As(err, &collision) {
		result.pullBlocked, result.localCollision = collision.paths, true
	} else if action == gitPull || action == gitPullRebase || action == gitUpdateBranch || action == gitSwitchUpdate {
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
		result.readGitOpenFiles(repo, openFiles)
	}
	return result
}

func (result *gitResult) readGitOpenFiles(repo string, openFiles []string) {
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
