package editor

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/ui"
)

type ideProjectType uint8

const (
	ideProjectJava ideProjectType = 1 << iota
	ideProjectPython
	ideProjectBuild
	ideProjectFrontend
	ideProjectMaven
)

type ideProjectDetection struct {
	root    string
	found   ideProjectType
	request *ui.EffectState[ideProjectType, int]
}

func detectIDEProject(ctx context.Context, root string) (ideProjectType, error) {
	type directory struct {
		path  string
		depth int
	}
	queue := []directory{{root, 0}}
	var found ideProjectType
	for i := 0; i < len(queue); i++ {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		folder := queue[i]
		for _, marker := range []struct {
			name string
			kind ideProjectType
		}{
			{"pom.xml", ideProjectJava | ideProjectBuild | ideProjectMaven}, {"build.gradle", ideProjectJava | ideProjectBuild},
			{"build.gradle.kts", ideProjectJava | ideProjectBuild}, {"go.mod", ideProjectBuild},
			{"package.json", ideProjectFrontend | ideProjectBuild},
			{"pyproject.toml", ideProjectPython}, {"setup.py", ideProjectPython}, {"setup.cfg", ideProjectPython},
			{"requirements.txt", ideProjectPython}, {"Pipfile", ideProjectPython}, {"uv.lock", ideProjectPython},
			{".venv/pyvenv.cfg", ideProjectPython},
		} {
			if found&marker.kind == marker.kind {
				continue
			}
			if info, err := os.Stat(filepath.Join(folder.path, marker.name)); err == nil && !info.IsDir() {
				found |= marker.kind
			}
		}
		if found == ideProjectJava|ideProjectPython|ideProjectBuild|ideProjectFrontend|ideProjectMaven {
			break
		}
		if found&ideProjectJava == 0 {
			for _, source := range []string{"src/main/java", "src/test/java"} {
				if info, err := os.Stat(filepath.Join(folder.path, source)); err == nil && info.IsDir() {
					found |= ideProjectJava
					break
				}
			}
		}
		file, err := os.Open(folder.path)
		if err != nil {
			continue
		}
		entries, _ := file.ReadDir(256)
		_ = file.Close()
		for _, entry := range entries {
			name := strings.ToLower(entry.Name())
			if !entry.IsDir() {
				switch filepath.Ext(name) {
				case ".java":
					found |= ideProjectJava
				case ".py", ".pyw", ".pyi":
					found |= ideProjectPython
				}
				continue
			}
			if folder.depth >= 2 || len(queue) >= 24 || strings.HasPrefix(name, ".") {
				continue
			}
			switch name {
			case "venv", "env", "__pycache__", "target", "build", "out", "dist", "node_modules", "vendor":
				continue
			}
			queue = append(queue, directory{filepath.Join(folder.path, entry.Name()), folder.depth + 1})
		}
	}
	return found, nil
}

func (m *editorApp) updateIDEProjectType(c ui.C) {
	d := &m.ide.projectType
	root := m.currentToolbarProject()
	if root != d.root {
		*d = ideProjectDetection{root: root}
		if root != "" {
			d.request = ui.NewEffect[ideProjectType, int](func(ctx context.Context) (ideProjectType, error) {
				return detectIDEProject(ctx, root)
			})
		}
	}
	if d.request != nil {
		ui.Effect(c, d.request, 0)
		if found, _, done := d.request.Take(); done {
			d.found, d.request = found, nil
		}
	}
}

func (m *editorApp) activeIDEProjectType() ideProjectType {
	found := m.ide.projectType.found
	if m.active != nil {
		switch {
		case m.javaTab(m.active):
			found |= ideProjectJava
		case m.pythonTab(m.active):
			found |= ideProjectPython
		}
	}
	return found
}
