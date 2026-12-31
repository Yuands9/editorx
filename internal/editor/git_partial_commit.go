package editor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitTaskLines struct {
	Rows []string
}

type gitPartialRow struct {
	key              string
	text             string
	number, group    int
	header, selected bool
}
type gitPartialData struct {
	identity                   gitIdentity
	header, root, branch, path string
	rows                       []gitPartialRow
	hunks                      []gitPatchHunk
	version                    [32]byte
	missingNewline             bool
}
type gitPartialDialog struct {
	identity      gitIdentityForm
	runTest       bool
	open          bool
	read          *ui.EffectState[gitPartialData, int]
	data          gitPartialData
	list          ui.ListState
	preview       *gitPartialPreview
	previewRead   *ui.EffectState[gitPartialPreview, int]
	message       ui.Field
	task, problem string
	first, last   int
}

func readGitPartial(ctx context.Context, file string) (gitPartialData, error) {
	var d gitPartialData
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return d, err
	}
	status, err := readGitStatus(ctx, git, filepath.Dir(file))
	if err != nil {
		return d, err
	}
	path, err := filepath.Rel(status.root, file)
	if err != nil || !filepath.IsLocal(path) {
		return d, os.ErrInvalid
	}
	d.root, d.branch, d.path = status.root, status.branch, filepath.ToSlash(path)
	if status.operation != "" || status.hasConflicts() || !slices.ContainsFunc(status.changes, func(c gitChange) bool { return c.path == d.path && c.status == " M" }) {
		return d, errors.New(uiText("请选择已保存、已跟踪且未暂存的修改文件。"))
	}
	d.version, err = readGitCommitReviewVersion(ctx, git, gitCommitAttempt{root: d.root, paths: []string{d.path}})
	if err != nil {
		return d, err
	}
	patch, err := runGitCommand(ctx, git, d.root, "diff", "--no-color", "--no-renames", "--no-ext-diff", "--no-textconv", "--src-prefix=a/", "--dst-prefix=b/", "--unified=0", "--inter-hunk-context=0", "HEAD", "--", d.path)
	if err != nil {
		return d, err
	}
	d.identity = readGitIdentity(ctx, git, d.root)
	d.hunks = parseGitPatch(patch)
	if len(d.hunks) == 0 || strings.Contains(patch, "\nold mode ") {
		return d, errors.New(uiText("仅支持普通文本的内容变更"))
	}
	d.header, _, _ = strings.Cut(patch, "\n@@ ")
	d.header += "\n"
	for i, h := range d.hunks {
		line, body, _ := strings.Cut(strings.TrimPrefix(h.patch, d.header), "\n")
		// An unrelated partial commit can move HEAD and the old line numbers.
		// Match only unchanged hunks at the same working-tree location.
		groupKey := fmt.Sprintf("%d-%x", h.newLine, sha256.Sum256([]byte(body)))
		first := len(d.rows)
		d.rows = append(d.rows, gitPartialRow{text: line, group: i, header: true})
		oldLine, newLine := h.oldLine, h.newLine
		for value := range strings.SplitAfterSeq(body, "\n") {
			if value == "" {
				continue
			}
			if value[0] == '\\' {
				d.missingNewline = true
				d.rows[len(d.rows)-1].text += value
				continue
			}
			row := gitPartialRow{text: value, group: i, key: fmt.Sprintf("%s-%d", groupKey, len(d.rows)-first)}
			switch value[0] {
			case '-':
				row.number = oldLine
				oldLine++
			case '+':
				row.number = newLine
				newLine++
			default:
				return d, errors.New(uiText("无法解析差异行"))
			}
			d.rows = append(d.rows, row)
		}
		if oldLine-h.oldLine != h.oldCount || newLine-h.newLine != h.newCount {
			return gitPartialData{}, errors.New(uiText("无法解析差异行"))
		}
	}
	return d, nil
}

func (d *gitPartialDialog) loadTaskSelection(saved gitTaskLines) {
	wanted := make(map[string]bool, len(saved.Rows))
	for _, key := range saved.Rows {
		wanted[key] = true
	}
	matched := 0
	for i, row := range d.data.rows {
		d.data.rows[i].selected = !row.header && wanted[row.key]
		if d.data.rows[i].selected {
			matched++
		}
	}
	d.problem = ""
	if matched == 0 || matched != len(saved.Rows) {
		for i := range d.data.rows {
			d.data.rows[i].selected = false
		}
		d.problem = uiText("没有可用选区，或文件内容已变化。请重新选择。")
	}
}

// Git groups all deletions before all additions. Pair them by offset so
// an unchanged line stays between the replacements on either side of it.
func (d *gitPartialData) selectedPatch() string {
	var patch strings.Builder
	shift := 0
	for i := 0; i < len(d.rows); {
		h := d.hunks[d.rows[i].group]
		i++
		var body strings.Builder
		delta := 0
		changed := false
		for _, row := range d.rows[i : i+h.oldCount+h.newCount] {
			if !row.selected {
				continue
			}
			changed = true
			if row.text[0] == '-' {
				delta--
			} else {
				delta++
			}
		}
		left := h.oldCount + delta
		for offset := 0; offset < max(h.oldCount, h.newCount); offset++ {
			if offset < h.oldCount {
				old := d.rows[i+offset]
				if old.selected {
					body.WriteString(old.text)
				} else {
					left--
					// An unterminated old EOF cannot be context before
					// an insertion. Keep its text and add only the separator.
					if line, _, missing := strings.Cut(old.text[1:], "\n\\ "); missing && left > 0 {
						body.WriteString(old.text)
						body.WriteByte('+')
						body.WriteString(line)
						if offset < h.newCount && strings.HasSuffix(d.rows[i+h.oldCount+offset].text, "\r\n") {
							body.WriteByte('\r')
						}
						body.WriteByte('\n')
					} else {
						body.WriteByte(' ')
						body.WriteString(old.text[1:])
					}
				}
			}
			if offset < h.newCount {
				added := d.rows[i+h.oldCount+offset]
				if added.selected {
					left--
					if line, _, missing := strings.Cut(added.text, "\n\\ "); missing && left > 0 {
						body.WriteString(line)
						// The selected last line now precedes an unselected old line.
						// Preserve the separator from the replaced line in the index.
						if offset < h.oldCount && strings.HasSuffix(d.rows[i+offset].text, "\r\n") {
							body.WriteByte('\r')
						}
						body.WriteByte('\n')
					} else {
						body.WriteString(added.text)
					}
				}
			}
		}
		i += h.oldCount + h.newCount
		if !changed {
			continue
		}
		if patch.Len() == 0 {
			patch.WriteString(d.header)
		}
		start := h.oldLine + shift
		if h.oldCount == 0 {
			start++
		}
		if h.oldCount+delta == 0 {
			start--
		}
		fmt.Fprintf(&patch, "@@ -%d,%d +%d,%d @@\n", h.oldLine, h.oldCount, start, h.oldCount+delta)
		patch.WriteString(body.String())
		shift += delta
	}
	return patch.String()
}

// The real index is locked by commitSelectedGitFiles. Commit against HEAD in a
// separate index so a staged file elsewhere in the repository cannot leak in.
func commitGitPartial(ctx context.Context, git, root, index, head, path, message, patch string) (bool, error) {
	current, err := runGitCommand(ctx, git, root, "diff", "--cached", "--name-only", "--", path)
	if err != nil {
		return false, err
	}
	if current != "" {
		return false, errors.New(uiText("请先取消此文件的暂存，再按行提交"))
	}
	isolated := index + ".lines"
	defer os.Remove(isolated)
	defer os.Remove(isolated + ".lock")
	env := []string{"GIT_INDEX_FILE=" + isolated}
	if err = stageGitPartial(ctx, git, root, env, strings.TrimSpace(head), patch); err != nil {
		return false, err
	}
	args := []string{"commit", "-m", strings.TrimSpace(message)}
	commit, commitErr := runCheckedGitCommit(ctx, git, root, strings.TrimSpace(head), "", env, env, args)
	if commit == "" {
		return false, commitErr
	}
	verify, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err = runGitCommandEnvironment(verify, git, root, "", 4<<20, []string{"GIT_INDEX_FILE=" + index}, "reset", "-q", "--no-refresh", commit, "--", path)
	if err != nil {
		return true, fmt.Errorf("%s: %w", uiText("提交已完成，但暂存区同步失败，请刷新后检查"), err)
	}
	return true, commitErr
}

func gitCommitHead(ctx context.Context, git, root string) (string, error) {
	head, err := runGitCommand(ctx, git, root, "rev-parse", "--verify", "--quiet", "HEAD")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil
	}
	return strings.TrimSpace(head), err
}

// Return an object ID only for a verified commit, even if a post-commit
// hook failed. Callers must never synchronize the index to a later HEAD.
func runCheckedGitCommit(ctx context.Context, git, root, head, input string, env, expected []string, args []string) (string, error) {
	tree, err := runGitCommandEnvironment(ctx, git, root, "", 4<<20, expected, "write-tree")
	if err != nil {
		return "", err
	}
	tree = strings.TrimSpace(tree)
	parents := head
	if slices.Contains(args, "--amend") {
		value, err := runGitCommand(ctx, git, root, "show", "-s", "--format=%P", "--no-notes", head, "--")
		if err != nil {
			return "", err
		}
		parents = strings.TrimSpace(value)
	} else if !slices.Contains(args, "--only") {
		path, err := runGitCommand(ctx, git, root, "rev-parse", "--git-path", "MERGE_HEAD")
		if err != nil {
			return "", err
		}
		mergeHead := gitMetadataPath(root, strings.TrimSpace(path))
		data, err := os.ReadFile(mergeHead)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if len(data) != 0 {
			heads := strings.Fields(string(data))
			mode, err := os.ReadFile(filepath.Join(filepath.Dir(mergeHead), "MERGE_MODE"))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return "", err
			}
			if strings.TrimSpace(string(mode)) == "no-ff" {
				parents = strings.Join(append([]string{head}, heads...), " ")
			} else {
				// Git removes redundant parents unless MERGE_MODE requests --no-ff.
				independent, err := runGitCommand(ctx, git, root, append([]string{"merge-base", "--independent", "--", head}, heads...)...)
				if err != nil {
					return "", err
				}
				parents = strings.Join(strings.Fields(independent), " ")
			}
		}
	}
	// Git runs the editor after pre-commit and prepare-commit-msg. Keep all
	// project hooks and stop before creating the commit if its tree changed.
	env = append(env, "EDITORX_REVIEW_TREE="+tree,
		"GIT_EDITOR=if test \"$(git write-tree)\" != \"$EDITORX_REVIEW_TREE\"; then echo EDITORX_CHANGED_INDEX >&2; git diff --cached --name-only --no-renames \"$EDITORX_REVIEW_TREE\" -- | head -8 >&2; echo EDITORX_END >&2; exit 1; fi; :")
	args = append(args, "--edit", "--no-status", "--cleanup=whitespace")
	_, commitErr := runGitCommandEnvironment(ctx, git, root, input, 4<<20, env, args...)
	// A post-commit hook can time out after HEAD changed.
	verify, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	after, err := runGitCommand(verify, git, root, "show", "-s", "--format=%H %T %P", "--no-notes", "HEAD", "--")
	ids := strings.Fields(after)
	if commitErr != nil && (err != nil || len(ids) == 0 || ids[0] == head) {
		if _, files, changed := strings.Cut(commitErr.Error(), "EDITORX_CHANGED_INDEX\n"); changed {
			files, _, _ = strings.Cut(files, "EDITORX_END")
			return "", errors.New(strings.TrimSpace(uiText("提交钩子改变了所选内容，已停止提交。请检查下列文件并重新审阅。") + "\n" + strings.TrimSpace(files)))
		}
		return "", commitErr
	}
	if err != nil || len(ids) < 2 || ids[1] != tree || strings.Join(ids[2:], " ") != parents {
		return "", errors.New(uiText("提交后无法核对所选内容，已保留原暂存区并停止推送，请检查最新提交。"))
	}
	return ids[0], commitErr
}

func (m *editorApp) openGitPartial(file string, first, last int) {
	d := &gitPartialDialog{open: true, first: first, last: last}
	d.read = ui.NewEffect[gitPartialData, int](func(ctx context.Context) (gitPartialData, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		return readGitPartial(ctx, file)
	})
	m.gitActivity.partial = d
}

func (m *editorApp) gitPartialView(c ui.C) {
	d := m.gitActivity.partial
	if d == nil {
		return
	}
	data := &d.data
	git := &m.tools.git
	if d.read != nil {
		ui.Effect(c.Part("load"), d.read, 0)
		if result, err, done := d.read.Take(); done {
			d.read = nil
			if err != nil {
				d.problem = err.Error()
			} else {
				d.data = result
				d.identity.set(data.identity)
				if !editorPathsEqual(git.snapshot.root, data.root) && git.canChangeRepository() {
					m.setGitDirectory(data.root)
					m.startGit(gitRefresh, "", nil)
				}
				if editorPathsEqual(git.snapshot.root, data.root) {
					d.message.SetText(git.commit.Text())
				}
				for i, row := range data.rows {
					if row.header || d.first == 0 {
						continue
					}
					h := data.hunks[row.group]
					n := row.number
					if row.text[0] == '-' {
						offset := row.number - h.oldLine
						if offset >= h.newCount {
							continue
						}
						n = h.newLine + offset
					}
					data.rows[i].selected = n >= d.first && n <= d.last
				}
				if d.task != "" {
					d.loadTaskSelection(git.tasks.book.Lines[d.task][data.path])
				}
			}
		}
	}
	closeDialog := func() { m.gitActivity.partial = nil }
	count, replacements, deletions := 0, 0, 0
	for i, row := range data.rows {
		if row.selected {
			count++
			h := data.hunks[row.group]
			if row.text[0] == '-' {
				deletions++
				if row.number-h.oldLine < h.newCount && data.rows[i+h.oldCount].selected {
					replacements++
				}
			}
		}
	}
	if d.previewRead != nil {
		ui.Effect(c.Part("read-preview"), d.previewRead, 0)
		if preview, err, done := d.previewRead.Take(); done {
			d.previewRead = nil
			if err != nil {
				d.problem = err.Error()
			} else {
				d.preview = &preview
			}
		}
	}
	if ui.ModalWith(c, &d.open, uiText("按行提交"), ui.ModalSpec{Width: min(860, c.Bounds().Width-24), Height: min(630, c.Bounds().Height-24)}, func() {
		ui.Column(c).Fill().Gap(6).Children(func() {
			if d.read != nil {
				ui.Text(c, uiText("正在读取 Git…"))
				return
			}
			if d.problem != "" {
				ui.Wrap(c, d.problem).Color(m.theme.Danger).FillWidth()
			}
			if data.root == "" {
				return
			}
			ui.Text(c, data.branch+" · "+data.path).Bold().FillWidth().Ellipsis()
			if d.previewRead != nil {
				ui.Text(c, uiText("正在生成提交预览…")).Muted()
				return
			}
			if d.preview != nil {
				m.gitPartialPreviewBody(c.Part("preview"), d)
				ui.Text(c, strings.TrimSpace(d.message.Text())).FillWidth().Ellipsis()
				return
			}
			ui.Row(c.Part("task")).FillWidth().Gap(5).Items(ui.Center).Children(func() {
				label := gitPartialCount(replacements, count-deletions-replacements, deletions-replacements)
				ui.Text(c, label).Grow(1)
				if !editorPathsEqual(data.root, git.tasks.root) || len(git.tasks.book.Names) == 0 {
					return
				}
				ui.Select(c.Part("task-name"), &d.task, append([]string{""}, git.tasks.book.Names...), func(v string) string {
					if v == "" {
						return uiText("任务列表")
					}
					return v
				}).Width(170)
				if ui.Button(c.Part("save"), uiText("保存选区到任务")).Ghost().Disabled(d.task == "").Clicked() {
					c.After(func() {
						var pick gitTaskLines
						for _, row := range data.rows {
							if row.selected {
								pick.Rows = append(pick.Rows, row.key)
							}
						}
						if !m.editGitTasks(func(book *gitTaskBook) error {
							if !slices.Contains(book.Names, d.task) {
								return errors.New(uiText("任务列表已变化，请重新选择"))
							}
							if book.Lines == nil {
								book.Lines = make(map[string]map[string]gitTaskLines)
							}
							if book.Lines[d.task] == nil {
								book.Lines[d.task] = make(map[string]gitTaskLines)
							}
							if len(pick.Rows) == 0 {
								delete(book.Lines[d.task], data.path)
							} else {
								book.Lines[d.task][data.path] = pick
							}
							return nil
						}) {
							d.problem = git.tasks.problem
						} else {
							d.problem = ""
							m.notifyGitResult(uiText("已保存任务选区"), "")
						}
					})
				}
				if ui.Button(c.Part("load-task"), uiText("读取任务选区")).Ghost().Disabled(d.task == "").Clicked() {
					d.loadTaskSelection(git.tasks.book.Lines[d.task][data.path])
				}
			})
			if data.missingNewline {
				ui.Text(c, uiText("末行无换行。后面还有内容时将自动补换行，请核对预览。")).Muted().FillWidth().Ellipsis()
			}
			ui.List(c.Part("lines"), &d.list, len(data.rows), func(row ui.ListRow) {
				item := &data.rows[row.Index]
				row.Element.Height(29).Children(func() {
					ui.Row(row.C).Fill().Gap(7).Items(ui.Center).Children(func() {
						checked := item.selected
						if item.header {
							checked = true
							for j := row.Index + 1; j < len(data.rows) && !data.rows[j].header; j++ {
								if !data.rows[j].selected {
									checked = false
									break
								}
							}
						}
						if ui.Checkbox(row.C.Part("select"), &checked, "").Label(fmt.Sprintf(uiText("选择差异行 %d"), row.Index+1)).Changed() {
							if item.header {
								for j := row.Index + 1; j < len(data.rows) && !data.rows[j].header; j++ {
									data.rows[j].selected = checked
								}
							} else {
								item.selected = checked
							}
						}
						line := strings.TrimRight(item.text, "\r\n")
						if value, _, missing := strings.Cut(line, "\n\\ "); missing {
							line = value + "  ·  " + uiText("末行无换行")
						}
						if !item.header {
							ui.Text(row.C, fmt.Sprint(item.number)).Width(48).Muted()
						}
						text := ui.Text(row.C, line).Grow(1).MinWidth(0).Ellipsis().Hit(ui.ID(row.C.Part("hint")), line).Tooltip(line)
						if item.header {
							text.Bold()
						} else if item.text[0] == '+' {
							text.Color(m.theme.Success)
						} else {
							text.Color(m.theme.Danger)
						}
					})
				})
			}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
			d.identity.view(c.Part("identity"))
			if test := m.gitActivity.preferences.Checks.Test; test != "" {
				ui.Checkbox(c.Part("run-test"), &d.runTest, uiText("信任当前项目并运行")+" "+test)
			}
			ui.TextField(c.Part("message"), &d.message, uiText("提交说明"), uiText("提交说明")).FillWidth()
		})
	}, func() {
		if d.preview != nil || d.previewRead != nil {
			if ui.Button(c.Part("back"), uiText("返回选行")).Outline().Clicked() {
				d.preview, d.previewRead = nil, nil
			}
		} else if ui.Button(c.Part("preview"), uiText("预览提交结果")).Outline().Disabled(count == 0).Clicked() {
			d.startPreview()
		}
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			c.After(closeDialog)
		}
		ready := d.previewRead == nil && count > 0 && strings.TrimSpace(d.message.Text()) != "" && git.request == nil && editorPathsEqual(data.root, git.snapshot.root) && data.branch == git.snapshot.branch
		if ui.Button(c.Part("submit"), uiText("提交所选行")).Disabled(!ready || !d.identity.ready() || m.gitActivity.preferences.Checks.Test != "" && !d.runTest).Clicked() {
			c.After(func() {
				attempt := &gitCommitAttempt{action: gitCommitSelected, directory: git.directory, root: data.root, branch: data.branch, paths: []string{data.path}, message: strings.TrimSpace(d.message.Text()), reviewedVersion: &data.version, partial: data.selectedPatch()}
				attempt.identity = d.identity.value()
				attempt.lines = d
				if d.runTest {
					attempt.test = m.gitActivity.preferences.Checks.Test
				}
				m.startGitCommit(attempt, false)
				if git.commitAttempt == attempt {
					closeDialog()
				} else {
					d.problem = git.commitProblem
				}
			})
		}
	}) {
		closeDialog()
	}
}
