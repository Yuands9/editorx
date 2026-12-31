package editor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

const (
	gitUndoLocal          gitAction = "撤销最近的本地提交"
	gitResetTo            gitAction = "重置到此提交"
	gitFixup              gitAction = "追加暂存改动到此提交"
	gitReverseFile        gitAction = "撤销此文件的提交改动"
	gitRestoreMany        gitAction = "还原所选文件"
	gitIgnorePath         gitAction = "加入 .gitignore"
	gitFromStash          gitAction = "从贮藏创建分支"
	gitTrackRemote        gitAction = "设置当前分支的上游"
	gitDeleteRemoteBranch gitAction = "删除远程分支"
	gitChoosePull         gitAction = "指定远程和分支拉取"
	gitWorktrees          gitAction = "管理工作树"
	gitSubmodules         gitAction = "初始化并更新子模块"
	gitHosting            gitAction = "远端仓库与协作"
)

type gitRepoPlan struct {
	resumeFixup                                                         bool
	action                                                              gitAction
	root, branch, head, revision, parent, ref, remote, target, endpoint string
	protected, choice, name, mode, detail                               string
	choices, paths                                                      []string
	replay, added                                                       []string
	replayTitles, staged, indexOnly                                     []string
	discardIndex                                                        bool
	resetCurrent, resetTarget                                           string
	resetSummary                                                        string
	resetFiles                                                          []gitChange
	resetFileCount                                                      int
	resetProblem                                                        string
	pausedReason                                                        string
	hardBlocked                                                         []string
	addresses                                                           map[string]string
	sources                                                             map[string]gitFetchSource
	mappings                                                            map[string]gitUpstream
	fingerprint                                                         [32]byte
	index                                                               [32]byte
	update                                                              *gitPullResult
}

type gitFixupPaused struct {
	commit string
	cause  error
}

func (e *gitFixupPaused) Error() string {
	return fmt.Sprintf(uiText("追加提交 %s 已创建，变基未完成。%s"), e.commit[:8], e.cause)
}

type gitRepoDialog struct {
	open, confirmed, expandReplay bool
	backup                        bool
	plan                          gitRepoPlan
	read                          *ui.EffectState[gitRepoPlan, int]
	name                          ui.Field
	problem                       string
	preview                       *gitReviewState
}

func (m *editorApp) gitManagementMenu(c ui.C, items *ui.MenuItems, root string) {
	items.Sub(uiText("仓库与协作"), func(menu *ui.MenuItems) {
		for _, action := range []gitAction{gitWorktrees, gitSubmodules, gitChoosePull, gitTrackRemote, gitHosting} {
			if menu.Item(uiText(string(action)) + "…").Disabled(root == "").Clicked() {
				c.After(func() {
					if action == gitHosting && m.active != nil && m.active.doc.path != "" && gitPathWithin(root, m.active.doc.path) {
						if path, err := filepath.Rel(root, m.active.doc.path); err == nil {
							m.openGitRepoAction(action, root, "", filepath.ToSlash(path))
							return
						}
					}
					m.openGitRepoAction(action, root, "")
				})
			}
		}
	})
}

func (m *editorApp) openGitRepoAction(action gitAction, root, revision string, paths ...string) {
	if m.tools.git.request != nil || root == "" {
		return
	}
	m.workspaceToolbar.git.open = false
	input := gitRepoPlan{action: action, root: root, revision: revision, paths: slices.Clone(paths), protected: m.gitActivity.preferences.Protected}
	d := &gitRepoDialog{open: true, plan: input}
	d.read = ui.NewEffect[gitRepoPlan, int](func(ctx context.Context) (gitRepoPlan, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		return prepareGitRepoPlan(ctx, input)
	})
	m.gitActivity.action = d
}

func prepareGitRepoPlan(ctx context.Context, p gitRepoPlan) (gitRepoPlan, error) {
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return p, err
	}
	status, err := readGitStatus(ctx, git, p.root)
	if err != nil {
		return p, err
	}
	if !editorPathsEqual(status.root, p.root) {
		return p, errors.New(uiText("Git 仓库路径已变更"))
	}
	p.branch = status.branch
	p.head, err = gitBranchCommit(ctx, git, p.root, "HEAD")
	if err != nil && p.action != gitIgnorePath && p.action != gitHosting {
		return p, err
	}
	if (status.operation != "" || status.hasConflicts()) && p.action != gitHosting {
		return p, errors.New(uiText("请先完成或中止当前 Git 操作"))
	}
	if p.action == gitHosting {
		p.choices = status.remotes
		if len(p.choices) == 0 {
			return p, errors.New(uiText("请先选择远程仓库"))
		}
		p.choice = p.choices[0]
		if slices.Contains(p.choices, "origin") {
			p.choice = "origin"
		}
		p.addresses = make(map[string]string)
		for _, remote := range status.remotes {
			address, err := runGitCommand(ctx, git, p.root, "remote", "get-url", "--", remote)
			if err == nil {
				p.addresses[remote] = strings.TrimSpace(address)
			}
		}
		return p, nil
	}
	switch p.action {
	case gitUndoLocal, gitResetTo, gitFixup:
		if strings.HasPrefix(status.branch, "HEAD ") || status.branch == "" {
			return p, errors.New(uiText("请选择本地分支"))
		}
		for _, change := range status.changes {
			if p.action == gitResetTo {
				p.hardBlocked = append(p.hardBlocked, change.path)
			}
			if !change.staged() {
				continue
			}
			p.staged = append(p.staged, change.path)
			if change.unstaged() {
				p.indexOnly = append(p.indexOnly, change.path)
			}
			if change.status[0] == 'D' {
				p.added = append(p.added, change.path)
			} else if change.status[0] == 'R' {
				p.added = append(p.added, change.original)
			}
		}
		if p.action == gitUndoLocal {
			if p.revision != "" && p.revision != p.head {
				return p, errors.New(uiText("仅可撤销当前分支最近一次本地提交"))
			}
			refs, err := runGitCommand(ctx, git, p.root, "for-each-ref", "--contains="+p.head, "--format=%(refname)", "refs/remotes")
			if err != nil {
				return p, err
			}
			if strings.TrimSpace(refs) != "" {
				return p, errors.New(uiText("此提交已经出现在远程分支中，请使用反向提交"))
			}
			if status.hasStaged() {
				return p, errors.New(uiText("请先处理暂存区改动"))
			}
			p.revision, err = gitBranchCommit(ctx, git, p.root, "HEAD^")
			if err != nil {
				return p, err
			}
			p.mode = "mixed"
			p.detail = uiText("保留文件内容，将最近提交移回本地变更。")
		} else {
			if _, err = runGitCommand(ctx, git, p.root, "merge-base", "--is-ancestor", p.revision, p.head); err != nil {
				return p, errors.New(uiText("所选提交不在当前分支中"))
			}
			p.mode = "soft"
			if p.action == gitFixup {
				if !status.hasStaged() {
					return p, errors.New(uiText("请先暂存要追加的改动"))
				}
				for _, change := range status.changes {
					if change.unstaged() || change.status == "??" {
						return p, errors.New(uiText("请先处理未暂存的改动"))
					}
				}
				published, err := runGitCommand(ctx, git, p.root, "for-each-ref", "--contains="+p.revision, "--format=%(refname)", "refs/remotes")
				if err != nil {
					return p, err
				}
				if strings.TrimSpace(published) != "" {
					return p, errors.New(uiText("选中的范围包含已获取的远端分支上的提交"))
				}
				parents, err := runGitCommand(ctx, git, p.root, "show", "-s", "--format=%H %P%x00%h %s", "--no-notes", p.revision, "--")
				if err != nil {
					return p, err
				}
				parents, subject, _ := strings.Cut(parents, "\x00")
				fields := strings.Fields(parents)
				if len(fields) == 2 {
					p.parent = fields[1]
				}
				rows, err := runGitCommand(ctx, git, p.root, "log", "--reverse", "--format=%H %P%x00%h %s", p.revision+".."+p.head, "--")
				if err != nil {
					return p, err
				}
				last := p.revision
				for line := range strings.SplitSeq(strings.TrimSpace(rows), "\n") {
					if line == "" {
						continue
					}
					chain, title, _ := strings.Cut(line, "\x00")
					id, parent, _ := strings.Cut(chain, " ")
					if parent != last {
						return p, errors.New(uiText("请选择当前分支上连续且不含合并提交的一段历史"))
					}
					p.replay = append(p.replay, id)
					p.replayTitles = append(p.replayTitles, title)
					last = id
				}
				if len(fields) == 0 || len(fields) > 2 || fields[0] != p.revision || last != p.head {
					return p, errors.New(uiText("请选择当前分支上连续且不含合并提交的一段历史"))
				}
				p.detail = uiText("目标提交") + " · " + strings.TrimSpace(subject) + "\n" +
					fmt.Sprintf(uiText("合入全部暂存改动，按原顺序重放后续 %d 条提交。"), len(p.replay)) + "\n" +
					uiText("暂存文件") + "\n" + strings.Join(p.staged, "\n")
				if len(p.replay) != 0 {
					paths, err := gitReplayPaths(ctx, git, p.root, p.parent, p.head)
					if err != nil {
						return p, err
					}
					p.added = append(p.added, paths...)
					if err := checkGitCheckoutPaths(ctx, git, p.root, p.added); err != nil {
						p.resetProblem = err.Error()
					}
				}
			}
		}
		if p.action != gitFixup {
			if err := p.describeReset(ctx, git); err != nil {
				return p, err
			}
		}
		p.index, err = readGitCommitReviewVersion(ctx, git, gitCommitAttempt{root: p.root, action: gitCommit})
	case gitShelfFile:
		if len(p.paths) != 1 || !filepath.IsLocal(p.paths[0]) {
			return p, os.ErrInvalid
		}
		p.detail = uiText("只应用所选文件的改动，保留原记录。")
	case gitReverseFile:
		if len(p.paths) != 1 || !filepath.IsLocal(p.paths[0]) {
			return p, os.ErrInvalid
		}
		p.parent, err = gitBranchCommit(ctx, git, p.root, p.revision+"^")
		if err != nil {
			return p, err
		}
		p.detail = uiText("反向应用该提交中所选文件的改动，结果保留在工作区。")
	case gitRestoreMany:
		if len(p.paths) == 0 {
			return p, os.ErrInvalid
		}
		for _, name := range p.paths {
			if !slices.ContainsFunc(status.changes, func(change gitChange) bool { return change.path == name && change.canRestoreWorktree() }) {
				return p, errors.New(uiText("请选择有未暂存改动的已跟踪文件"))
			}
		}
		p.index, err = readGitCommitReviewVersion(ctx, git, gitCommitAttempt{root: p.root, action: gitCommit})
		p.detail = uiText("用暂存区版本还原以下文件，未暂存的改动将丢失。")
	case gitIgnorePath:
		if len(p.paths) != 1 || !filepath.IsLocal(p.paths[0]) || strings.ContainsAny(p.paths[0], "\r\n") || p.paths[0] == ".gitignore" {
			return p, os.ErrInvalid
		}
		p.detail = uiText("将此路径加入仓库根目录的 .gitignore。")
		p.paths = append(p.paths, ".gitignore")
	case gitFromStash:
		if len(status.changes) != 0 {
			return p, errors.New(uiText("请先提交或贮藏工作区变更"))
		}
		p.revision, err = gitBranchCommit(ctx, git, p.root, p.revision)
		if err != nil {
			return p, err
		}
		if _, err := p.checkStashBranch(ctx, git); err != nil {
			return p, err
		}
		p.detail = uiText("从贮藏时的基线创建分支并应用改动，保留原贮藏。")
	case gitChoosePull, gitTrackRemote, gitDeleteRemoteBranch:
		p.sources = status.sources
		rules, err := readGitFetchRules(ctx, git, p.root)
		if err != nil {
			return p, err
		}
		p.mappings = make(map[string]gitUpstream)
		branches, err := readGitBranches(ctx, git, p.root)
		if err != nil {
			return p, err
		}
		for _, branch := range branches {
			if branch.remote() {
				mapping := rules.upstream(branch.ref)
				if mapping.branch() == "" || status.sources[mapping.remote].key == "" {
					continue
				}
				p.mappings[branch.name] = mapping
				p.choices = append(p.choices, branch.name)
			}
		}
		if len(p.choices) == 0 {
			return p, errors.New(uiText("此仓库没有所选分支，请刷新或先获取远程更新"))
		}
		p.choice = p.choices[0]
		if slices.Contains(p.choices, status.tracking) {
			p.choice = status.tracking
		}
		if p.revision != "" {
			p.choice = strings.TrimPrefix(p.revision, "refs/remotes/")
		}
		mapping, ok := p.mappings[p.choice]
		if !ok {
			return p, errors.New(uiText("无法确认上游映射，请检查远程配置。"))
		}
		p.mode = "default"
		if p.action == gitDeleteRemoteBranch {
			p.remote, p.target = mapping.remote, mapping.branch()
			if p.target == "" || gitBranchProtected(p.protected, p.target) {
				return p, errors.New(uiText("无法删除受保护分支"))
			}
			endpoints, err := gitPushEndpoints(ctx, git, p.root, p.remote)
			if err != nil || len(endpoints) != 1 {
				return p, errors.New(uiText("请检查远程仓库的推送地址"))
			}
			p.endpoint = endpoints[0]
			p.ref, err = gitPushRemoteHead(ctx, git, p.root, "refs/heads/"+p.target, endpoints)
			if err != nil || p.ref == "" {
				return p, errors.New(uiText("无法读取远程推送目标，请检查网络或凭据后重试"))
			}
			fetched, err := gitBranchCommit(ctx, git, p.root, "refs/remotes/"+p.choice)
			if err != nil || fetched != p.ref {
				return p, errors.New(uiText("请先获取远程更新并重新审阅"))
			}
			p.detail = uiText("远程分支") + " · " + p.remote + " / " + mapping.ref + "\n" +
				uiText("推送地址") + " · " + gitEndpointLabel(p.remote, p.endpoint).label + "\n" + p.ref
		}
	case gitWorktrees:
		output, err := runGitCommand(ctx, git, p.root, "worktree", "list", "--porcelain", "-z")
		if err != nil {
			return p, err
		}
		for _, field := range strings.Split(output, "\x00") {
			if name, ok := strings.CutPrefix(field, "worktree "); ok {
				p.choices = append(p.choices, filepath.FromSlash(name))
			}
		}
		if len(p.choices) == 0 {
			return p, os.ErrNotExist
		}
		p.choice = p.choices[0]
		p.detail = uiText("仅可移除其他干净的附加工作树，保留分支和提交。")
	case gitSubmodules:
		p.detail, err = runGitCommand(ctx, git, p.root, "submodule", "status", "--recursive")
		if err == nil && p.detail == "" {
			return p, errors.New(uiText("此仓库没有子模块"))
		}
	}
	if err != nil {
		return p, err
	}
	if len(p.paths) > 0 && p.action != gitHosting {
		p.fingerprint, err = readGitCommitReviewVersion(ctx, git, gitCommitAttempt{root: p.root, paths: p.paths})
	}
	return p, err
}

func gitRemoteTarget(remotes []string, choice string) (string, string) {
	var selected string
	for _, remote := range remotes {
		if strings.HasPrefix(choice, remote+"/") && len(remote) > len(selected) {
			selected = remote
		}
	}
	if selected == "" {
		return "", ""
	}
	return selected, strings.TrimPrefix(choice, selected+"/")
}

func (p gitRepoPlan) execute(ctx context.Context, git string) error {
	status, err := readGitStatus(ctx, git, p.root)
	if err != nil {
		return err
	}
	changed := errors.New(uiText("分支或变更状态已变化，请刷新后重新审阅。"))
	head, _ := gitBranchCommit(ctx, git, p.root, "HEAD")
	if head != p.head || status.branch != p.branch || !editorPathsEqual(status.root, p.root) || status.operation != "" || status.hasConflicts() {
		return changed
	}
	if p.index != ([32]byte{}) && p.action != gitFixup {
		index, err := readGitCommitReviewVersion(ctx, git, gitCommitAttempt{root: p.root, action: gitCommit})
		if err != nil || index != p.index {
			return changed
		}
	}
	if p.fingerprint != ([32]byte{}) {
		version, err := readGitCommitReviewVersion(ctx, git, gitCommitAttempt{root: p.root, paths: p.paths})
		if err != nil || version != p.fingerprint {
			return changed
		}
	}
	var args []string
	switch p.action {
	case gitUndoLocal, gitResetTo:
		if !slices.Contains([]string{"mixed", "soft", "keep", "hard"}, p.mode) {
			return os.ErrInvalid
		}
		if p.mode == "hard" && len(status.changes) != 0 {
			return errors.New(uiText("请先提交或贮藏工作区变更"))
		}
		if p.mode == "hard" || p.mode == "keep" {
			if err := p.checkResetPaths(ctx, git); err != nil {
				return err
			}
		}
		if p.mode == "keep" || p.mode == "mixed" {
			for _, change := range status.changes {
				if change.staged() && change.unstaged() && (!p.discardIndex || !slices.Contains(p.indexOnly, change.path)) {
					return errors.New(uiText("暂存版本与工作区不同，请重新核对暂存内容。"))
				}
			}
		}
		if p.action == gitUndoLocal {
			refs, err := runGitCommand(ctx, git, p.root, "for-each-ref", "--contains="+p.head, "--format=%(refname)", "refs/remotes")
			if err != nil || strings.TrimSpace(refs) != "" {
				return changed
			}
		}
		if p.action == gitResetTo && p.name != "" {
			if _, err := runGitCommand(ctx, git, p.root, "branch", "--no-track", "--", p.name, p.head); err != nil {
				return fmt.Errorf(uiText("无法创建回退前的备份分支：%w"), err)
			}
		}
		args = []string{"reset", "--" + p.mode, p.revision, "--"}
	case gitFixup:
		published, err := runGitCommand(ctx, git, p.root, "for-each-ref", "--contains="+p.revision, "--format=%(refname)", "refs/remotes")
		if err != nil || strings.TrimSpace(published) != "" {
			return changed
		}
		for _, change := range status.changes {
			if change.unstaged() || change.status == "??" {
				return changed
			}
		}
		fixup := head
		if p.resumeFixup {
			if len(status.changes) != 0 {
				return errors.New(uiText("请先处理本地变更，继续追加无需重新暂存。"))
			}
		} else {
			if err := checkGitCheckoutPaths(ctx, git, p.root, p.added); err != nil {
				return err
			}
			location, err := readGitCommitLocation(ctx, git, p.root)
			if err != nil {
				return err
			}
			location.staged = true
			location.reviewed, location.branch = &p.index, &p.branch
			if p.revision != head {
				location.fixup = p.revision
			}
			if _, err = commitSelectedGitFiles(ctx, git, location, "", nil, p.revision == head); err != nil || p.revision == head {
				return err
			}
			fixup, err = gitBranchCommit(ctx, git, p.root, "HEAD")
			if err != nil {
				return err
			}
		}
		var todo strings.Builder
		fmt.Fprintf(&todo, "pick %s\nfixup %s\n", p.revision, fixup)
		for _, id := range p.replay {
			fmt.Fprintf(&todo, "pick %s\n", id)
		}
		err = runGitRebaseTodo(ctx, git, p.root, p.parent, todo.String())
		if err != nil {
			return &gitFixupPaused{commit: fixup, cause: err}
		}
		return nil
	case gitShelfFile:
		return restoreGitShelfFile(ctx, git, p.root, p.revision, p.paths[0])
	case gitReverseFile:
		patch, err := runGitCommand(ctx, git, p.root, "diff", "--binary", "--no-ext-diff", "--no-textconv", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/", p.parent, p.revision, "--", p.paths[0])
		if err != nil {
			return err
		}
		_, err = runGitCommandInput(ctx, git, p.root, patch, 4<<20, "apply", "--reverse", "--whitespace=nowarn", "-")
		return err
	case gitRestoreMany:
		args = append([]string{"restore", "--worktree", "--"}, p.paths...)
	case gitIgnorePath:
		file := filepath.Join(p.root, ".gitignore")
		if info, err := os.Lstat(file); err == nil && !info.Mode().IsRegular() {
			return os.ErrInvalid
		}
		data, err := os.ReadFile(file)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		pattern := "/" + strings.NewReplacer("\\", "\\\\", "*", "\\*", "?", "\\?", "[", "\\[", "]", "\\]", " ", "\\ ").Replace(filepath.ToSlash(p.paths[0]))
		if slices.Contains(strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n"), pattern) {
			return nil
		}
		if len(data) > 0 && data[len(data)-1] != '\n' {
			data = append(data, '\n')
		}
		return writeFile(file, append(data, pattern+"\n"...))
	case gitFromStash:
		if len(status.changes) != 0 || p.name == "" || strings.HasPrefix(p.name, "-") {
			return changed
		}
		stash, err := p.checkStashBranch(ctx, git)
		if err != nil {
			return err
		}
		if _, err := runGitCommand(ctx, git, p.root, "switch", "--no-overwrite-ignore", "-c", p.name, stash.base); err != nil {
			return err
		}
		// A post-checkout hook can create local files or change the index.
		// Check the worktree that stash apply will actually write.
		checkedOut, err := readGitStatus(ctx, git, p.root)
		head, headErr := gitBranchCommit(ctx, git, p.root, "HEAD")
		if err != nil || headErr != nil || head != stash.base || checkedOut.branch != p.name ||
			checkedOut.operation != "" || len(checkedOut.changes) != 0 {
			return errors.New(uiText("切换后工作区或分支已变化，已停止应用。原贮藏仍保留。"))
		}
		if err := checkGitCheckoutPaths(ctx, git, p.root, stash.paths); err != nil {
			return fmt.Errorf(uiText("已创建分支 %s，原贮藏仍保留。\n%w"), p.name, err)
		}
		return stash.restore(ctx, git, p.root, p.revision, p.name)
	case gitTrackRemote, gitChoosePull, gitDeleteRemoteBranch:
		mapping := p.mappings[p.choice]
		remote, target := mapping.remote, mapping.branch()
		rules, err := readGitFetchRules(ctx, git, p.root)
		if err != nil || target == "" || rules.upstream("refs/remotes/"+p.choice) != mapping || !slices.Contains(p.choices, p.choice) {
			return changed
		}
		if p.sources[remote].key == "" || status.sources[remote].key != p.sources[remote].key {
			return errors.New(uiText("远程获取地址已变化，请刷新后重新确认拉取来源。"))
		}
		if p.action == gitTrackRemote {
			args = []string{"branch", "--set-upstream-to=refs/remotes/" + p.choice, "--", p.branch}
			break
		}
		if p.action == gitChoosePull {
			return pullGitBranch(ctx, git, p.root, p.branch, p.head, mapping, p.mode, p.update)
		}
		if fetched, err := gitBranchCommit(ctx, git, p.root, mapping.local); err != nil || fetched != p.ref {
			return changed
		}
		endpoints, err := gitPushEndpoints(ctx, git, p.root, remote)
		if err != nil || len(endpoints) != 1 || endpoints[0] != p.endpoint || target != p.target || remote != p.remote || p.ref == "" || gitBranchProtected(p.protected, target) {
			return changed
		}
		ref := "refs/heads/" + target
		args = []string{"push", "--no-follow-tags", "--recurse-submodules=no", "--force-with-lease=" + ref + ":" + p.ref, "--", remote, ":" + ref}
	case gitWorktrees:
		if slices.Index(p.choices, p.choice) <= 0 || editorPathsEqual(p.choice, p.root) {
			return os.ErrInvalid
		}
		ignored, err := runGitCommand(ctx, git, p.choice, "ls-files", "--others", "--ignored", "--exclude-standard", "--directory", "-z")
		if err != nil {
			return err
		}
		if ignored != "" {
			return errors.New(uiText("工作树中有被忽略的文件，请先备份并移走"))
		}
		args = []string{"worktree", "remove", "--", p.choice}
	case gitSubmodules:
		modules, err := runGitCommand(ctx, git, p.root, "submodule", "status", "--recursive")
		if err != nil || modules != p.detail {
			return changed
		}
		args = []string{"submodule", "update", "--init", "--recursive", "--checkout"}
	default:
		return os.ErrInvalid
	}
	_, err = runGitCommandEnvironment(ctx, git, p.root, "", 4<<20, []string{"GIT_EDITOR=true"}, args...)
	if err == nil && p.action == gitResetTo && p.mode == "hard" {
		actual, checkErr := gitBranchCommit(ctx, git, p.root, "HEAD")
		if checkErr != nil || actual != p.revision {
			return errors.New(uiText("重置已执行，无法确认目标提交，请检查提交记录。"))
		}
		changes, checkErr := runGitCommand(ctx, git, p.root, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--untracked-files=all")
		if checkErr != nil || changes != "" {
			return errors.New(uiText("分支已重置，工作区未能确认干净，请检查本地变更。"))
		}
	}
	return err
}

func (m *editorApp) runGitRepoPlan(d *gitRepoDialog) {
	git := &m.tools.git
	p := d.plan
	if git.request != nil || !git.canChangeRepository() {
		return
	}
	p.name = strings.TrimSpace(d.name.Text())
	if p.action == gitResetTo && d.backup {
		p.name = "editorx-backup-" + p.head[:min(8, len(p.head))] + "-" + time.Now().Format("20060102-150405.000000000")
	}
	p.protected = m.gitActivity.preferences.Protected
	var openFiles []string
	hashes := make(map[string][32]byte)
	for _, tab := range m.tabs {
		if tab.doc.path == "" {
			continue
		}
		if p.action == gitWorktrees && gitPathWithin(p.choice, tab.doc.path) {
			d.problem = uiText("请先关闭目标工作树中的文件")
			return
		}
		if !gitPathWithin(p.root, tab.doc.path) {
			continue
		}
		if !m.watchFiles && (p.mode == "hard" || p.mode == "keep" || p.action == gitFixup) && aiTextTab(tab) {
			openFiles = append(openFiles, tab.doc.path)
			hashes[tab.doc.path] = tab.doc.diskHash
		}
		if tab.modified() || tab.hasResultDraft() || tab.savingText != nil || tab.source.text != nil && tab.source.text.CompositionActive() {
			if p.action != gitTrackRemote && p.action != gitDeleteRemoteBranch && p.action != gitWorktrees {
				d.problem = uiText("请先保存或关闭有未保存修改的标签：") + tab.title()
				return
			}
		}
	}
	if !editorPathsEqual(git.snapshot.root, p.root) {
		m.setGitDirectory(p.root)
	}
	m.gitActivity.action = nil
	git.fileHashes = hashes
	git.requestAction = p.action
	git.request = ui.NewEffect[gitResult, int](func(ctx context.Context) (gitResult, error) {
		ctx = m.gitCommandContext(ctx)
		ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		result := gitResult{action: p.action, status: gitStatus{root: p.root}}
		exe, err := exec.LookPath(toolName("git.exe"))
		var update gitPullResult
		if err == nil {
			p.update = &update
			err = p.execute(ctx, exe)
			p.update = nil
		}
		if err != nil {
			result.fail = err.Error()
			var collision *gitLocalPathConflict
			if p.action == gitChoosePull && errors.As(err, &collision) {
				result.pullBlocked, result.localCollision, result.pullPlan = collision.paths, true, &p
			}
		} else if p.action == gitChoosePull {
			result.report = gitUpdateReport(ctx, exe, p.root, p.head, "HEAD", update)
		}
		if p.action == gitResetTo && p.name != "" {
			backup, err := gitBranchCommit(ctx, exe, p.root, "refs/heads/"+p.name)
			if err == nil && backup == p.head {
				result.note = uiText("回退前的提交已保存在本地分支") + " · " + p.name
				result.backupRef = "refs/heads/" + p.name
			}
		}
		if current, err := readGitStatus(ctx, exe, p.root); err == nil {
			result.status = current
			result.statusValid = true
		}
		// If rebase has started Git owns recovery. Before it starts, retry
		// only the confirmed sequence, with the existing fixup as the pinned tip.
		var paused *gitFixupPaused
		if errors.As(err, &paused) && result.statusValid && result.status.operation == "" && !result.status.hasConflicts() {
			p.head, p.resumeFixup = paused.commit, true
			p.pausedReason = paused.cause.Error()
			p.index, p.added, p.resetProblem = [32]byte{}, nil, ""
			p.detail = fmt.Sprintf(uiText("追加提交 %s 已保存。处理阻塞项后可继续，无需重新暂存。\n目标 %s · 重放 %d 条后续提交"), p.head[:8], p.revision[:8], len(p.replay))
			result.fixup = &p
		}
		switched := p.action == gitFromStash && result.statusValid && result.status.branch != p.branch
		if len(openFiles) > 0 && (result.fail == "" || result.status.operation != "" || switched) {
			result.readGitOpenFiles(p.root, openFiles)
		}
		return result, nil
	})
}

func (m *editorApp) gitRepoActionView(c ui.C) {
	d := m.gitActivity.action
	if d == nil {
		return
	}
	p := &d.plan
	if d.read != nil {
		ui.Effect(c.Part("prepare"), d.read, 0)
		if plan, err, ok := d.read.Take(); ok {
			d.read = nil
			if err != nil {
				d.problem = err.Error()
			} else {
				d.plan = plan
			}
		}
	}
	action := uiText(string(p.action))
	if p.resumeFixup {
		action = uiText("继续追加")
	}
	if p.action == gitWorktrees {
		action = uiText("移除工作树")
	}
	dangerous := p.action == gitWorktrees || p.action == gitResetTo || p.action == gitRestoreMany || p.action == gitDeleteRemoteBranch || p.action == gitFixup || p.action == gitSubmodules
	closeDialog := func() { m.gitActivity.action = nil }
	spec := ui.ModalSpec{Width: min(660, c.Bounds().Width-24)}
	if d.preview != nil {
		spec.Width, spec.Height = min(1100, c.Bounds().Width-24), min(740, c.Bounds().Height-24)
		action = uiText("回退文件差异")
	}
	if ui.ModalWith(c, &d.open, action, spec, func() {
		if preview := d.preview; preview != nil {
			m.updateGitReview(c.Part("reset-effects"), preview, m.invalidator.Invalidate)
			m.gitReviewBody(c.Part("reset-difference"), preview, false)
			return
		}
		ui.Text(c, m.gitRepositoryLabel(p.root)+" · "+p.branch).Bold().FillWidth().Ellipsis()
		if d.read != nil {
			ui.Text(c, uiText("正在读取 Git…")).Muted()
			return
		}
		if d.problem != "" {
			ui.Wrap(c, d.problem).Color(m.theme.Danger).FillWidth()
			return
		}
		if p.revision != "" && p.action != gitChoosePull && p.action != gitTrackRemote && p.action != gitFixup && p.action != gitResetTo {
			ui.Text(c, p.revision).Muted().FillWidth().Ellipsis()
		}
		if len(p.choices) > 0 && p.action != gitDeleteRemoteBranch {
			if ui.Select(c.Part("choice"), &p.choice, p.choices, func(s string) string { return s }).Label(uiText("操作目标")).FillWidth().Changed() {
				d.confirmed = false
			}
		}
		if p.action == gitWorktrees && ui.Button(c.Part("open-tree"), uiText("打开工作树")).Ghost().Clicked() {
			c.After(func() { closeDialog(); m.chooseProjectWindow(p.choice) })
		}
		if p.action == gitFromStash {
			ui.TextField(c.Part("branch"), &d.name, uiText("分支名称"), uiText("输入分支名称")).FillWidth()
		}
		if p.action == gitResetTo || p.action == gitUndoLocal {
			for _, commit := range []struct{ label, summary string }{
				{"当前提交", p.resetCurrent}, {"目标提交", p.resetTarget},
			} {
				label := uiText(commit.label) + " · " + commit.summary
				ui.Text(c.Key(commit.label), label).FillWidth().Bold().Ellipsis().
					Hit(ui.ID(c.Key(commit.label+"-tooltip")), label).Tooltip(label)
			}
		}
		if p.action == gitResetTo {
			if ui.Select(c.Part("mode"), &p.mode, []string{"soft", "mixed", "keep", "hard"}, func(value string) string {
				switch value {
				case "soft":
					return uiText("Soft · 保留暂存和工作区")
				case "mixed":
					return uiText("Mixed · 保留工作区，更新暂存区")
				case "keep":
					return uiText("Keep · 保留无冲突的工作区修改，重置暂存区")
				}
				return uiText("Hard · 重置干净工作区和暂存区")
			}).Label(uiText("重置方式")).FillWidth().Changed() {
				d.confirmed, p.discardIndex = false, false
			}
			staged, worktree := "保留当前暂存内容", "保留文件内容"
			switch p.mode {
			case "mixed":
				staged = "重置为目标提交"
			case "keep":
				staged, worktree = "重置为目标提交", "更新无冲突文件，保留可兼容的本地修改"
			case "hard":
				staged, worktree = "重置为目标提交", "要求干净工作区，文件恢复到目标提交"
			}
			for _, impact := range []struct{ label, text string }{
				{"分支", "移动到目标提交"}, {"暂存区", staged}, {"工作区", worktree},
			} {
				ui.Wrap(c.Key(impact.label), uiText(impact.label)+" · "+uiText(impact.text)).FillWidth().FontSize(12)
			}
			ui.Checkbox(c.Part("backup"), &d.backup, uiText("创建本地备份分支，保留回退前的提交"))
		}
		if (p.mode == "hard" || p.mode == "keep" || p.action == gitFixup) && p.resetProblem != "" {
			ui.Scroll(c.Part("blocked-paths")).FillWidth().MaxHeight(68).Scrollbars().Children(func() {
				ui.Wrap(c, p.resetProblem).FillWidth().Color(m.theme.Danger)
			})
		}
		if p.mode == "hard" && len(p.hardBlocked) > 0 {
			ui.Row(c.Part("dirty")).FillWidth().Items(ui.Center).Gap(8).Children(func() {
				ui.Text(c, fmt.Sprintf(uiText("请先处理 %d 个本地变更"), len(p.hardBlocked))).Grow(1).Color(m.theme.Danger)
				if ui.Button(c.Part("stash"), uiText("贮藏变更…")).Outline().Clicked() {
					c.After(func() {
						closeDialog()
						m.setGitDirectory(p.root)
						m.tools.git.stashPage, m.tools.git.stashConfirm = "stash", true
						m.startGit(gitRefresh, "", nil)
					})
				}
			})
			ui.Scroll(c.Part("dirty-list")).FillWidth().MaxHeight(75).Scrollbars().Children(func() {
				ui.Wrap(c, strings.Join(p.hardBlocked[:min(100, len(p.hardBlocked))], "\n")).FillWidth()
			})
		}
		if p.resumeFixup {
			ui.Row(c.Part("retry-status")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, uiText("上次中断原因")).Muted().Grow(1)
				if ui.Button(c.Part("recheck"), uiText("重新检查")).Height(26).Outline().Clicked() {
					plan := *p
					d.confirmed = false
					d.read = ui.NewEffect[gitRepoPlan, int](func(ctx context.Context) (gitRepoPlan, error) {
						ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
						defer cancel()
						plan.resetProblem = ""
						if err := plan.checkFixupResume(ctx); err != nil {
							plan.resetProblem = err.Error()
						} else {
							plan.pausedReason = ""
						}
						return plan, nil
					})
				}
			})
			if p.pausedReason == "" {
				ui.Text(c, uiText("检查通过，可以继续追加。")).Color(m.theme.Success)
			} else if p.resetProblem == "" {
				ui.Scroll(c.Part("last-error")).FillWidth().MaxHeight(68).Scrollbars().Children(func() {
					ui.Wrap(c, p.pausedReason).FillWidth()
				})
			}
		}
		if p.action == gitFixup && len(p.replayTitles) > 0 {
			if ui.Button(c.Part("replay"), fmt.Sprintf(uiText("后续提交 · %d"), len(p.replayTitles))).Ghost().Clicked() {
				d.expandReplay = !d.expandReplay
			}
		}
		if p.action == gitChoosePull || p.action == gitTrackRemote {
			mapping := p.mappings[p.choice]
			ui.Wrap(c, uiText("远程分支")+" · "+mapping.remote+" / "+mapping.ref).FillWidth()
			ui.Wrap(c, uiText("获取地址")+" · "+p.sources[mapping.remote].label).Muted().FillWidth()
		}
		if p.action == gitChoosePull {
			ui.Select(c.Part("method"), &p.mode, []string{"default", "merge", "rebase", "ff-only"}, gitPullMethodLabel).FillWidth()
		}
		if p.action == gitHosting {
			m.gitHostingActions(c.Part("hosting"), d)
		}
		if p.detail != "" || len(p.paths) > 0 {
			detail := p.detail
			if p.action == gitResetTo {
				detail = p.resetSummary
			}
			if d.expandReplay {
				detail = strings.Join(p.replayTitles, "\n") + "\n\n" + detail
			}
			if (p.mode == "mixed" || p.mode == "keep") && len(p.staged) != 0 {
				detail = uiText("将重置暂存区") + "\n" + strings.Join(p.staged, "\n") + "\n\n" + detail
				if len(p.indexOnly) != 0 {
					detail = uiText("暂存版本与正文不同") + "\n" + strings.Join(p.indexOnly, "\n") + "\n\n" + detail
				}
			}
			if p.action == gitResetTo && p.resetFileCount > len(p.resetFiles) &&
				ui.Button(c.Part("all-reset-files"), uiText("查看全部文件差异")).Outline().Height(26).Clicked() {
				c.After(func() { d.previewReset(gitChange{}) })
			}
			ui.Scroll(c.Part("details").Key(p.mode)).FillWidth().MaxHeight(165).Scrollbars().Children(func() {
				ui.Wrap(c, strings.TrimSpace(detail+"\n"+strings.Join(p.paths, "\n"))).FillWidth()
				if p.action == gitResetTo {
					for _, change := range p.resetFiles {
						label := gitChangeLabel(change) + " · " + change.path
						row := c.Key(change.path)
						ui.Row(row).FillWidth().Items(ui.Center).Gap(6).Children(func() {
							ui.Text(row, label).Grow(1).MinWidth(0).Ellipsis().
								Hit(ui.ID(row.Part("reset-file-path")), label).Tooltip(change.path)
							if ui.Button(row.Part("reset-file-diff"), uiText("查看差异")).Icon(historyCompareIcon).Ghost().Height(26).Clicked() {
								row.After(func() { d.previewReset(change) })
							}
						})
					}
				}
			})
		}
		if (p.mode == "keep" || p.mode == "mixed") && len(p.indexOnly) != 0 {
			ui.Checkbox(c.Part("discard-index"), &p.discardIndex, uiText("确认放弃与工作区不同的暂存版本"))
		}
		if dangerous && !(p.mode == "hard" && len(p.hardBlocked) > 0) {
			ui.Checkbox(c.Part("agree"), &d.confirmed, uiText("已核对目标和影响范围"))
		}
	}, func() {
		if d.preview != nil {
			if ui.Button(c.Part("back-to-reset"), uiText("返回回退确认")).Outline().Clicked() {
				c.After(func() { d.preview = nil })
			}
			return
		}
		if p.resumeFixup && ui.Button(c.Part("view-fixup"), uiText("查看追加提交")).Outline().Clicked() {
			c.After(func() {
				closeDialog()
				m.openGitReport(gitOperationNotice{root: p.root, report: &gitSyncReport{kind: gitNoticeCommit, head: p.head, revision: p.head, branch: p.branch, commits: 1}})
			})
		}
		if ui.Button(c.Part("cancel"), uiText("关闭")).Ghost().Clicked() {
			c.After(closeDialog)
		}
		if p.action == gitHosting {
			return
		}
		ready := d.read == nil && d.problem == "" && (!dangerous || d.confirmed) && (p.action != gitFromStash || strings.TrimSpace(d.name.Text()) != "")
		if p.mode == "hard" && len(p.hardBlocked) > 0 {
			ready = false
		}
		if (p.mode == "hard" || p.mode == "keep" || p.action == gitFixup) && p.resetProblem != "" {
			ready = false
		}
		if (p.mode == "keep" || p.mode == "mixed") && len(p.indexOnly) != 0 && !p.discardIndex {
			ready = false
		}
		if p.action == gitWorktrees && (slices.Index(p.choices, p.choice) <= 0 || editorPathsEqual(p.choice, p.root)) {
			ready = false
		}
		runLabel := action
		if p.action == gitResetTo && p.mode != "" {
			mode := map[string]string{"soft": "Soft", "mixed": "Mixed", "keep": "Keep", "hard": "Hard"}[p.mode]
			runLabel = fmt.Sprintf(uiText("执行 %s 回退"), mode)
		}
		button := ui.Button(c.Part("run"), runLabel).Disabled(!ready)
		if dangerous {
			button.Destructive()
		}
		if button.Clicked() {
			c.After(func() { m.runGitRepoPlan(d) })
		}
	}) {
		closeDialog()
	}
}

func (p gitRepoPlan) checkFixupResume(ctx context.Context) error {
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return err
	}
	status, err := readGitStatus(ctx, git, p.root)
	if err != nil {
		return err
	}
	head, err := gitBranchCommit(ctx, git, p.root, "HEAD")
	if err != nil || head != p.head || status.branch != p.branch || status.operation != "" || status.hasConflicts() {
		return errors.New(uiText("分支或变更状态已变化，请刷新后重新审阅。"))
	}
	if len(status.changes) != 0 {
		return errors.New(uiText("请先处理本地变更，继续追加无需重新暂存。"))
	}
	published, err := runGitCommand(ctx, git, p.root, "for-each-ref", "--contains="+p.revision, "--format=%(refname)", "refs/remotes")
	if err != nil || strings.TrimSpace(published) != "" {
		return errors.New(uiText("选中的范围包含已获取的远端分支上的提交"))
	}
	paths, err := gitReplayPaths(ctx, git, p.root, p.parent, head)
	if err != nil {
		return err
	}
	return checkGitCheckoutPaths(ctx, git, p.root, paths)
}

func (m *editorApp) gitHostingActions(c ui.C, d *gitRepoDialog) {
	p := &d.plan
	address := p.addresses[p.choice]
	web := gitWebLink(address, "repo", "", "")
	if strings.HasPrefix(web, "https://github.com/") || strings.HasPrefix(web, "https://cnb.cool/") {
		if ui.Button(c.Part("reviews"), uiText("审阅合并请求")).Clicked() {
			c.After(func() { m.openGitHosting(address, nil) })
		}
	}
	for _, option := range []struct {
		label, kind string
		copy        bool
	}{{"打开远端仓库", "repo", false}, {"复制提交链接", "commit", true}, {"复制文件链接", "file", true}, {"创建或查看合并请求", "request", false}} {
		if ui.Button(c.Key(option.kind), uiText(option.label)).Outline().Disabled(option.kind == "file" && len(p.paths) == 0).Clicked() {
			c.After(func() {
				address := p.addresses[p.choice]
				var err error
				ref := p.head
				if p.revision != "" {
					ref = p.revision
				}
				if option.kind == "request" {
					ref = p.branch
				}
				file := ""
				if len(p.paths) > 0 {
					file = p.paths[0]
				}
				link := gitWebLink(strings.TrimSpace(address), option.kind, ref, file)
				if link == "" {
					d.problem = uiText("暂不支持此远程仓库的网页链接")
					return
				}
				if option.copy {
					err = app.SetClipboardText(link)
				} else {
					err = app.OpenURL(link)
				}
				if err != nil {
					d.problem = err.Error()
					return
				}
				m.gitActivity.action = nil
			})
		}
	}
}
