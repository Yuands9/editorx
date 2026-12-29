package editor

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

type gitTaskBook struct {
	Lines map[string]map[string]gitTaskLines `json:"lines,omitempty"`
	Names []string                           `json:"names"`
	Files map[string]string                  `json:"files"`
}

type gitTaskPanel struct {
	root, selected, problem string
	book                    gitTaskBook
	open, confirmStash      bool
	assign                  []gitChange
	name                    ui.Field
	list                    ui.ListState
}

func (book gitTaskBook) taskFor(change gitChange) string {
	if task, ok := book.Files[change.path]; ok {
		return task
	}
	return book.Files[change.original]
}

func (git *gitPanelState) visibleTaskChanges() []gitChange {
	if git.tasks.selected == "" {
		return git.snapshot.changes
	}
	return slices.DeleteFunc(slices.Clone(git.snapshot.changes), func(change gitChange) bool {
		return git.tasks.book.taskFor(change) != git.tasks.selected
	})
}

func gitTaskBookFile(directory, root string) string {
	key := sha256.Sum256([]byte(editorPathKey(root)))
	return filepath.Join(directory, "git-task-lists", fmt.Sprintf("%x.json", key[:16]))
}

func readGitTaskBook(file string) (gitTaskBook, error) {
	var book gitTaskBook
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return book, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &book)
	}
	return book, err
}

func (m *editorApp) loadGitTasks() {
	git := &m.tools.git
	root := git.snapshot.root
	if root == "" || git.tasks.root == root {
		return
	}
	git.tasks = gitTaskPanel{root: root}
	if m.dataDirectory == "" {
		return
	}
	book, err := readGitTaskBook(gitTaskBookFile(m.dataDirectory, root))
	if err != nil {
		git.tasks.problem = err.Error()
		return
	}
	git.tasks.book = book
}

func (m *editorApp) editGitTasks(edit func(*gitTaskBook) error) bool {
	git := &m.tools.git
	tasks := &git.tasks
	if tasks.root == "" || !editorPathsEqual(tasks.root, git.snapshot.root) {
		return false
	}
	directory := m.dataDirectory
	if directory == "" {
		var err error
		directory, err = editorDataDirectory()
		if err != nil {
			tasks.problem = err.Error()
			return false
		}
		m.dataDirectory = directory
	}
	file := gitTaskBookFile(directory, tasks.root)
	book, err := readGitTaskBook(file)
	if err == nil {
		err = edit(&book)
	}
	if err == nil {
		err = os.MkdirAll(filepath.Dir(file), 0700)
	}
	if err == nil {
		err = writeFileAtomically(file, func(w io.Writer) error {
			return json.NewEncoder(w).Encode(book)
		})
	}
	if err != nil {
		tasks.problem = err.Error()
		return false
	}
	tasks.book, tasks.problem = book, ""
	if tasks.selected != "" && !slices.Contains(book.Names, tasks.selected) {
		tasks.selected = ""
	}
	git.rows = nil
	return true
}

func (m *editorApp) openGitTaskManager(assign []gitChange) {
	m.loadGitTasks()
	tasks := &m.tools.git.tasks
	tasks.assign, tasks.open = assign, true
	tasks.name.SetText("")
	tasks.list = ui.ListState{}
}

func assignGitTask(book *gitTaskBook, changes []gitChange, task string) error {
	if task != "" && !slices.Contains(book.Names, task) {
		return errors.New(uiText("任务列表已变化，请重新选择"))
	}
	if book.Files == nil {
		book.Files = make(map[string]string)
	}
	for _, change := range changes {
		delete(book.Files, change.original)
		if task == "" {
			delete(book.Files, change.path)
		} else {
			book.Files[change.path] = task
		}
	}
	return nil
}

func (m *editorApp) gitTaskFilter(c ui.C, busy bool) {
	git := &m.tools.git
	tasks := &git.tasks
	options := append([]string{""}, tasks.book.Names...)
	if ui.Select(c.Part("filter"), &tasks.selected, options, func(name string) string {
		if name == "" {
			return uiText("全部变更")
		}
		return name
	}).Label(uiText("任务列表")).Grow(1).MinWidth(0).Height(26).Disabled(busy).Changed() {
		git.rows = nil
		git.tree = ui.TreeState{}
	}
}

func (m *editorApp) gitTaskMenu(c ui.C, items *ui.MenuItems) {
	git := &m.tools.git
	tasks := &git.tasks
	if items.Item(uiText("管理任务列表")).Icon(settingsIcon).Clicked() {
		c.After(func() { m.openGitTaskManager(nil) })
	}
	if saved := tasks.book.Lines[tasks.selected]; len(saved) > 0 {
		items.Sub(uiText("任务中的选区"), func(menu *ui.MenuItems) {
			for _, change := range git.snapshot.changes {
				if _, ok := saved[change.path]; ok && menu.Item(change.path).Disabled(change.status != " M").Clicked() {
					c.After(func() {
						m.openGitPartial(filepath.Join(git.snapshot.root, change.path), 0, 0)
						m.gitActivity.partial.task = tasks.selected
					})
				}
			}
		})
	}
	if items.Item(uiText("移动已选变更")).Icon(folderIcon).Disabled(len(git.selectedCommitPaths()) == 0).Clicked() {
		c.After(func() {
			var changes []gitChange
			for _, change := range git.visibleTaskChanges() {
				if git.commitSelected(change) {
					changes = append(changes, change)
				}
			}
			m.openGitTaskManager(changes)
		})
	}
	if tasks.selected != "" && items.Item(uiText("贮藏此列表")).
		Disabled(git.snapshot.operation != "" || git.snapshot.hasConflicts() || len(git.visibleTaskChanges()) == 0).Clicked() {
		c.After(func() { tasks.confirmStash = true })
	}
}

func (m *editorApp) gitTaskDialog(c ui.C) {
	git := &m.tools.git
	tasks := &git.tasks
	if tasks.confirmStash {
		name := tasks.selected
		changes := git.visibleTaskChanges()
		description := fmt.Sprintf(uiText("将贮藏「%s」中的 %d 个文件，包括已暂存和未跟踪的改动。"), name, len(changes))
		ui.ModalWith(c.Part("stash"), &tasks.confirmStash, uiText("贮藏任务列表"), ui.ModalSpec{Width: 470, Description: description}, nil, func() {
			if ui.Button(c.Part("cancel-stash"), uiText("取消")).Ghost().Clicked() {
				c.After(func() { tasks.confirmStash = false })
			}
			if ui.Button(c.Part("confirm-stash"), uiText("贮藏此列表")).Disabled(git.request != nil || name == "" || len(changes) == 0).Clicked() {
				c.After(func() {
					var paths []string
					for _, change := range changes {
						paths = append(paths, change.paths()...)
					}
					slices.Sort(paths)
					m.startGit(gitTaskStash, name, slices.Compact(paths))
					if git.request != nil {
						tasks.confirmStash = false
					}
				})
			}
		})
	}
	if !tasks.open {
		return
	}
	title := "管理任务列表"
	if len(tasks.assign) != 0 {
		title = "移动到任务列表"
	}
	setAssignment := func(task string) {
		if m.editGitTasks(func(book *gitTaskBook) error { return assignGitTask(book, tasks.assign, task) }) {
			tasks.open = false
		}
	}
	ui.ModalWith(c.Part("manage"), &tasks.open, uiText(title), ui.ModalSpec{Width: 540}, func() {
		if tasks.problem != "" {
			ui.Wrap(c.Part("problem"), tasks.problem).FillWidth().Color(m.theme.Danger)
		}
		names := tasks.book.Names
		if len(tasks.assign) > 0 {
			ui.Text(c, fmt.Sprintf(uiText("移动 %d 个文件"), len(tasks.assign))).Muted()
			if ui.Button(c.Part("unassigned"), uiText("移至未分组")).Ghost().Height(28).Clicked() {
				c.After(func() { setAssignment("") })
			}
		}
		ui.List(c.Part("lists"), &tasks.list, len(names), func(row ui.ListRow) {
			name := names[row.Index]
			row.Element.Height(34).Children(func() {
				if len(tasks.assign) != 0 {
					if ui.Button(row.C, name).Secondary().Height(30).FillWidth().Clicked() {
						c.After(func() { setAssignment(name) })
					}
					return
				}
				ui.Row(row.C).FillWidth().Items(ui.Center).Gap(5).Children(func() {
					ui.Text(row.C, name).Grow(1).MinWidth(0).Ellipsis()
					if ui.Button(row.C, uiText("移除列表")+" · "+name).Icon(closeIcon).IconOnly().Ghost().Size(26, 27).
						Tooltip(uiText("移除列表") + " · " + name).Clicked() {
						c.After(func() {
							m.editGitTasks(func(book *gitTaskBook) error {
								book.Names = slices.DeleteFunc(book.Names, func(item string) bool { return item == name })
								delete(book.Lines, name)
								for file, task := range book.Files {
									if task == name {
										delete(book.Files, file)
									}
								}
								return nil
							})
						})
					}
				})
			})
		}).FillWidth().Height(float32(min(len(names), 6) * 34)).Scrollbars().Label(uiText("任务列表"))
		ui.TextField(c.Part("new-name"), &tasks.name, uiText("任务列表名称"), uiText("输入任务列表名称")).FillWidth()
	}, func() {
		if ui.Button(c.Part("dismiss"), uiText("关闭")).Ghost().Clicked() {
			c.After(func() { tasks.open = false })
		}
		name := strings.TrimSpace(tasks.name.Text())
		if ui.Button(c.Part("create"), uiText("新建任务列表")).Disabled(name == "").Clicked() {
			c.After(func() {
				if m.editGitTasks(func(book *gitTaskBook) error {
					if len([]rune(name)) > 60 || strings.ContainsAny(name, "\r\n\x00") {
						return errors.New(uiText("任务列表名称最多 60 个字符，且不能换行"))
					}
					if slices.ContainsFunc(book.Names, func(existing string) bool { return strings.EqualFold(existing, name) }) {
						return errors.New(uiText("同名任务列表已存在"))
					}
					book.Names = append(book.Names, name)
					return assignGitTask(book, tasks.assign, name)
				}) {
					tasks.name.SetText("")
					if len(tasks.assign) != 0 {
						tasks.open = false
					}
				}
			})
		}
	})
}
