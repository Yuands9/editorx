package editor

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitRebaseStep struct {
	hash, subject, body, message string
	squash, drop                 bool
}

type gitInteractivePlan struct {
	branch, head, base string
	steps              []gitRebaseStep
}

type gitInteractiveDialog struct {
	open, working        bool
	root, start, problem string
	plan                 gitInteractivePlan
	steps                []gitRebaseStep
	editHash             string
	message              ui.Field
	list                 ui.ListState
	read                 *ui.EffectState[gitInteractivePlan, int]
}

func readGitInteractivePlan(ctx context.Context, git, root, start string) (gitInteractivePlan, error) {
	var plan gitInteractivePlan
	if _, err := hex.DecodeString(start); err != nil || len(start) != 40 && len(start) != 64 {
		return plan, errors.New(uiText("请重新选择要操作的提交"))
	}
	status, head, err := gitReplayHead(ctx, git, root)
	if err != nil {
		return plan, err
	}
	parents, err := runGitCommand(ctx, git, root, "rev-list", "--parents", "-n", "1", start, "--")
	if err != nil {
		return plan, err
	}
	fields := strings.Fields(parents)
	if len(fields) != 2 || fields[0] != start {
		return plan, errors.New(uiText("请选择当前分支上具有一个父提交的提交"))
	}
	base := fields[1]
	rangeRef := base + ".." + head
	rows, err := runGitCommand(ctx, git, root, "log", "--reverse", "--max-count="+strconv.Itoa(gitLogPageSize+1),
		"--format=%H%x00%P%x00%s%x00%B%x00", rangeRef, "--")
	if err != nil {
		return plan, err
	}
	rowsByField := strings.Split(rows, "\x00")
	if len(rowsByField)/4 > gitLogPageSize {
		return plan, fmt.Errorf(uiText("请一次整理不超过 %d 条提交"), gitLogPageSize)
	}
	parent := base
	for i := 0; i+4 < len(rowsByField); i += 4 {
		hash := strings.TrimSpace(rowsByField[i])
		if rowsByField[i+1] != parent || len(plan.steps) == 0 && hash != start {
			return gitInteractivePlan{}, errors.New(uiText("请选择当前分支上连续且不含合并提交的一段历史"))
		}
		plan.steps = append(plan.steps, gitRebaseStep{hash: hash, subject: rowsByField[i+2], body: strings.TrimSpace(rowsByField[i+3])})
		parent = hash
	}
	if len(plan.steps) == 0 || parent != head {
		return gitInteractivePlan{}, errors.New(uiText("请选择当前分支上连续且不含合并提交的一段历史"))
	}
	unpublished, err := runGitCommand(ctx, git, root, "rev-list", "--count", rangeRef, "--not", "--remotes")
	if err != nil {
		return gitInteractivePlan{}, err
	}
	if strings.TrimSpace(unpublished) != strconv.Itoa(len(plan.steps)) {
		return gitInteractivePlan{}, errors.New(uiText("选中的范围包含已获取的远端分支上的提交"))
	}
	plan.branch, plan.head, plan.base = status.branch, head, base
	return plan, nil
}

func runGitInteractiveRebase(ctx context.Context, git, root, start string, values []string) error {
	if len(values) < 3 {
		return errors.New(uiText("请选择要操作的本地提交"))
	}
	plan, err := readGitInteractivePlan(ctx, git, root, start)
	if err != nil {
		return err
	}
	if values[0] != plan.branch || values[1] != plan.head || len(values)-2 != len(plan.steps) {
		return errors.New(uiText("当前分支或提交已变化，请重新审阅"))
	}
	instructions, err := gitInteractiveTodo(plan.steps, values[2:])
	if err != nil {
		return err
	}
	return runGitRebaseTodo(ctx, git, root, plan.base, instructions)
}

func runGitRebaseTodo(ctx context.Context, git, root, base, instructions string) error {
	// A commit hook or an external edit may have created ignored files since review.
	paths, err := gitReplayPaths(ctx, git, root, base, "HEAD")
	if err != nil {
		return err
	}
	if err := checkGitCheckoutPaths(ctx, git, root, paths); err != nil {
		return err
	}
	todo, err := os.CreateTemp("", "editorx-rebase-*.todo")
	if err != nil {
		return err
	}
	defer os.Remove(todo.Name())
	_, writeErr := todo.WriteString(instructions)
	if err := errors.Join(writeErr, todo.Close()); err != nil {
		return err
	}
	sequence, err := os.CreateTemp("", "editorx-sequence-*.sh")
	if err != nil {
		return err
	}
	defer os.Remove(sequence.Name())
	// Verify Git's actual todo matches the confirmed commit set.
	const script = `#!/bin/sh
awk 'NR == FNR { if ($1 == "pick" || $1 == "squash" || $1 == "drop" || $1 == "fixup") wanted[$2]++; next }
     $1 == "pick" { if (!($2 in wanted) || --wanted[$2] < 0) invalid = 1 }
     END { for (id in wanted) if (wanted[id] != 0) invalid = 1; exit invalid }' "$EDITORX_REBASE_TODO" "$1" &&
cat "$EDITORX_REBASE_TODO" > "$1"
`
	_, writeErr = sequence.WriteString(script)
	if err := errors.Join(writeErr, sequence.Close()); err != nil {
		return err
	}
	env := []string{"GIT_EDITOR=true", "EDITORX_REBASE_TODO=" + filepath.ToSlash(todo.Name()),
		"EDITORX_REBASE_SEQUENCE=" + filepath.ToSlash(sequence.Name()), `GIT_SEQUENCE_EDITOR=sh "$EDITORX_REBASE_SEQUENCE"`}
	args := []string{"-c", "rebase.updateRefs=false",
		"-c", "rebase.abbreviateCommands=false", "-c", "core.abbrev=no",
		"rebase", "--interactive", "--no-autostash", "--no-autosquash", "--no-rebase-merges", "--reapply-cherry-picks", "--reschedule-failed-exec", "--empty=keep"}
	if base == "" {
		args = append(args, "--root")
	} else {
		args = append(args, "--", base)
	}
	_, err = runGitCommandEnvironment(ctx, git, root, "", 4<<20, env, args...)
	return err
}

func gitInteractiveTodo(steps []gitRebaseStep, values []string) (string, error) {
	pending := make(map[string]gitRebaseStep, len(steps))
	for _, step := range steps {
		pending[step.hash] = step
	}
	var todo strings.Builder
	var messages []string
	var edited bool
	flushMessage := func() {
		if edited {
			// Embed each message line as a literal so Git can resume after conflicts.
			todo.WriteString("exec printf '%s\\n'")
			for line := range strings.SplitSeq(strings.Join(messages, "\n\n"), "\n") {
				todo.WriteString(" '" + strings.ReplaceAll(line, "'", "'\"'\"'") + "'")
			}
			todo.WriteString(" | git commit --amend --only --allow-empty --cleanup=verbatim --file=-\n")
		}
		messages, edited = messages[:0], false
	}
	for _, value := range values {
		command, message, hasMessage := strings.Cut(value, "\x00")
		action, hash, _ := strings.Cut(command, " ")
		step, exists := pending[hash]
		if !exists || (action != "pick" && action != "squash" && action != "drop") ||
			action == "squash" && len(messages) == 0 ||
			hasMessage && (action == "drop" || message == "" || strings.ContainsAny(message, "\x00\r")) {
			return "", errors.New(uiText("交互式变基计划已变化，请重新审阅"))
		}
		delete(pending, hash)
		if action == "pick" {
			flushMessage()
		}
		todo.WriteString(command + "\n")
		if action == "drop" {
			continue
		}
		if hasMessage {
			step.body, edited = message, true
		}
		messages = append(messages, step.body)
	}
	if len(messages) == 0 {
		return "", errors.New(uiText("至少保留一条提交"))
	}
	flushMessage()
	return todo.String(), nil
}

func (step gitRebaseStep) displaySubject() string {
	if step.message == "" {
		return step.subject
	}
	subject, _, _ := strings.Cut(step.message, "\n")
	return subject
}

func (s *gitInteractiveDialog) keepFirstCommitSeparate() {
	for i := range s.steps {
		if !s.steps[i].drop {
			s.steps[i].squash = false
			return
		}
	}
}

func (m *editorApp) openGitInteractiveRebase(root, start string) {
	if root == "" || !m.tools.git.canChangeRepository() {
		return
	}
	m.setGitDirectory(root)
	m.closeGitInlineDiff()
	git := &m.tools.git
	git.snapshot.root = root
	dialog := &gitInteractiveDialog{open: true, root: root, start: start}
	dialog.read = ui.NewEffect[gitInteractivePlan, int](func(ctx context.Context) (gitInteractivePlan, error) {
		ctx, cancel := context.WithTimeout(ctx, 22*time.Second)
		defer cancel()
		exe, err := exec.LookPath(toolName("git.exe"))
		if err != nil {
			return gitInteractivePlan{}, err
		}
		return readGitInteractivePlan(ctx, exe, root, start)
	})
	git.interactive = dialog
}

func (m *editorApp) showGitInteractiveRebase(c ui.C) {
	git := &m.tools.git
	s := git.interactive
	if s == nil {
		return
	}
	if s.read != nil {
		ui.Effect(c.Part("plan"), s.read, 0)
		if plan, err, done := s.read.Take(); done {
			s.read, s.plan = nil, plan
			if err != nil {
				s.problem = err.Error()
			} else {
				s.steps = slices.Clone(plan.steps)
			}
		}
	}
	busy := s.working || git.request != nil
	editIndex := slices.IndexFunc(s.steps, func(step gitRebaseStep) bool { return step.hash == s.editHash })
	remaining := 0
	for _, step := range s.steps {
		if !step.drop {
			remaining++
		}
	}
	title := "交互式变基"
	if editIndex >= 0 {
		title = "修改提交说明"
	}
	if ui.ModalWith(c, &s.open, uiText(title), ui.ModalSpec{Width: 700, NoClose: busy || editIndex >= 0}, func() {
		ui.Column(c).FillWidth().Gap(7).Children(func() {
			ui.Text(c, m.gitRepositoryLabel(s.root)+" · "+s.plan.branch).Bold().FillWidth().Ellipsis()
			if s.read != nil {
				ui.Text(c, uiText("正在读取 Git…")).Muted()
			}
			if s.problem != "" {
				ui.Wrap(c, s.problem).FillWidth().Color(m.theme.Danger)
			}
			if editIndex >= 0 {
				ui.Text(c, s.steps[editIndex].hash[:8]+" · "+s.steps[editIndex].subject).FillWidth().Ellipsis().Muted()
				ui.TextArea(c.Part("message"), &s.message, uiText("提交说明"), uiText("提交说明")).FillWidth().Height(150).AutoFocus()
				return
			}
			if len(s.steps) == 0 {
				return
			}
			ui.Wrap(c, uiText("按从旧到新的顺序重放提交。勾选后会把这一条合并到上一条，并合并两条提交说明。")).FillWidth().Muted()
			ui.List(c.Part("commits"), &s.list, len(s.steps), func(row ui.ListRow) {
				step := s.steps[row.Index]
				row.Element.FillWidth().Height(39).PadX(5).Gap(4).Items(ui.Center).Children(func() {
					ui.Text(row.C, step.hash[:min(8, len(step.hash))]).Muted().FontSize(11).Shrink(0)
					subject := ui.Text(row.C, step.displaySubject()).Grow(1).MinWidth(0).Ellipsis()
					if step.drop {
						subject.Muted()
						ui.Text(row.C, uiText("待丢弃")).Color(m.theme.Danger).FontSize(11).Shrink(0)
					}
					editLabel := uiText("修改提交说明…")
					if ui.Button(row.C.Part("edit"), editLabel).Label(editLabel+" · "+step.subject).Icon(modelEditIcon).IconOnly().Ghost().Size(26, 28).
						Disabled(busy || step.drop).Tooltip(editLabel).Clicked() {
						row.C.After(func() {
							s.editHash = step.hash
							message := step.body
							if step.message != "" {
								message = step.message
							}
							s.message.SetText(message)
						})
					}
					dropLabel, dropIcon := uiText("丢弃此提交"), aiDeleteIcon
					if step.drop {
						dropLabel, dropIcon = uiText("保留此提交"), refreshIcon
					}
					if ui.Button(row.C.Part("drop"), dropLabel).Label(dropLabel+" · "+step.subject).Icon(dropIcon).IconOnly().Ghost().Size(26, 28).
						Disabled(busy || !step.drop && remaining <= 1).Tooltip(dropLabel).Clicked() {
						row.C.After(func() {
							s.steps[row.Index].drop = !step.drop
							s.steps[row.Index].squash = false
							s.keepFirstCommitSeparate()
						})
					}
					for _, move := range []struct {
						label string
						delta int
					}{{"上移提交", -1}, {"下移提交", 1}} {
						dest := row.Index + move.delta
						icon := historyUpIcon
						if move.delta > 0 {
							icon = historyDownIcon
						}
						if ui.Button(row.C.Key(move.label), uiText(move.label)).Label(uiText(move.label)+" · "+step.subject).Icon(icon).IconOnly().Ghost().Size(26, 28).
							Tooltip(uiText(move.label)).Disabled(busy || dest < 0 || dest >= len(s.steps)).Clicked() {
							row.C.After(func() {
								s.steps[row.Index], s.steps[dest] = s.steps[dest], s.steps[row.Index]
								s.keepFirstCommitSeparate()
								s.list.ScrollIntoView(dest)
							})
						}
					}
					squash := step.squash
					label := uiText("合并到上一条")
					prior := slices.ContainsFunc(s.steps[:row.Index], func(step gitRebaseStep) bool { return !step.drop })
					if ui.Checkbox(row.C.Part("squash"), &squash, "").Label(label + " · " + step.subject).Disabled(busy || step.drop || !prior).Changed() {
						row.C.After(func() { s.steps[row.Index].squash = squash })
					}
					ui.Text(row.C, label).Muted().FontSize(12).Shrink(0)
				})
			}).FillWidth().Height(float32(min(len(s.steps), 6) * 39)).Scrollbars().Label(uiText("变基提交顺序"))
			if dropped := len(s.steps) - remaining; dropped > 0 {
				ui.Wrap(c, fmt.Sprintf(uiText("开始变基后将移除 %d 条待丢弃提交及其改动。"), dropped)).FillWidth().Color(m.theme.Danger)
			}
		})
	}, func() {
		if editIndex >= 0 {
			if ui.Button(c.Part("back"), uiText("取消")).Ghost().Clicked() {
				c.After(func() { s.editHash = "" })
			}
			message := strings.TrimSpace(strings.ReplaceAll(s.message.Text(), "\r\n", "\n"))
			if ui.Button(c.Part("save-message"), uiText("保存说明")).Disabled(message == "" || strings.ContainsAny(message, "\x00\r")).Clicked() {
				c.After(func() {
					if message == s.steps[editIndex].body {
						message = ""
					}
					s.steps[editIndex].message, s.editHash = message, ""
				})
			}
			return
		}
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Disabled(busy).Clicked() {
			c.After(func() { git.interactive = nil })
		}
		ready := !busy && remaining > 0 && !slices.Equal(s.steps, s.plan.steps)
		if ui.Button(c.Part("run"), uiText("开始变基")).Disabled(!ready).Clicked() {
			c.After(func() {
				values := []string{s.plan.branch, s.plan.head}
				for _, step := range s.steps {
					action := "pick"
					if step.drop {
						action = "drop"
					} else if step.squash {
						action = "squash"
					}
					value := action + " " + step.hash
					if step.message != "" && !step.drop {
						value += "\x00" + step.message
					}
					values = append(values, value)
				}
				s.problem = ""
				m.startGit(gitInteractiveRebase, s.start, values)
				s.working = git.request != nil
				if !s.working {
					s.problem = git.issue
				}
			})
		}
	}) || !s.open {
		git.interactive = nil
	}
}
