package editor

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

const maxAIReferenceBytes = 64 << 10
const maxAIReferences = 16

// References are snapshots. They carry context but confer no permission to edit a file.
type aiReference struct {
	Kind  string `json:"kind"`
	Path  string `json:"path"`
	Scope string `json:"scope"`
	Text  string `json:"text"`
}

func (m *editorApp) addAIReference(reference aiReference) bool {
	a := &m.ai
	if reference.Text == "" {
		return false
	}
	m.openAIAt(nil, "", false)
	a.attachments = slices.DeleteFunc(a.attachments, func(item aiAttachment) bool { return item.automatic })
	if slices.Contains(a.references, reference) {
		return true
	}
	size := len(reference.Text)
	for _, previous := range a.references {
		size += len(previous.Text)
	}
	if len(a.references) >= maxAIReferences || size > maxAIReferenceBytes {
		a.message = uiText("引用超过 64 KiB 或 16 项，请先移除部分引用或缩小范围")
		return false
	}
	a.references = append(a.references, reference)
	a.message = ""
	return true
}

func (m *editorApp) addAISelection(tab *editorTab, value string, first, last int) bool {
	path := tab.doc.path
	if path == "" {
		path = tab.title()
	}
	line := 1 + strings.Count(value[:first], "\n")
	end := last
	if end > first && value[end-1] == '\n' {
		end--
	}
	lastLine := line + strings.Count(value[first:end], "\n")
	scope := fmt.Sprintf(uiText("第 %d 行"), line)
	if lastLine > line {
		scope = fmt.Sprintf(uiText("第 %d–%d 行"), line, lastLine)
	}
	return m.addAIReference(aiReference{Kind: "代码选区", Path: path, Scope: scope, Text: strings.Clone(value[first:last])})
}

func (m *editorApp) aiProblemButton(c ui.C, path string, line, column int, message string, blocked bool) {
	label := uiText("将此问题添加到 AI")
	if ui.Button(c, label).Icon(aiAskIcon).IconOnly().Ghost().Size(26, 26).
		Shrink(0).Tooltip(label).Disabled(blocked).Clicked() {
		c.After(func() {
			m.addAIReference(aiReference{Kind: "项目报错", Path: path,
				Scope: fmt.Sprintf("%d:%d", line, max(1, column)), Text: message})
		})
	}
}

func (m *editorApp) addAIGitDiff(data *gitReviewData) bool {
	var body strings.Builder
	note := "\n" + uiText("差异过大，已省略超出限制的部分")
	limit := maxAIReferenceBytes - len(note)
	result := data.comparison.diff.full
	truncated := false
blocks:
	for _, block := range data.comparison.diff.blocks {
		header := fmt.Sprintf("@@ -%d,%d +%d,%d @@\n", block.historyFrom+1, block.historyTo-block.historyFrom,
			block.currentFrom+1, block.currentTo-block.currentFrom)
		if body.Len()+len(header)+2 > limit {
			truncated = true
			break
		}
		body.WriteString(header)
		for _, side := range []struct {
			sign  byte
			lines []string
		}{{'-', result.Left[block.historyFrom:block.historyTo]}, {'+', result.Right[block.currentFrom:block.currentTo]}} {
			for _, line := range side.lines {
				remaining := limit - body.Len() - 2
				if len(line) > remaining {
					if remaining > 0 {
						body.WriteByte(side.sign)
						body.WriteString(line[:aiTaskTextEnd(line, remaining)])
					}
					truncated = true
					break blocks
				}
				body.WriteByte(side.sign)
				body.WriteString(line)
				body.WriteByte('\n')
			}
		}
	}
	if truncated {
		body.WriteString(note)
	}
	scope := "未暂存"
	switch {
	case data.revision != "":
		scope = data.revision
	case data.wholeWorking:
		scope = "工作区"
	case data.staged:
		scope = "已暂存"
	}
	return m.addAIReference(aiReference{Kind: "Git 差异", Path: filepath.Join(data.root, data.path), Scope: uiText(scope), Text: body.String()})
}

func (m *editorApp) aiReferenceButton(c ui.C, blocked bool) {
	a := &m.ai
	if len(a.references) == 0 {
		return
	}
	label := fmt.Sprintf(uiText("查看引用 · %d 项"), len(a.references))
	if ui.Button(c, label).Icon(fileIcon).Ghost().Height(27).FontSize(12).Disabled(blocked).Clicked() {
		c.After(func() {
			reference := a.references[0]
			a.referencePreview, a.referencePreviewOpen = &reference, true
		})
	}
}

func (m *editorApp) aiReferenceDialog(c ui.C) {
	a := &m.ai
	reference := a.referencePreview
	if reference == nil {
		return
	}
	dismissed := ui.ModalWith(c, &a.referencePreviewOpen, uiText("发送前预览"), ui.ModalSpec{Width: min(900, c.Bounds().Width-32), Height: min(510, c.Bounds().Height-32)}, func() {
		ui.Row(c.Part("references")).FillWidth().Grow(1).MinHeight(0).Gap(10).Children(func() {
			ui.Scroll(c.Part("sources")).Width(min(218, c.Bounds().Width/3)).FillHeight().Scrollbars().Children(func() {
				ui.Column(c.Part("items")).FillWidth().Gap(2).Children(func() {
					for i, item := range a.references {
						label := uiText(item.Kind) + " · " + aiPathName(item.Path)
						button := ui.Button(c.KeyInt(i), label).Ghost().FillWidth().Height(28).FontSize(12).
							Ellipsis().Tooltip(item.Path + " · " + item.Scope)
						if item == *reference {
							button.Secondary()
						}
						if button.Clicked() {
							c.After(func() {
								a.referencePreview, a.referencePreviewBody = &item, aiMessageBody{}
							})
						}
					}
				})
			})
			ui.Column(c.Part("preview")).FillHeight().Grow(1).MinWidth(0).MinHeight(0).Gap(6).Children(func() {
				ui.Wrap(c.Part("source"), reference.Path+" · "+reference.Scope).FillWidth().Muted()
				ui.Scroll(c.Part("body")).FillWidth().Grow(1).MinHeight(0).Scrollbars().Children(func() {
					m.aiMessageText(c.Part("text"), &a.referencePreviewBody, uiText("引用正文"), reference.Text, 13, false, false)
				})
			})
		})
	}, func() {
		if ui.Button(c.Part("remove"), uiText("移除引用")).Icon(closeIcon).Ghost().Clicked() {
			c.After(func() {
				index := slices.Index(a.references, *reference)
				if index >= 0 {
					a.references = slices.Delete(a.references, index, index+1)
				}
				a.referencePreview, a.referencePreviewBody = nil, aiMessageBody{}
				if len(a.references) > 0 {
					remaining := a.references[min(max(index, 0), len(a.references)-1)]
					a.referencePreview = &remaining
				} else {
					a.referencePreviewOpen, a.focusPrompt = false, true
				}
			})
		}
		if ui.Button(c.Part("done"), uiText("关闭")).Ghost().Clicked() {
			a.referencePreviewOpen = false
		}
	})
	if dismissed || !a.referencePreviewOpen {
		a.referencePreview, a.referencePreviewBody, a.focusPrompt = nil, aiMessageBody{}, true
	}
}
