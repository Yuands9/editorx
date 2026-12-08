package editor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitRevisionFile struct {
	revision, fingerprint string
	before, after         []byte
	present               bool
}

type gitRevisionRestoreDialog struct {
	open, working      bool
	root, path, commit string
	problem            string
	file               gitRevisionFile
	preview            *gitReviewState
	read               *ui.EffectState[gitRevisionFile, int]
}

func readGitRevisionFile(ctx context.Context, git, root, revision, relative string) (gitRevisionFile, error) {
	var value gitRevisionFile
	if !filepath.IsLocal(relative) || filepath.Clean(relative) == "." {
		return value, errors.New(uiText("Git 路径不属于当前仓库"))
	}
	status, err := readGitStatus(ctx, git, root)
	if err != nil {
		return value, err
	}
	if status.hasConflicts() || status.operation != "" {
		return value, errors.New(uiText("请先完成或中止当前 Git 操作"))
	}
	value.revision, err = gitBranchCommit(ctx, git, root, revision)
	if err != nil {
		return value, err
	}
	name := filepath.ToSlash(relative)
	entry, err := runGitCommand(ctx, git, root, "ls-tree", "-z", value.revision, "--", name)
	if err != nil {
		return value, err
	}
	header, entryPath, _ := strings.Cut(strings.TrimSuffix(entry, "\x00"), "\t")
	if entryPath != name || !(strings.HasPrefix(header, "100644 blob ") || strings.HasPrefix(header, "100755 blob ")) {
		return value, errors.New(uiText("所选提交中没有这个普通文件"))
	}
	target, err := runGitCommandInput(ctx, git, root, "", localHistoryFileSizeLimit, "cat-file", "--filters", value.revision+":"+name)
	if err != nil {
		return value, err
	}
	value.after = []byte(target)

	worktree, err := os.OpenRoot(root)
	if err != nil {
		return value, err
	}
	defer worktree.Close()
	info, err := worktree.Lstat(relative)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return value, err
	default:
		if !info.Mode().IsRegular() {
			return value, errors.New(uiText("目标路径已被目录、链接或其他类型占用"))
		}
		source, err := worktree.Open(relative)
		if err != nil {
			return value, err
		}
		defer source.Close()
		if info.Size() > localHistoryFileSizeLimit {
			return value, errHistoryCompareBytes
		}
		value.before, err = io.ReadAll(io.LimitReader(largeEditContextReader{ctx: ctx, Reader: source}, localHistoryFileSizeLimit+1))
		if err != nil {
			return value, err
		}
		if len(value.before) > localHistoryFileSizeLimit {
			return value, errHistoryCompareBytes
		}
		value.present = true
	}
	// Include the resolved target and both disk versions. Missing and empty
	// files are distinct, and a filter or permission change invalidates consent.
	mode := os.FileMode(0)
	if info != nil {
		mode = info.Mode()
	}
	value.fingerprint = fmt.Sprintf("%s:%t:%o:%x:%x", value.revision, value.present, mode, sha256.Sum256(value.before), sha256.Sum256(value.after))
	return value, nil
}

func gitRestoreRevisionArgs(ctx context.Context, git, root, fingerprint string, paths []string) ([]string, error) {
	if len(paths) != 2 || fingerprint == "" {
		return nil, errors.New(uiText("请先检查历史版本差异"))
	}
	value, err := readGitRevisionFile(ctx, git, root, paths[1], paths[0])
	if err != nil {
		return nil, err
	}
	if value.fingerprint != fingerprint {
		return nil, errors.New(uiText("确认后磁盘文件或目标版本已变化，请重新预览"))
	}
	return []string{"restore", "--source=" + value.revision, "--worktree", "--", paths[0]}, nil
}

func (m *editorApp) openGitRevisionRestore(s *gitReviewState, change gitChange) {
	if s.root == "" || s.revision == "" || strings.HasPrefix(change.status, "D") || m.gitRevisionRestore != nil {
		return
	}
	d := &gitRevisionRestoreDialog{open: true, root: s.root, path: change.path, commit: s.revision}
	d.reload()
	m.gitRevisionRestore = d
	if m.nativeWindow != nil && s.window != nil {
		m.nativeWindow.Show()
	}
	m.invalidator.Invalidate()
}

func (d *gitRevisionRestoreDialog) reload() {
	root, path, revision := d.root, d.path, d.commit
	d.problem, d.file, d.preview = "", gitRevisionFile{}, nil
	d.read = ui.NewEffect[gitRevisionFile, int](func(ctx context.Context) (gitRevisionFile, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		git, err := exec.LookPath(toolName("git.exe"))
		if err != nil {
			return gitRevisionFile{}, err
		}
		return readGitRevisionFile(ctx, git, root, revision, path)
	})
}

func (m *editorApp) showGitRevisionRestore(c ui.C) {
	d := m.gitRevisionRestore
	if d == nil {
		return
	}
	if d.read != nil {
		ui.Effect(c.Part("read"), d.read, 0)
		if file, err, done := d.read.Take(); done {
			d.read, d.file = nil, file
			if err != nil {
				d.problem = err.Error()
			} else {
				before, beforeErr := decodeHistoryComparison(d.path, file.before)
				after, afterErr := decodeHistoryComparison(d.path, file.after)
				if beforeErr == nil && afterErr == nil {
					diff := localHistoryComparison{old: before, current: after}
					diff.compareLines()
					d.preview = &gitReviewState{auditOnly: true, restoringRevision: true,
						data: &gitReviewData{path: d.path, comparison: diff}}
				}
			}
		}
	}
	busy := d.working || m.tools.git.request != nil
	title := uiText(string(gitRestoreRevision))
	if ui.ModalWith(c, &d.open, title, ui.ModalSpec{Width: min(1100, c.Bounds().Width-24), Height: min(670, c.Bounds().Height-24), NoClose: d.working}, func() {
		ui.Text(c, m.gitRepositoryLabel(d.root)+" · "+d.path).Bold().FillWidth().Ellipsis()
		ui.Wrap(c, uiText("将用所选提交中的版本更新此文件。")).FillWidth().Muted()
		if d.problem != "" {
			ui.Wrap(c, d.problem).FillWidth().MaxLines(3).Color(m.theme.Danger)
		}
		if d.read != nil {
			ui.Text(c, uiText("正在检查文件改动…")).Muted()
		}
		if d.file.fingerprint == "" {
			return
		}
		left := uiText("当前磁盘文件")
		if !d.file.present {
			left = uiText("文件当前不存在")
		}
		right := uiText("所选历史版本") + " · " + d.file.revision[:min(8, len(d.file.revision))]
		if d.preview != nil {
			ui.Row(c.Part("versions")).FillWidth().Gap(8).Children(func() {
				ui.Text(c, left).Grow(1).MinWidth(0).Ellipsis()
				ui.Text(c, right).Grow(1).MinWidth(0).Ellipsis()
			})
			ui.Column(c.Part("diff")).FillWidth().Grow(1).MinHeight(0).Gap(4).Children(func() {
				m.gitDiffBody(c.Part("preview"), d.preview, busy)
			})
		} else {
			ui.Wrap(c, uiText("此文件使用大小和校验值预览。")).FillWidth().Muted()
			if d.file.present {
				sum := sha256.Sum256(d.file.before)
				left += fmt.Sprintf(" · %d B · %x", len(d.file.before), sum[:8])
			}
			sum := sha256.Sum256(d.file.after)
			ui.Wrap(c, left).FillWidth()
			ui.Wrap(c, right+fmt.Sprintf(" · %d B · %x", len(d.file.after), sum[:8])).FillWidth()
		}
	}, func() {
		if ui.Button(c.Part("refresh"), uiText("重新预览")).Icon(refreshIcon).Ghost().Disabled(busy || d.read != nil).Clicked() {
			c.After(d.reload)
		}
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Disabled(d.working).Clicked() {
			c.After(func() { m.gitRevisionRestore = nil })
		}
		if ui.Button(c.Part("apply"), uiText("确认还原")).Destructive().Disabled(busy || d.file.fingerprint == "" || d.problem != "").Clicked() {
			c.After(func() {
				m.setGitDirectory(d.root)
				m.tools.git.snapshot.root = d.root
				m.startGit(gitRestoreRevision, d.file.fingerprint, []string{d.path, d.file.revision})
				d.working = m.tools.git.request != nil
				if !d.working {
					d.problem = m.tools.git.issue
				}
			})
		}
	}) || !d.open {
		m.gitRevisionRestore = nil
	}
}
