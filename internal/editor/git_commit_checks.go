package editor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/ui"
)

type gitCommitChecks struct {
	Format, Imports, TODO, ShortSubject bool
	Template, Prefix, Test              string
}
type gitChecksDialog struct {
	open             bool
	options          gitCommitChecks
	template, prefix ui.Field
	problem          string
}
type gitIdentity struct {
	name, email string
}

type gitIdentityForm struct {
	needed      bool
	name, email ui.Field
}

func (f *gitIdentityForm) set(id gitIdentity) {
	f.needed = id.name == "" || id.email == ""
	f.name.SetText(id.name)
	f.email.SetText(id.email)
}
func (f *gitIdentityForm) value() *gitIdentity {
	if !f.needed {
		return nil
	}
	return &gitIdentity{name: strings.TrimSpace(f.name.Text()), email: strings.TrimSpace(f.email.Text())}
}
func (f *gitIdentityForm) ready() bool {
	return !f.needed || strings.TrimSpace(f.name.Text()) != "" && strings.Contains(f.email.Text(), "@")
}
func (f *gitIdentityForm) view(c ui.C) {
	if !f.needed {
		return
	}
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		ui.Text(c, uiText("提交时保存到当前仓库")).Muted()
		ui.TextField(c.Part("name"), &f.name, uiText("提交姓名"), uiText("提交姓名")).Grow(1)
		ui.TextField(c.Part("email"), &f.email, uiText("提交邮箱"), uiText("提交邮箱")).Grow(1)
	})
}

func (m *editorApp) openGitChecks() {
	d := &gitChecksDialog{open: true, options: m.gitActivity.preferences.Checks}
	d.template.SetText(d.options.Template)
	d.prefix.SetText(d.options.Prefix)
	m.gitActivity.checks = d
}
func (m *editorApp) gitChecksView(c ui.C) {
	d := m.gitActivity.checks
	if d == nil {
		return
	}
	p := &d.options
	closeDialog := func() { m.gitActivity.checks = nil }
	if ui.ModalWith(c, &d.open, uiText("提交前检查"), ui.ModalSpec{Width: min(540, c.Bounds().Width-24)}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.TextField(c.Part("template"), &d.template, uiText("提交说明模板"), uiText("提交说明模板，可用 {branch}")).FillWidth()
			ui.TextField(c.Part("prefix"), &d.prefix, uiText("标题必需前缀"), uiText("标题必需前缀，可用 {branch}")).FillWidth()
			ui.Checkbox(c.Part("subject"), &p.ShortSubject, uiText("标题最多 72 个字符"))
			ui.Checkbox(c.Part("todo"), &p.TODO, uiText("阻止新增 TODO 或 FIXME"))
			ui.Checkbox(c.Part("format"), &p.Format, uiText("格式化所选文件中的 JSON 和 Go（需要 gofmt）"))
			ui.Checkbox(c.Part("imports"), &p.Imports, uiText("整理所选 Java 文件的导入"))
			ui.Wrap(c, uiText("只在整文件提交时整理。写入前需确认，内容变动后重新审阅。")).Muted().FillWidth()
			ui.Select(c.Part("tests"), &p.Test, []string{"", "go test ./...", "cargo test", "python -m unittest discover", "npm test", "mvn test"}, func(v string) string {
				if v == "" {
					return uiText("不运行测试")
				}
				return v
			}).Label(uiText("提交前运行测试")).FillWidth()
			ui.Wrap(c, uiText("测试在当前仓库工作区运行，包含未提交的改动。请仅在信任的项目中确认运行。")).Muted().FillWidth()
			if d.problem != "" {
				ui.Wrap(c, d.problem).FillWidth().Color(m.theme.Danger)
			}
		})
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			c.After(closeDialog)
		}
		if ui.Button(c.Part("save"), uiText("保存")).Clicked() {
			c.After(func() {
				p.Template = d.template.Text()
				p.Prefix = d.prefix.Text()
				options := m.gitActivity.preferences
				options.Checks = *p
				if err := m.saveGitPreferences(options); err != nil {
					d.problem = err.Error()
					return
				}
				closeDialog()
			})
		}
	}) {
		closeDialog()
	}
}

func readGitIdentity(ctx context.Context, git, root string) gitIdentity {
	output, _ := runGitCommand(ctx, git, root, "config", "--get-regexp", "^user\\.(name|email)$")
	var id gitIdentity
	for line := range strings.SplitSeq(output, "\n") {
		key, value, _ := strings.Cut(line, " ")
		if key == "user.name" {
			id.name = strings.TrimSpace(value)
		}
		if key == "user.email" {
			id.email = strings.TrimSpace(value)
		}
	}
	return id
}
func (id gitIdentity) save(ctx context.Context, git, root string) error {
	if id.name == "" || !strings.Contains(id.email, "@") || strings.ContainsAny(id.name+id.email, "\n\r<>") {
		return errors.New(uiText("请填写有效的提交姓名和邮箱"))
	}
	if _, err := runGitCommand(ctx, git, root, "config", "--local", "user.name", id.name); err != nil {
		return err
	}
	_, err := runGitCommand(ctx, git, root, "config", "--local", "user.email", id.email)
	return err
}

func (rules gitCommitChecks) messageError(message, branch string) error {
	subject, _, _ := strings.Cut(strings.TrimSpace(message), "\n")
	if rules.ShortSubject && utf8.RuneCountInString(subject) > 72 {
		return errors.New(uiText("标题最多 72 个字符"))
	}
	prefix := strings.ReplaceAll(rules.Prefix, "{branch}", branch)
	if !strings.HasPrefix(subject, prefix) {
		return fmt.Errorf(uiText("提交标题需要以前缀「%s」开头"), prefix)
	}
	return nil
}

func checkGitTODO(ctx context.Context, git string, a gitCommitAttempt) error {
	patch := a.partial
	if patch == "" {
		args := []string{"diff", "--unified=0", "--no-color", "--no-ext-diff", "--no-textconv"}
		staged := a.action == gitCommit || a.action == gitAmend
		if !staged && len(a.paths) == 0 {
			return nil
		}
		if staged {
			args = append(args, "--cached")
		} else {
			if _, err := gitBranchCommit(ctx, git, a.root, "HEAD"); err == nil {
				args = append(args, "HEAD")
			} else {
				// An initial commit can already have staged files. Inspect the
				// selected working files, including those missing from the index.
				for _, path := range a.paths {
					if !filepath.IsLocal(path) {
						return os.ErrInvalid
					}
					file := filepath.Join(a.root, path)
					info, err := os.Lstat(file)
					if os.IsNotExist(err) {
						continue
					}
					if err != nil {
						return err
					}
					if err = checkGitTODOFile(file, info); err != nil {
						return err
					}
				}
				return nil
			}
		}
		var err error
		patch, err = runGitCommand(ctx, git, a.root, append(append(args, "--"), a.paths...)...)
		if err != nil {
			return err
		}
		if !staged {
			others, err := runGitCommand(ctx, git, a.root, append([]string{"ls-files", "--others", "--exclude-standard", "-z", "--"}, a.paths...)...)
			if err != nil {
				return err
			}
			for path := range strings.SplitSeq(others, "\x00") {
				if path == "" {
					continue
				}
				file := filepath.Join(a.root, path)
				info, err := os.Lstat(file)
				if err != nil {
					return err
				}
				if err = checkGitTODOFile(file, info); err != nil {
					return err
				}
			}
		}
	}
	inHunk := false
	for line := range strings.SplitSeq(patch, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			inHunk = false
		} else if strings.HasPrefix(line, "@@ ") {
			inHunk = true
		} else if inHunk && strings.HasPrefix(line, "+") && (strings.Contains(line, "TODO") || strings.Contains(line, "FIXME")) {
			return errors.New(uiText("新增内容包含 TODO 或 FIXME"))
		}
	}
	return nil
}

func checkGitTODOFile(file string, info os.FileInfo) error {
	if !info.Mode().IsRegular() {
		return nil
	}
	if info.Size() > localHistoryFileSizeLimit {
		return errors.New(uiText("Git 输出过大，请缩小项目范围"))
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if !bytes.ContainsRune(data, 0) && (bytes.Contains(data, []byte("TODO")) || bytes.Contains(data, []byte("FIXME"))) {
		return fmt.Errorf("%s · %s", filepath.Base(file), uiText("新增内容包含 TODO 或 FIXME"))
	}
	return nil
}

func gitCommitTest(ctx context.Context, root, command string) error {
	switch command {
	case "go test ./...", "cargo test", "python -m unittest discover", "npm test", "mvn test":
	default:
		return os.ErrInvalid
	}
	args := strings.Fields(command)
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = root
	cmd.WaitDelay = 2 * time.Second
	configureBackgroundCommand(cmd)
	output := aiCLICapture{limit: 8192}
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := runEditorTool(cmd); err != nil {
		detail := []rune(strings.TrimSpace(output.String()))
		if len(detail) > 400 {
			detail = detail[len(detail)-400:]
		}
		return fmt.Errorf("%s: %w\n%s", command, err, string(detail))
	}
	return nil
}

func prepareGitSources(ctx context.Context, rules gitCommitChecks, a gitCommitAttempt) (int, error) {
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return 0, err
	}
	version, err := readGitCommitReviewVersion(ctx, git, a)
	if err != nil {
		return 0, err
	}
	if a.reviewedVersion == nil || *a.reviewedVersion != version {
		return 0, errors.New(uiText("提交内容已变化，请重新审阅。"))
	}
	changed := 0
	for _, path := range a.paths {
		ext := strings.ToLower(filepath.Ext(path))
		if !((ext == ".go" || ext == ".json") && rules.Format || ext == ".java" && rules.Imports) {
			continue
		}
		file := filepath.Join(a.root, path)
		info, err := os.Lstat(file)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return changed, err
		}
		if !info.Mode().IsRegular() || info.Size() > localHistoryFileSizeLimit {
			continue
		}
		original, err := os.ReadFile(file)
		if err != nil {
			return changed, err
		}
		if !utf8.Valid(original) || bytes.ContainsRune(original, 0) {
			continue
		}
		value := strings.ReplaceAll(string(original), "\r\n", "\n")
		var buf bytes.Buffer
		switch ext {
		case ".java":
			start, end, replacement, status := organizedJavaImports(value)
			if end == 0 && status != "" {
				return changed, errors.New(status)
			}
			value = value[:start] + replacement + value[end:]
		case ".json":
			if err = json.Indent(&buf, []byte(value), "", "  "); err != nil {
				return changed, fmt.Errorf("%s: %w", path, err)
			}
			value = buf.String()
		case ".go":
			cmd := exec.CommandContext(ctx, toolName("gofmt.exe"))
			cmd.Dir = a.root
			cmd.Stdin = strings.NewReader(value)
			cmd.Stdout = &buf
			configureBackgroundCommand(cmd)
			if err = runEditorTool(cmd); err != nil {
				return changed, fmt.Errorf("%s: %w", path, err)
			}
			value = buf.String()
		}
		if bytes.Contains(original, []byte("\r\n")) {
			value = strings.ReplaceAll(value, "\n", "\r\n")
		}
		if value == string(original) {
			continue
		}
		disk, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(original, disk) {
			return changed, errors.New(uiText("提交内容已变化，请重新审阅。"))
		}
		if err = writeFile(file, []byte(value)); err != nil {
			return changed, err
		}
		changed++
	}
	return changed, nil
}
