package editor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type gitStashReviewFile struct {
	change           gitChange
	revision, parent string
	untracked        bool
}

type gitStashReview struct {
	ref, oid, message string
	files             []gitStashReviewFile
	selected          int
	loaded            bool
	read              *ui.EffectState[[]gitStashReviewFile, int]
}

type gitStashBranch struct {
	base, index, untracked string
	paths                  []string
}

func (p gitRepoPlan) checkStashBranch(ctx context.Context, git string) (gitStashBranch, error) {
	var stash gitStashBranch
	output, err := runGitCommand(ctx, git, p.root, "rev-list", "--parents", "-n", "1", p.revision, "--")
	if err != nil {
		return stash, err
	}
	parents := strings.Fields(output)
	if len(parents) < 3 || len(parents) > 4 || parents[0] != p.revision {
		return stash, errors.New(uiText("无法读取贮藏的基线和暂存版本"))
	}
	stash.base, stash.index = parents[1], parents[2]
	if err := checkGitIntegration(ctx, git, p.root, p.head, stash.base, false); err != nil {
		return stash, err
	}
	for _, revision := range []string{p.revision, stash.index} {
		if err := checkGitTargetNames(ctx, git, p.root, revision); err != nil {
			return stash, err
		}
		names, err := runGitCommandInput(ctx, git, p.root, "", 32<<20, "diff", "--no-renames", "--name-only", "-z", stash.base, revision, "--")
		if err != nil {
			return stash, err
		}
		stash.paths = append(stash.paths, strings.FieldsFunc(names, func(r rune) bool { return r == 0 })...)
	}
	if len(parents) == 4 {
		stash.untracked = parents[3]
		if err := checkGitTargetNames(ctx, git, p.root, stash.untracked); err != nil {
			return stash, err
		}
		names, err := runGitCommandInput(ctx, git, p.root, "", 32<<20, "ls-tree", "-r", "--name-only", "-z", stash.untracked)
		if err != nil {
			return stash, err
		}
		stash.paths = append(stash.paths, strings.FieldsFunc(names, func(r rune) bool { return r == 0 })...)
	}
	return stash, checkGitCheckoutPaths(ctx, git, p.root, stash.paths)
}

func (stash gitStashBranch) restore(ctx context.Context, git, root, revision, branch string) error {
	location, err := readGitCommitLocation(ctx, git, root)
	if err != nil {
		return err
	}
	index := location.index
	lockPath := index + ".lock"
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf(uiText("无法锁定 Git 暂存区：%w"), err)
	}
	owned := true
	defer func() {
		_ = lock.Close()
		if owned {
			_ = os.Remove(lockPath)
		}
	}()
	dir, err := os.MkdirTemp(filepath.Dir(index), "editorx-stash-branch-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	original, err := os.Open(index)
	if err != nil {
		return err
	}
	defer original.Close()
	workIndex := filepath.Join(dir, "work-index")
	work, err := os.Create(workIndex)
	if err != nil {
		return err
	}
	_, err = io.Copy(io.MultiWriter(lock, work), original)
	if err := errors.Join(err, original.Close(), lock.Close(), work.Close()); err != nil {
		return err
	}
	head, err := gitBranchCommit(ctx, git, root, "HEAD")
	name, branchErr := runGitCommand(ctx, git, root, "branch", "--show-current")
	_, indexErr := runGitCommand(ctx, git, root, "diff", "--cached", "--quiet", "--")
	if err != nil || branchErr != nil || head != stash.base || strings.TrimSpace(name) != branch || indexErr != nil {
		return errors.New(uiText("分支或暂存区已变化，原贮藏仍保留。"))
	}
	admin, err := runGitCommand(ctx, git, root, "rev-parse", "--path-format=absolute", "--absolute-git-dir", "--git-common-dir")
	if err != nil {
		return err
	}
	gitDir, commonDir, ok := strings.Cut(strings.TrimSpace(admin), "\n")
	if !ok || !filepath.IsAbs(strings.TrimSpace(gitDir)) || !filepath.IsAbs(strings.TrimSpace(commonDir)) {
		return errors.New(uiText("无法读取 Git 工作树位置"))
	}
	privateGit := filepath.Join(dir, "checkout")
	if err := os.Mkdir(privateGit, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(privateGit, "HEAD"), []byte(stash.base+"\n"), 0600); err != nil {
		return err
	}
	worktreeConfig, err := os.ReadFile(filepath.Join(strings.TrimSpace(gitDir), "config.worktree"))
	if err == nil {
		if err := os.WriteFile(filepath.Join(privateGit, "config.worktree"), worktreeConfig, 0600); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	stagedEnv := []string{"GIT_INDEX_FILE=" + lockPath}
	if _, err := runGitCommandEnvironment(ctx, git, root, "", 4<<20, stagedEnv, "read-tree", "--reset", stash.index); err != nil {
		return err
	}
	var untrackedEnv []string
	if stash.untracked != "" {
		untrackedEnv = []string{"GIT_INDEX_FILE=" + filepath.Join(dir, "untracked-index")}
		if _, err := runGitCommandEnvironment(ctx, git, root, "", 4<<20, untrackedEnv, "read-tree", "--no-sparse-checkout", stash.untracked); err != nil {
			return err
		}
	}
	// Use switch's overwrite protection against the live worktree. Its
	// detached HEAD and index are private, so it cannot move the new branch
	// nor run the project's post-checkout hook a second time.
	checkoutEnv := []string{"GIT_DIR=" + privateGit, "GIT_COMMON_DIR=" + strings.TrimSpace(commonDir),
		"GIT_WORK_TREE=" + root, "GIT_INDEX_FILE=" + workIndex}
	if _, err := runGitCommandEnvironment(ctx, git, root, "", 4<<20, checkoutEnv, "-c", "core.hooksPath="+privateGit,
		"switch", "--detach", "--no-overwrite-ignore", "--no-recurse-submodules", revision); err != nil {
		return fmt.Errorf(uiText("已停止恢复工作区，原贮藏仍保留。\n%w"), err)
	}
	if err := os.Rename(lockPath, index); err != nil {
		return fmt.Errorf(uiText("工作区已更新，但暂存区同步失败。原贮藏仍保留。\n%w"), err)
	}
	owned = false
	if stash.untracked != "" {
		if _, err := runGitCommandEnvironment(ctx, git, root, "", 4<<20, untrackedEnv, "checkout-index", "--all"); err != nil {
			return fmt.Errorf(uiText("部分未跟踪文件未能恢复，原贮藏仍保留。\n%w"), err)
		}
	}
	return nil
}

func readGitStashReview(ctx context.Context, root, ref, oid string) ([]gitStashReviewFile, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return nil, err
	}
	current, err := runGitCommand(ctx, git, root, "rev-parse", "--verify", "--end-of-options", ref)
	if err != nil || strings.TrimSpace(current) != oid {
		return nil, errors.New(uiText("贮藏列表已变更，请刷新后重试"))
	}
	record, err := readGitCommitFiles(ctx, root, oid)
	if err != nil {
		return nil, err
	}
	files := make([]gitStashReviewFile, 0, len(record.changes))
	for _, change := range record.changes {
		files = append(files, gitStashReviewFile{change: change, revision: oid, parent: record.parent})
	}
	output, err := runGitCommand(ctx, git, root, "rev-list", "--parents", "-n", "1", oid, "--")
	if err != nil {
		return nil, err
	}
	if parents := strings.Fields(output); len(parents) > 3 {
		untracked := parents[3]
		output, err := runGitCommand(ctx, git, root, "ls-tree", "-r", "--name-only", "-z", untracked)
		if err != nil {
			return nil, err
		}
		for name := range strings.SplitSeq(output, "\x00") {
			if name != "" {
				files = append(files, gitStashReviewFile{change: gitChange{status: "A", path: name}, revision: untracked, untracked: true})
			}
		}
	}
	return files, nil
}

func (m *editorApp) openGitStashReview(ref, oid, message string) {
	git := &m.tools.git
	root := git.snapshot.root
	preview := &gitStashReview{ref: ref, oid: oid, message: message, selected: -1}
	preview.read = ui.NewEffect[[]gitStashReviewFile, int](func(ctx context.Context) ([]gitStashReviewFile, error) {
		return readGitStashReview(ctx, root, ref, oid)
	})
	git.review = &gitReviewState{open: true, auditOnly: true, root: root, stash: preview}
}

func (s *gitReviewState) selectGitStashFile(index int) {
	stash := s.stash
	if index == stash.selected {
		return
	}
	stash.selected = index
	file := stash.files[index]
	s.change, s.revision, s.parent = file.change, file.revision, file.parent
	s.reload()
}

func (m *editorApp) gitStashReviewFiles(c ui.C, s *gitReviewState, busy bool) {
	stash := s.stash
	ui.Column(c).Width(min(268, max(175, c.Bounds().Width*.26))).Shrink(0).FillHeight().Gap(5).Children(func() {
		ui.Text(c, stash.ref).Bold().FontSize(12)
		ui.Wrap(c, stash.message).FillWidth().Muted().FontSize(12)
		if stash.selected >= 0 && stash.selected < len(stash.files) && ui.Button(c.Part("restore-file"), uiText(string(gitShelfFile))+"…").Outline().Height(28).Disabled(busy || stash.files[stash.selected].change.original != "").Clicked() {
			file := stash.files[stash.selected]
			c.After(func() {
				m.tools.git.review = nil
				m.openGitRepoAction(gitShelfFile, s.root, file.revision, file.change.path)
			})
		}
		s.fileList.Label = func(index int) string { return stash.files[index].change.path }
		ui.List(c.Part("files"), &s.fileList, len(stash.files), func(row ui.ListRow) {
			file := stash.files[row.Index]
			status := gitChangeLabel(file.change)
			if file.untracked {
				status = uiText("未跟踪")
			}
			row.Element.Height(32).Children(func() {
				selected := row.Index == stash.selected
				item := ui.Row(row.C).Fill().PadX(7).Gap(6).Items(ui.Center).Radius(6)
				item.HitWith(ui.ID(row.C.Part("file")), uiText("查看贮藏文件")+" · "+file.change.path+" · "+status,
					gfx.HitOptions{Role: gfx.RoleButton, Disabled: busy, Selected: selected}).
					Tooltip(file.change.path).Hover(ui.Look{}.Background(m.theme.Hover))
				if selected {
					item.Background(m.theme.Selection)
				}
				item.Children(func() {
					icon, color := m.fileAppearance(file.change.path)
					ui.Icon(row.C, icon).Size(15, 15).Color(color).Shrink(0)
					ui.Text(row.C, file.change.path).Grow(1).MinWidth(0).Ellipsis()
					ui.Text(row.C, status).FontSize(11).Muted().Shrink(0)
				})
				if item.Clicked() {
					row.C.After(func() { s.selectGitStashFile(row.Index) })
				}
			})
		}).FillWidth().Grow(1).MinHeight(0).Scrollbars().Label(uiText("贮藏文件"))
		if index, submitted := s.fileList.Submitted(); !busy && submitted && index >= 0 && index < len(stash.files) {
			c.After(func() { s.selectGitStashFile(index) })
		}
	})
}
