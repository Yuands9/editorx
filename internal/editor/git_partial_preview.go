package editor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitPartialPreview struct {
	committed, remaining []string
	left, right          ui.ListState
	added, removed       [2]int
	expanded             [2]string
}

func gitPartialCount(replaced, added, removed int) string {
	var parts []string
	if replaced > 0 {
		parts = append(parts, fmt.Sprintf(uiText("替换 %d 行"), replaced))
	}
	if added > 0 {
		parts = append(parts, fmt.Sprintf(uiText("新增 %d 行"), added))
	}
	if removed > 0 {
		parts = append(parts, fmt.Sprintf(uiText("删除 %d 行"), removed))
	}
	if len(parts) == 0 {
		return fmt.Sprintf(uiText("已选 %d 行"), 0)
	}
	return strings.Join(parts, " · ")
}

func stageGitPartial(ctx context.Context, git, root string, env []string, head, patch string) error {
	if _, err := runGitCommandEnvironment(ctx, git, root, "", 4<<20, env, "read-tree", head); err != nil {
		return err
	}
	_, err := runGitCommandEnvironment(ctx, git, root, patch, 4<<20, env, "apply", "--cached", "--unidiff-zero", "--whitespace=nowarn", "-")
	return err
}

func (d *gitPartialDialog) startPreview() {
	path, root, version, patch := d.data.path, d.data.root, d.data.version, d.data.selectedPatch()
	d.problem = ""
	d.previewRead = ui.NewEffect[gitPartialPreview, int](func(ctx context.Context) (gitPartialPreview, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		var result gitPartialPreview
		git, err := exec.LookPath(toolName("git.exe"))
		if err != nil {
			return result, err
		}
		current, err := readGitCommitReviewVersion(ctx, git, gitCommitAttempt{root: root, paths: []string{path}})
		if err != nil {
			return result, err
		}
		if current != version {
			return result, errors.New(uiText("提交内容已变化，请重新审阅。"))
		}
		dir, err := os.MkdirTemp("", "editorx-lines-")
		if err != nil {
			return result, err
		}
		defer os.RemoveAll(dir)
		env := []string{"GIT_INDEX_FILE=" + filepath.Join(dir, "index")}
		if err := stageGitPartial(ctx, git, root, env, "HEAD", patch); err != nil {
			return result, err
		}
		for side, target := range []*[]string{&result.committed, &result.remaining} {
			args := []string{"diff", "--no-color", "--no-renames", "--no-ext-diff", "--no-textconv", "--unified=3"}
			if target == &result.committed {
				args = append(args, "--cached", "HEAD")
			}
			raw, err := runGitCommandEnvironment(ctx, git, root, "", 4<<20, env, append(args, "--", path)...)
			if err != nil {
				return result, err
			}
			inHunk := false
			hasLF, hasCRLF := false, false
			for line := range strings.SplitSeq(raw, "\n") {
				inHunk = inHunk || strings.HasPrefix(line, "@@ ")
				if !inHunk || line == "" {
					continue
				}
				if strings.HasPrefix(line, "\\ ") {
					line = uiText("末行无换行")
				} else if line[0] == '+' || line[0] == '-' {
					if line[0] == '+' {
						result.added[side]++
					} else {
						result.removed[side]++
					}
					if strings.HasSuffix(line, "\r") {
						hasCRLF = true
					} else {
						hasLF = true
					}
				}
				*target = append(*target, line)
			}
			for i, line := range *target {
				text := strings.TrimSuffix(line, "\r")
				if hasLF && hasCRLF && (line[0] == '+' || line[0] == '-') && (i+1 == len(*target) || (*target)[i+1] != uiText("末行无换行")) {
					if text != line {
						text += "  ·  CRLF"
					} else {
						text += "  ·  LF"
					}
				}
				(*target)[i] = text
			}
		}
		return result, nil
	})
}

func (m *editorApp) gitPartialPreviewBody(c ui.C, d *gitPartialDialog) {
	p := d.preview
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(10).Children(func() {
		for i, side := range []struct {
			title string
			lines []string
			list  *ui.ListState
		}{{"本次提交", p.committed, &p.left}, {"保留在工作区", p.remaining, &p.right}} {
			part := c.Key(side.title)
			ui.Column(part).Grow(1).MinWidth(0).FillHeight().Pad(8).Radius(8).Background(m.theme.Card).Gap(6).Children(func() {
				ui.Row(part.Part("heading")).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.Text(part, uiText(side.title)).Bold().Grow(1).Ellipsis()
					ui.Text(part, fmt.Sprintf("+%d", p.added[i])).Color(m.theme.Success)
					ui.Text(part, fmt.Sprintf("−%d", p.removed[i])).Color(m.theme.Danger)
				})
				if len(side.lines) == 0 {
					ui.Text(part, uiText("此文件没有剩余改动")).Muted()
					return
				}
				ui.List(part.Part("list"), side.list, len(side.lines), func(row ui.ListRow) {
					line := side.lines[row.Index]
					row.Element.Height(24).Children(func() {
						ui.Row(row.C).Fill().Items(ui.Center).Gap(4).Children(func() {
							text := ui.Text(row.C, line).Grow(1).MinWidth(0).Ellipsis().Hit(ui.ID(row.C.Part("hint")), line).Tooltip(line)
							switch line[0] {
							case '+':
								text.Color(m.theme.Success)
							case '-':
								text.Color(m.theme.Danger)
							case ' ':
							default:
								text.Muted()
							}
							if len(line) > 28 && ui.Button(row.C.Part("expand"), uiText("展开长行")+" · "+uiText(side.title)).Icon(expandIcon).IconOnly().Size(22, 22).Ghost().Tooltip(uiText("展开长行")).Clicked() {
								p.expanded[i] = line
							}
						})
					})
				}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
				if line := p.expanded[i]; line != "" {
					ui.Scroll(part.Part("full-line")).FillWidth().MaxHeight(100).Scrollbars().Children(func() {
						ui.Wrap(part, line).FillWidth()
					})
					if ui.Button(part.Part("collapse"), uiText("收起长行")+" · "+uiText(side.title)).Height(24).Ghost().Clicked() {
						p.expanded[i] = ""
					}
				}
			})
		}
	})
}
