package editor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/ui"
)

type markdownImageCopy struct {
	source, target string
}

type markdownImageCopies struct {
	sourceRoot, targetRoot string
	files                  []markdownImageCopy
	unavailable            int
}

type markdownSaveAsDialog struct {
	open         bool
	tab          *editorTab
	path, source string
	value        string
	complete     func(bool)
	wait         *ui.EffectState[markdownImageCopies, int]
	plan         markdownImageCopies
	problem      string
}

func (m *editorApp) prepareMarkdownSaveAs(tab *editorTab, target, value string, complete func(bool)) bool {
	source := tab.doc.path
	if tab.format() != "Markdown" || source == "" || editorPathsEqual(filepath.Dir(source), filepath.Dir(target)) ||
		!strings.Contains(value, "![") && !strings.Contains(value, "<") {
		return false
	}
	from := m.markdownImageScope(tab)
	to := m.projectRoot(target)
	if to == "" {
		to = filepath.Dir(target)
	}
	dialog := &markdownSaveAsDialog{open: true, tab: tab, path: target, source: source, value: value, complete: complete}
	dialog.wait = ui.NewEffect[markdownImageCopies, int](func(ctx context.Context) (markdownImageCopies, error) {
		return planMarkdownImageCopies(ctx, value, source, target, from, to)
	})
	m.markdownSaveAs = dialog
	m.invalidator.Invalidate()
	return true
}

// Keep relative image references intact, including reference-style links and
// HTML srcsets. Both sides must be inside the document folder or its project.
func planMarkdownImageCopies(ctx context.Context, value, source, target, sourceRoot, targetRoot string) (markdownImageCopies, error) {
	plan := markdownImageCopies{sourceRoot: sourceRoot, targetRoot: targetRoot}
	root, err := os.OpenRoot(sourceRoot)
	if err != nil {
		return plan, err
	}
	defer root.Close()
	seen := make(map[string]bool)
	err = walkMarkdownImageReferences(ctx, source, value, func(path string) {
		from, err := filepath.Rel(sourceRoot, path)
		if err != nil || !filepath.IsLocal(from) || seen[editorPathKey(path)] {
			return
		}
		seen[editorPathKey(path)] = true
		link, err := filepath.Rel(filepath.Dir(source), path)
		if err != nil {
			plan.unavailable++
			return
		}
		targetPath := filepath.Join(filepath.Dir(target), link)
		if editorPathsEqual(path, targetPath) {
			return
		}
		to, err := filepath.Rel(targetRoot, targetPath)
		if err != nil || !filepath.IsLocal(to) || editorPathsEqual(targetPath, target) {
			plan.unavailable++
			return
		}
		info, err := root.Stat(from)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxMarkdownImageBytes {
			plan.unavailable++
			return
		}
		plan.files = append(plan.files, markdownImageCopy{source: from, target: to})
	})
	return plan, err
}

func (plan markdownImageCopies) copy(ctx context.Context) error {
	source, err := os.OpenRoot(plan.sourceRoot)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.OpenRoot(plan.targetRoot)
	if err != nil {
		return err
	}
	defer target.Close()
	// Check every occupied destination before copying so a known conflict
	// cannot leave a partially copied set. The final writes also use O_EXCL.
	for _, item := range plan.files {
		if err := ctx.Err(); err != nil {
			return err
		}
		existing, err := readMarkdownAsset(target, item.target)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: %w", item.target, err)
		}
		raw, err := readMarkdownAsset(source, item.source)
		if err != nil {
			return fmt.Errorf("%s: %w", item.source, err)
		}
		if !bytes.Equal(existing, raw) {
			return fmt.Errorf(uiText("同名图片文件内容不同：%s"), item.target)
		}
	}
	for _, item := range plan.files {
		if err := ctx.Err(); err != nil {
			return err
		}
		raw, err := readMarkdownAsset(source, item.source)
		if err != nil {
			return fmt.Errorf("%s: %w", item.source, err)
		}
		if err := target.MkdirAll(filepath.Dir(item.target), 0755); err != nil {
			return err
		}
		if err := writeMarkdownImage(target, item.target, raw); err != nil {
			return fmt.Errorf("%s: %w", item.target, err)
		}
	}
	return nil
}

func (m *editorApp) markdownSaveAsView(c ui.C) {
	dialog := m.markdownSaveAs
	if dialog == nil {
		return
	}
	save := func(copyImages bool) {
		m.markdownSaveAs = nil
		tab := dialog.tab
		if !m.hasTab(tab) || tab.savingText != nil || !editorPathsEqual(tab.doc.path, dialog.source) ||
			m.savePathInUse(tab, dialog.path) || tab.source.text.CommittedString() != dialog.value {
			m.fail(errors.New(uiText("另存目标或文档已变化，请重新另存")))
			if dialog.complete != nil {
				dialog.complete(false)
			}
			return
		}
		value := tab.source.text.CommittedString()
		if copyImages {
			m.queueTextSaveWithAssets(tab, dialog.path, value, tab.doc, m.documentHistory(), dialog.complete, false, &dialog.plan)
		} else {
			m.saveTextSnapshot(tab, dialog.path, value, nil, dialog.complete)
		}
	}
	if dialog.wait != nil {
		ui.Effect(c.Part("inspect"), dialog.wait, 0)
		if plan, err, ready := dialog.wait.Take(); ready {
			dialog.wait, dialog.plan = nil, plan
			if err != nil {
				dialog.problem = err.Error()
			} else if len(plan.files) == 0 && plan.unavailable == 0 {
				c.After(func() { save(false) })
				return
			}
		}
	}
	ui.ModalWith(c, &dialog.open, uiText("另存 Markdown 图片"), ui.ModalSpec{Width: 570}, func() {
		ui.Wrap(c, fmt.Sprintf(uiText("保存到 %s"), dialog.path)).Muted()
		switch {
		case dialog.wait != nil:
			ui.Text(c, uiText("正在检查本地图片…")).Muted()
		case dialog.problem != "":
			ui.Wrap(c, dialog.problem).Color(m.theme.Danger)
		default:
			ui.Wrap(c, fmt.Sprintf(uiText("可以复制 %d 张本地图片，并保持原来的相对路径。原文和原图会保留。"), len(dialog.plan.files)))
			if dialog.plan.unavailable > 0 {
				ui.Wrap(c, fmt.Sprintf(uiText("%d 张图片无法复制，请保存后核对这些引用。"), dialog.plan.unavailable)).Color(m.theme.Danger)
			}
		}
	}, func() {
		if ui.Button(c, uiText("取消")).Ghost().Clicked() {
			dialog.open = false
		}
		if ui.Button(c, uiText("仅保存正文")).Outline().Disabled(dialog.wait != nil).Clicked() {
			c.After(func() { save(false) })
		}
		if ui.Button(c, uiText("复制图片并保存")).Disabled(dialog.wait != nil || dialog.problem != "" ||
			len(dialog.plan.files) == 0).Clicked() {
			c.After(func() { save(true) })
		}
	})
	if !dialog.open {
		m.markdownSaveAs = nil
		if dialog.complete != nil {
			dialog.complete(false)
		}
	}
}
