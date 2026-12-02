package editor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestProjectTreeDragMovesEntries(t *testing.T) {
	for _, mode := range []struct {
		name string
		new  func() *editorApp
	}{{"EditorX", newEditorApp}, {"EditorX IDE", newIDEEditorApp}} {
		t.Run(mode.name, func(t *testing.T) {
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			directory := t.TempDir()
			root := filepath.Join(directory, "拖拽项目")
			source, target := filepath.Join(root, "来源"), filepath.Join(root, "归档")
			bundle := filepath.Join(source, "附件")
			child := filepath.Join(bundle, "子目录")
			check(os.MkdirAll(child, 0700))
			check(os.MkdirAll(target, 0700))
			file := filepath.Join(source, "笔记.txt")
			check(os.WriteFile(file, []byte("original"), 0600))
			check(os.WriteFile(filepath.Join(bundle, "附件.txt"), []byte("attached"), 0600))
			check(os.WriteFile(filepath.Join(child, "子文件.txt"), []byte("nested"), 0600))
			sourceConflict, targetConflict := filepath.Join(source, "冲突.txt"), filepath.Join(target, "冲突.txt")
			check(os.WriteFile(sourceConflict, []byte("keep source"), 0600))
			check(os.WriteFile(targetConflict, []byte("keep target"), 0600))

			store, err := openSessionStore(filepath.Join(directory, "data"))
			check(err)
			m := mode.new()
			store.attach(m)
			m.addProjects(root)
			session := openTestSession(t, m)
			check(session.Resize(1120, 760))
			m.toggleProjectFolder(m.workspace.findNode(source))
			check(session.Frame())
			waitProjectLoads(t, m, session)
			m.loadTextFile(file, "", nil)
			tab := m.active
			tab.source.replace("unsaved draft")
			check(session.Frame())

			point := func(path string) gfx.Point {
				t.Helper()
				for index, row := range m.workspace.rows {
					if row.node.path != path {
						continue
					}
					id := m.workspace.state.RowID(index)
					for _, hit := range session.Snapshot().Hits {
						if hit.ID == id && !hit.IsLabel {
							return gfx.Point{X: hit.Bounds.X + hit.Bounds.Width/2, Y: hit.Bounds.Y + hit.Bounds.Height/2}
						}
					}
				}
				t.Fatalf("project row is not visible: %s", path)
				return gfx.Point{}
			}
			drag := func(path string, to gfx.Point) {
				t.Helper()
				from := point(path)
				check(session.Press(from.X, from.Y))
				check(session.Move(to.X, to.Y))
				check(session.Release(to.X, to.Y))
				waitProjectLoads(t, m, session)
			}
			assertFile := func(path, expected string) {
				t.Helper()
				data, err := os.ReadFile(path)
				check(err)
				if string(data) != expected {
					t.Fatalf("unexpected contents for %s: %q", path, data)
				}
			}
			assertMissing := func(path string) {
				t.Helper()
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("original path %s still exists: %v", path, err)
				}
			}

			dragLabels := func() []string {
				var labels []string
				for _, label := range session.Snapshot().Texts {
					if label.Layer == gfx.TooltipLayer {
						labels = append(labels, label.Value)
					}
				}
				return labels
			}
			assertPreview := func(source string) {
				t.Helper()
				if labels := dragLabels(); len(labels) != 1 || labels[0] != source {
					t.Fatalf("drag preview = %q, want one line with %q", labels, source)
				}
			}
			rowHighlighted := func(at gfx.Point, color gfx.Color) bool {
				for _, shape := range session.Snapshot().Primitives {
					if shape.Color == color && shape.Bounds.Width > 100 &&
						at.X >= shape.Bounds.X && at.X < shape.Bounds.X+shape.Bounds.Width &&
						at.Y >= shape.Bounds.Y && at.Y < shape.Bounds.Y+shape.Bounds.Height {
						return true
					}
				}
				return false
			}
			destinationRow := point(target)
			outside := gfx.Point{X: destinationRow.X + 460, Y: destinationRow.Y}
			sourceRow := point(file)
			sourceColor, targetColor := m.theme.Ring.WithAlpha(0.24), m.theme.Ring.WithAlpha(0.10)
			check(session.Press(sourceRow.X, sourceRow.Y))
			check(session.Move(destinationRow.X, destinationRow.Y))
			assertPreview("笔记.txt")
			if !rowHighlighted(sourceRow, sourceColor) || !rowHighlighted(destinationRow, targetColor) {
				t.Fatal("drag did not distinguish the source row and destination folder")
			}
			if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
				check(session.Screenshot(filepath.Join(output, strings.ReplaceAll(mode.name, " ", "-")+"-project-drag.png")))
			}
			check(session.Move(outside.X, outside.Y))
			assertPreview("笔记.txt")
			if !rowHighlighted(sourceRow, sourceColor) || rowHighlighted(destinationRow, targetColor) {
				t.Fatal("drag retained the old target or lost the source outside the project tree")
			}
			check(session.Release(outside.X, outside.Y))
			if labels := dragLabels(); len(labels) != 0 {
				t.Fatalf("drag preview remained after release: %q", labels)
			}
			assertFile(file, "original")

			rootRow := point(root)
			check(session.Press(rootRow.X, rootRow.Y))
			check(session.Move(destinationRow.X, destinationRow.Y))
			if m.workspace.state.Dragging() || len(dragLabels()) != 0 {
				t.Fatal("the project root started a drag preview")
			}
			check(session.Release(destinationRow.X, destinationRow.Y))

			drag(file, destinationRow)
			targetFile := filepath.Join(target, "笔记.txt")
			assertMissing(file)
			assertFile(targetFile, "original")
			if m.active != tab || tab.doc.path != targetFile || !tab.modified() || tab.source.text.String() != "unsaved draft" {
				t.Fatal("moving the file changed or detached its existing draft")
			}
			drag(targetFile, point(root))
			rootFile := filepath.Join(root, "笔记.txt")
			assertMissing(targetFile)
			if m.active != tab || tab.doc.path != rootFile || !m.saveTab(tab, false) {
				t.Fatalf("saving after moving out of the directory failed: %s", m.errorText)
			}
			assertFile(rootFile, "unsaved draft")

			m.toggleProjectFolder(m.workspace.findNode(bundle))
			check(session.Frame())
			waitProjectLoads(t, m, session)
			drag(bundle, point(child))
			assertFile(filepath.Join(child, "子文件.txt"), "nested")
			folderRow := point(bundle)
			destinationRow = point(target)
			check(session.Press(folderRow.X, folderRow.Y))
			check(session.Move(destinationRow.X, destinationRow.Y))
			assertPreview("附件")
			check(session.Release(destinationRow.X, destinationRow.Y))
			waitProjectLoads(t, m, session)
			targetBundle := filepath.Join(target, "附件")
			assertMissing(bundle)
			assertFile(filepath.Join(targetBundle, "子目录", "子文件.txt"), "nested")
			drag(targetBundle, point(root))
			assertMissing(targetBundle)
			assertFile(filepath.Join(root, "附件", "附件.txt"), "attached")
			drag(sourceConflict, point(target))
			if !m.showError || !strings.Contains(m.errorText, "同名") {
				t.Fatalf("dropping onto an existing name did not report a conflict: %s", m.errorText)
			}
			assertFile(sourceConflict, "keep source")
			assertFile(targetConflict, "keep target")
		})
	}
}
