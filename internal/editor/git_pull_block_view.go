package editor

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type gitPullBlockDialog struct {
	source                    gitFetchSource
	open, rebase              bool
	branch, upstream, details string
	paths                     []string
	list                      ui.ListState
	collision                 bool
	root                      string
	backups                   map[string]string
	retry                     gitAction
	plan                      *gitRepoPlan
}

func newGitPullBlock(result gitResult, details string) gitPullBlockDialog {
	status := result.status
	d := gitPullBlockDialog{open: true, paths: result.pullBlocked, branch: status.branch,
		upstream: status.tracking, source: status.trackingSource(), details: details,
		root: status.root, collision: result.localCollision, plan: result.pullPlan,
		rebase: result.action == gitPullRebase || result.action == gitPullRebaseWithStash}
	d.retry = result.action
	if d.retry == gitUpdateBranch || d.retry == gitSwitchUpdate {
		d.retry = gitPull
	}
	return d
}

// Only move a single regular file after an explicit folder choice. A unique
// directory prevents replacing a previous backup or a file with the same name.
func moveGitLocalBackup(root, path, folder string) (string, error) {
	if !filepath.IsLocal(path) || !filepath.IsAbs(folder) {
		return "", os.ErrInvalid
	}
	physical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	dir, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return "", err
	}
	if gitPathWithin(physical, dir) || !strings.EqualFold(filepath.VolumeName(physical), filepath.VolumeName(dir)) {
		return "", errors.New(uiText("请选择同一磁盘上、仓库以外的备份目录。"))
	}
	file := filepath.Join(physical, path)
	parent, err := filepath.EvalSymlinks(filepath.Dir(file))
	if err != nil || !editorPathsEqual(parent, filepath.Dir(file)) {
		return "", os.ErrInvalid
	}
	info, err := os.Lstat(file)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New(uiText("请打开目录，手动备份并移走该文件或目录。"))
	}
	// The folder picker can stay open while the file is added to the index.
	// Without exclude rules --others includes ignored files as well.
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	untracked, err := runGitCommand(ctx, git, physical, "ls-files", "--others", "-z", "--", filepath.ToSlash(path))
	if err != nil {
		return "", err
	}
	actual, ok := strings.CutSuffix(untracked, "\x00")
	if !ok || !editorPathsEqual(filepath.Join(physical, actual), file) {
		return "", errors.New(uiText("文件状态已变化，请重新检查。"))
	}
	backup, err := os.MkdirTemp(dir, "EditorX-backup-")
	if err != nil {
		return "", err
	}
	if err := os.Rename(file, filepath.Join(backup, filepath.Base(file))); err != nil {
		_ = os.Remove(backup)
		return "", err
	}
	return backup, nil
}

func (m *editorApp) gitPullBlockDialog(c ui.C) {
	git := &m.tools.git
	dialog := &git.pullBlock
	if !dialog.open {
		return
	}
	busy := git.request != nil
	reviewBusy := git.review != nil && (!git.review.inline || git.review.apply != nil)
	action := gitPullWithStash
	description := uiText("拉取会覆盖以下本地文件。你可以查看差异，或先贮藏工作区改动后重新拉取。")
	if dialog.rebase {
		action = gitPullRebaseWithStash
		description = uiText("本地改动阻止了变基。可以查看差异，或贮藏后重试同一种拉取方式。")
	}
	retryLabel := uiText(string(action))
	if dialog.collision {
		action = dialog.retry
		retryLabel = uiText("重新检查并更新")
		if dialog.plan != nil {
			retryLabel = uiText("重新审阅拉取")
		}
		description = uiText("更新会覆盖以下本地路径。普通贮藏不包含忽略文件，请先备份并移走冲突项。")
	}
	postpone := func() {
		dialog.open = false
		// Keep the recovery shortcut available after dismissal, using the
		// existing operation record instead of adding a second failure.
		for i := len(m.gitOperations.items) - 1; i >= 0; i-- {
			notice := &m.gitOperations.items[i]
			if notice.next == gitNoticePullBlock && editorPathsEqual(notice.root, dialog.root) {
				m.gitToasts.Close(notice.toast)
				notice.toast = m.gitToasts.ShowAction(notice.title, notice.problem, ui.ToastError, notice.next.label())
				return
			}
		}
	}
	if ui.ModalWith(c, &dialog.open, uiText("本地改动阻止了拉取"), ui.ModalSpec{Width: 650, Description: description, NoClose: busy}, func() {
		ui.Text(c, m.gitRepositoryLabel(git.snapshot.root)).FillWidth().Bold().Ellipsis()
		paths := dialog.paths
		if len(paths) == 0 {
			ui.Wrap(c, dialog.details).FillWidth().MaxHeight(100).Clip().Color(m.theme.Danger)
		} else {
			ui.List(c.Part("paths"), &dialog.list, len(paths), func(row ui.ListRow) {
				path := paths[row.Index]
				row.Element.Height(34).Children(func() {
					ui.Row(row.C).FillWidth().Items(ui.Center).Gap(6).Children(func() {
						ui.Text(row.C.Part("path"), path).Grow(1).MinWidth(0).Ellipsis().
							Hit(ui.ID(row.C.Part("path-hit")), path).Tooltip(path)
						if dialog.collision {
							file := filepath.Join(dialog.root, path)
							if backup := dialog.backups[path]; backup != "" {
								ui.Text(row.C.Part("done"), uiText("已移至备份目录")).Color(m.theme.Success)
								if ui.Button(row.C.Part("show-backup"), uiText("打开目录")).Ghost().Height(28).Tooltip(backup).Clicked() {
									c.After(func() { m.openExplorerFolder(backup) })
								}
								return
							}
							if ui.Button(row.C.Part("folder"), uiText("打开目录")).Ghost().Height(28).Clicked() {
								c.After(func() { m.openExplorerFolder(filepath.Dir(file)) })
							}
							if ui.Button(row.C.Part("backup"), uiText("移至备份目录…")).Outline().Height(28).Disabled(busy || !editorPathsEqual(git.snapshot.root, dialog.root)).Clicked() {
								c.After(func() {
									if m.tabAtPath(file) != nil {
										m.fail(errors.New(uiText("请先关闭要移走的文件。")))
										return
									}
									folder, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: uiText("移至备份目录…") + " " + filepath.Base(file)})
									if errors.Is(err, app.ErrCanceled) {
										return
									}
									if err != nil {
										m.fail(err)
										return
									}
									backup, err := moveGitLocalBackup(dialog.root, path, folder)
									if err != nil {
										m.fail(err)
										return
									}
									if dialog.backups == nil {
										dialog.backups = make(map[string]string)
									}
									dialog.backups[path] = backup
								})
							}
							return
						}
						index := slices.IndexFunc(git.snapshot.changes, func(change gitChange) bool { return change.path == path })
						if ui.Button(row.C.Part("diff"), uiText("查看改动")+" · "+path).Ghost().Height(28).FontSize(12).
							Disabled(index < 0 || busy).Clicked() {
							change := git.snapshot.changes[index]
							c.After(func() { m.openGitWorkingReview(change) })
						}
					})
				})
			}).FillWidth().Height(float32(min(5, len(paths)) * 34)).Scrollbars().Label(uiText("受影响文件"))
		}
		hint := "会贮藏已保存的改动和未跟踪文件。合并结束后尝试恢复，备份留在 Git 贮藏中。"
		if dialog.rebase {
			hint = "变基结束后尝试恢复本地改动，备份留在 Git 贮藏中。"
		}
		if dialog.collision {
			hint = "请选择同一磁盘上、仓库以外的备份目录。"
		}
		ui.Wrap(c, uiText(hint)).FillWidth().Muted().FontSize(12)
		if !dialog.collision && git.requestAction == action && git.issue != "" {
			ui.Wrap(c, git.issue).FillWidth().MaxHeight(64).Clip().Color(m.theme.Danger)
		}
	}, func() {
		if ui.Button(c.Part("later"), uiText("稍后处理")).Ghost().Disabled(busy).Clicked() {
			c.After(postpone)
		}
		if ui.Button(c.Part("retry"), retryLabel).Disabled(busy || reviewBusy || !editorPathsEqual(git.snapshot.root, dialog.root) || git.snapshot.branch != dialog.branch || git.snapshot.tracking != dialog.upstream).Clicked() {
			c.After(func() {
				if dialog.plan != nil {
					dialog.open = false
					m.gitActivity.action = &gitRepoDialog{open: true, plan: *dialog.plan}
					return
				}
				m.startGit(action, gitPullSelection(dialog.branch, dialog.upstream, dialog.source), nil)
				if git.request != nil {
					m.closeGitInlineDiff()
					dialog.open = false
				}
			})
		}
	}) {
		c.After(postpone)
	}
}
