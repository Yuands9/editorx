package editor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitRestoreDialog struct {
	open, working bool
	action        gitAction
	hunk          int
	root, path    string
	fingerprint   string
	problem       string
	read          *ui.EffectState[string, int]
}

func (change gitChange) canRestoreWorktree() bool {
	return len(change.status) == 2 && !change.conflicted() &&
		(change.status[1] == 'M' || change.status[1] == 'D')
}

func gitRestoreIndex(ctx context.Context, git, root, path string) (string, error) {
	if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
		return "", errors.New(uiText("Git 路径不属于当前仓库"))
	}
	index, err := runGitCommand(ctx, git, root, "ls-files", "--stage", "-z", "--", path)
	if err != nil {
		return "", err
	}
	entry, remainder, _ := strings.Cut(index, "\x00")
	metadata, name, _ := strings.Cut(entry, "\t")
	if name != filepath.ToSlash(path) || remainder != "" || !strings.HasSuffix(metadata, " 0") ||
		!strings.HasPrefix(metadata, "100644 ") && !strings.HasPrefix(metadata, "100755 ") {
		return "", errors.New(uiText("请选择一个已跟踪的文件"))
	}
	return index, nil
}

func gitRestoreFingerprint(ctx context.Context, git, root, path string) (string, error) {
	index, err := gitRestoreIndex(ctx, git, root, path)
	if err != nil {
		return "", err
	}
	patch, err := runGitCommandInput(ctx, git, root, "", 16<<20, "diff", "--no-color",
		"--no-ext-diff", "--no-textconv", "--no-renames", "--binary", "--diff-filter=MD", "--", path)
	if err != nil {
		return "", err
	}
	if patch == "" {
		return "", errors.New(uiText("该文件没有可还原的未暂存改动"))
	}
	sha := sha256.New()
	_, _ = sha.Write([]byte(index))
	_, _ = sha.Write([]byte(patch))
	return hex.EncodeToString(sha.Sum(nil)), nil
}

func (m *editorApp) openGitRestoreDialog(root string, change gitChange) {
	if !change.canRestoreWorktree() || !m.activateGitChangeRepository(root) {
		return
	}
	state := &m.tools.git
	if state.requestAction == gitRestoreWorktree {
		state.issue = ""
	}
	dialog := &gitRestoreDialog{open: true, action: gitRestoreWorktree, root: root, path: change.path}
	dialog.read = ui.NewEffect[string, int](func(ctx context.Context) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		git, err := exec.LookPath(toolName("git.exe"))
		if err != nil {
			return "", err
		}
		return gitRestoreFingerprint(ctx, git, root, change.path)
	})
	state.restore = dialog
}

func gitHunkFingerprint(patch string) string {
	sum := sha256.Sum256([]byte(patch))
	return hex.EncodeToString(sum[:])
}

func restoreGitWorktreeHunk(ctx context.Context, git, root, fingerprint string, values []string) error {
	if len(values) != 2 {
		return errors.New(uiText("请选择要还原的差异块"))
	}
	path := values[0]
	selected, err := strconv.Atoi(values[1])
	if err != nil || selected < 0 {
		return errors.New(uiText("请选择要还原的差异块"))
	}
	if _, err := gitRestoreIndex(ctx, git, root, path); err != nil {
		return err
	}
	patch, err := gitReviewPatch(ctx, git, gitReviewData{root: root, path: path})
	if err != nil {
		return err
	}
	if gitHunkFingerprint(patch) != fingerprint {
		return errors.New(uiText("确认后文件或暂存版本已变更，请重新查看差异"))
	}
	hunks := parseGitPatch(patch)
	if selected >= len(hunks) {
		return errors.New(uiText("请选择要还原的差异块"))
	}
	// A content hunk may share a patch header with a permission change.
	// Use only the file names and selected lines so the mode stays intact.
	header, body, found := strings.Cut(hunks[selected].patch, "\n@@ ")
	_, filenames, named := strings.Cut(header, "\n--- ")
	if !found || !named {
		return errors.New(uiText("请选择要还原的差异块"))
	}
	patch = "--- " + filenames + "\n@@ " + body
	_, err = runGitCommandInput(ctx, git, root, patch, localHistoryFileSizeLimit,
		"apply", "--reverse", "--whitespace=nowarn", "--recount", "-")
	return err
}

func (m *editorApp) openGitHunkRestore(s *gitReviewState) {
	data := s.data
	if data == nil || data.staged || data.revision != "" || s.auditOnly ||
		s.selected >= len(data.hunks) || !strings.EqualFold(data.root, m.tools.git.snapshot.root) {
		return
	}
	m.tools.git.issue = ""
	m.tools.git.restore = &gitRestoreDialog{open: true, action: gitRestoreHunk, root: data.root,
		path: data.path, hunk: s.selected, fingerprint: gitHunkFingerprint(data.patch)}
}

func (m *editorApp) showGitRestoreDialog(c ui.C) {
	git := &m.tools.git
	dialog := git.restore
	if dialog == nil {
		return
	}
	if dialog.read != nil {
		ui.Effect(c.Part("fingerprint"), dialog.read, 0)
		if fingerprint, err, done := dialog.read.Take(); done {
			dialog.read = nil
			dialog.fingerprint = fingerprint
			if err != nil {
				dialog.problem = err.Error()
			}
		}
	}
	title := uiText(string(dialog.action))
	busy := dialog.working || git.request != nil
	if ui.ModalWith(c, &dialog.open, title, ui.ModalSpec{Width: 510, NoClose: busy}, func() {
		ui.Wrap(c, m.gitRepositoryLabel(dialog.root)+" · "+dialog.path).Bold().FillWidth()
		if dialog.action == gitRestoreHunk {
			ui.Wrap(c, fmt.Sprintf(uiText("将把第 %d 块恢复为暂存区版本。"), dialog.hunk+1)).FillWidth()
		} else {
			ui.Wrap(c, uiText("将用暂存区中的版本替换磁盘上的文件。")).FillWidth()
		}
		if dialog.read != nil {
			ui.Text(c, uiText("正在检查文件改动…")).Muted().FontSize(12)
		}
		if dialog.problem != "" {
			ui.Wrap(c, dialog.problem).FillWidth().Color(m.theme.Danger)
		}
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Disabled(busy).Clicked() {
			c.After(func() { git.restore = nil })
		}
		if ui.Button(c.Part("restore"), title).Destructive().Disabled(busy || dialog.fingerprint == "").Clicked() {
			c.After(func() {
				paths := []string{dialog.path}
				if dialog.action == gitRestoreHunk {
					paths = append(paths, strconv.Itoa(dialog.hunk))
				}
				m.startGit(dialog.action, dialog.fingerprint, paths)
				dialog.working = git.request != nil
				if !dialog.working {
					dialog.problem = git.issue
				}
			})
		}
	}) || !dialog.open {
		git.restore = nil
	}
}
