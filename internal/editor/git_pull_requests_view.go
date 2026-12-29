package editor

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type gitHostingDialog struct {
	open, confirm                          bool
	host, repo, section, problem, feedback string
	token, query, body                     ui.Field
	page                                   int
	pull                                   gitHostedPull
	data                                   gitHostingPage
	read                                   *ui.EffectState[gitHostingPage, int]
	send                                   *ui.EffectState[bool, int]
	list, lines                            ui.ListState
	file, line                             int
	rows                                   []gitReviewLine
	clone                                  *cloneProjectDialog
}

func (m *editorApp) openGitHosting(address string, clone *cloneProjectDialog) {
	d := &gitHostingDialog{open: true, host: gitHubHost, token: ui.Field{Secure: true}, page: 1, file: -1, line: -1, section: "repos", feedback: "comment", clone: clone}
	if clone != nil {
		m.workspaceToolbar.clone = nil
	} else {
		u, err := url.Parse(gitWebLink(address, "repo", "", ""))
		if err != nil || u.Host != gitHubHost && u.Host != gitCNBHost {
			return
		}
		d.host, d.repo, d.section = u.Host, strings.Trim(u.Path, "/"), "pulls"
		m.gitActivity.action = nil
	}
	m.gitActivity.hosting = d
}

func (d *gitHostingDialog) load(section string, page int) {
	d.section, d.page, d.problem = section, page, ""
	d.data, d.list, d.lines = gitHostingPage{}, ui.ListState{}, ui.ListState{}
	d.confirm, d.file, d.line, d.rows = false, -1, -1, nil
	d.query.SetText("")
	client := gitHostingClient{host: d.host, repo: d.repo, token: strings.TrimSpace(d.token.Text())}
	number := d.pull.Number.String()
	d.read = ui.NewEffect[gitHostingPage, int](func(ctx context.Context) (gitHostingPage, error) {
		return client.load(ctx, section, number, page)
	})
}

func (d *gitHostingDialog) selectFile(i int) {
	d.file, d.line, d.lines = i, -1, ui.ListState{}
	d.rows = gitHostedLines(d.data.files[i].Patch)
}
func (d *gitHostingDialog) update(c ui.C) {
	if d.read != nil {
		ui.Effect(c.Part("load"), d.read, 0)
		if data, err, done := d.read.Take(); done {
			d.read = nil
			if err != nil {
				d.problem = err.Error()
				return
			}
			d.data = data
			if len(data.files) > 0 {
				d.selectFile(0)
			}
		}
	}
	if d.send != nil {
		ui.Effect(c.Part("send"), d.send, 0)
		if _, err, done := d.send.Take(); done {
			d.send, d.confirm = nil, false
			if err != nil {
				d.problem = err.Error()
				return
			}
			d.body.SetText("")
			d.line, d.feedback = -1, "comment"
			d.load("reviews", 1)
		}
	}
}
func (d *gitHostingDialog) selectedLine() (string, gitReviewLine) {
	if d.file < 0 || d.line < 0 || d.file >= len(d.data.files) || d.line >= len(d.rows) {
		return "", gitReviewLine{}
	}
	return d.data.files[d.file].Filename, d.rows[d.line]
}
func gitFeedbackLabel(event string) string {
	switch event {
	case "approve":
		return uiText("批准")
	case "request_changes":
		return uiText("要求修改")
	}
	return uiText("评论")
}

func (m *editorApp) gitHostingView(c ui.C) {
	d := m.gitActivity.hosting
	if d == nil {
		return
	}
	d.update(c.Part("tasks"))
	closeDialog := func() {
		d.token = ui.Field{Secure: true}
		m.gitActivity.hosting = nil
		if d.clone != nil {
			m.workspaceToolbar.clone = d.clone
		}
	}
	busy := d.read != nil || d.send != nil
	title := uiText("审阅合并请求")
	if d.clone != nil {
		title = uiText("账号仓库")
	}
	spec := ui.ModalSpec{Width: min(1060, c.Bounds().Width-24), Height: min(710, c.Bounds().Height-24), NoClose: d.send != nil}
	if ui.ModalWith(c, &d.open, title, spec, func() {
		ui.Column(c).Fill().Gap(7).Children(func() {
			if d.confirm {
				ui.Text(c, d.host+" / "+d.repo+" #"+d.pull.Number.String()).Bold().FillWidth().Ellipsis()
				ui.Text(c, d.pull.Title+" · "+d.pull.Head.SHA).Muted().FillWidth().Ellipsis()
				if file, line := d.selectedLine(); file != "" {
					ui.Text(c, fmt.Sprintf("%s · %s %d", file, line.side, line.number)).FillWidth().Ellipsis()
					ui.Wrap(c, line.text).FillWidth()
				}
				ui.Text(c, gitFeedbackLabel(d.feedback)).Bold()
				ui.Scroll(c.Part("preview")).FillWidth().Grow(1).MinHeight(0).Scrollbars().Children(func() { ui.Wrap(c, d.body.Text()).FillWidth() })
				return
			}
			ui.Row(c.Part("access")).FillWidth().Items(ui.Center).Gap(7).Children(func() {
				if d.clone != nil {
					if ui.Select(c.Part("host"), &d.host, []string{gitHubHost, gitCNBHost}, func(v string) string { return v }).Width(155).Disabled(busy).Changed() {
						d.token = ui.Field{Secure: true}
						d.data, d.problem, d.page = gitHostingPage{}, "", 1
					}
				} else {
					ui.Text(c, d.host+" / "+d.repo).Bold().Grow(1).MinWidth(0).Ellipsis()
				}
				ui.TextField(c.Part("token"), &d.token, uiText("访问令牌"), uiText("访问令牌，仅在当前窗口使用")).Grow(1).MinWidth(100).Disabled(busy)
				if ui.Button(c.Part("refresh"), uiText("读取列表")).Outline().Disabled(busy).Clicked() {
					c.After(func() { d.load(d.section, 1) })
				}
			})
			if d.problem != "" {
				ui.Wrap(c, d.problem).FillWidth().Color(m.theme.Danger)
			}
			if d.repo != "" && d.section != "pulls" {
				ui.Row(c.Part("nav")).FillWidth().Items(ui.Center).Gap(6).Children(func() {
					if ui.Button(c.Part("back"), uiText("返回合并请求")).Ghost().Height(28).Disabled(busy).Clicked() {
						c.After(func() { d.load("pulls", 1) })
					}
					ui.Text(c, "#"+d.pull.Number.String()+" "+d.pull.Title).Grow(1).MinWidth(0).Ellipsis()
					for _, target := range []struct{ key, label string }{{"files", "变更文件"}, {"reviews", "审阅意见"}, {"comments", "讨论"}} {
						if ui.Button(c.Key(target.key), uiText(target.label)).Outline().Height(28).Disabled(busy || d.section == target.key).Clicked() {
							c.After(func() { d.load(target.key, 1) })
						}
					}
				})
			}
			if busy {
				ui.Text(c, uiText("正在读取…")).Muted()
				return
			}
			if d.section == "files" {
				m.gitHostedFiles(c.Part("changes"), d)
			} else {
				m.gitHostingList(c.Part("list"), d, closeDialog)
			}
		})
	}, func() {
		if d.confirm {
			if ui.Button(c.Part("cancel"), uiText("返回审阅")).Ghost().Disabled(busy).Clicked() {
				d.confirm = false
			}
			if ui.Button(c.Part("send-review"), uiText("确认发送审阅意见")).Disabled(busy).Clicked() {
				client := gitHostingClient{host: d.host, repo: d.repo, token: strings.TrimSpace(d.token.Text())}
				pull, event, body := d.pull, d.feedback, strings.TrimSpace(d.body.Text())
				file, line := d.selectedLine()
				d.send = ui.NewEffect[bool, int](func(ctx context.Context) (bool, error) {
					err := client.submit(ctx, pull, event, body, file, line)
					return err == nil, err
				})
			}
			return
		}
		size := len(d.data.files) + len(d.data.pulls) + len(d.data.repos) + len(d.data.reviews) + len(d.data.comments)
		if !(d.host == gitCNBHost && d.section == "files") && (size >= gitHostingPageSize || d.page > 1) {
			if ui.Button(c.Part("prev"), uiText("上一页")).Ghost().Disabled(busy || d.page == 1).Clicked() {
				c.After(func() { d.load(d.section, d.page-1) })
			}
			ui.Text(c, strconv.Itoa(d.page)).Muted()
			if ui.Button(c.Part("next"), uiText("下一页")).Ghost().Disabled(busy || size < gitHostingPageSize).Clicked() {
				c.After(func() { d.load(d.section, d.page+1) })
			}
		}
		if ui.Button(c.Part("close"), uiText("关闭")).Ghost().Clicked() {
			c.After(closeDialog)
		}
		if d.repo != "" && d.section != "pulls" {
			if ui.Button(c.Part("web"), uiText("在远端查看")).Ghost().Clicked() {
				address := "https://" + d.host + "/" + d.repo
				if d.host == gitHubHost {
					address += "/pull/"
				} else {
					address += "/-/pulls/"
				}
				c.After(func() { _ = app.OpenURL(address + d.pull.Number.String()) })
			}
			if d.section == "files" && ui.Button(c.Part("review"), uiText("预览审阅意见")).Disabled(busy || strings.TrimSpace(d.token.Text()) == "" || strings.TrimSpace(d.body.Text()) == "").Clicked() {
				d.confirm = true
			}
		}
	}) {
		closeDialog()
	}
}

func (m *editorApp) gitHostingList(c ui.C, d *gitHostingDialog, closeDialog func()) {
	ui.TextField(c.Part("query"), &d.query, uiText("筛选当前页"), uiText("筛选当前页")).Height(30).FillWidth()
	var labels []string
	for _, item := range d.data.repos {
		name := item.FullName
		if d.host == gitCNBHost {
			name = item.Path
		}
		labels = append(labels, name)
	}
	for _, item := range d.data.pulls {
		labels = append(labels, "#"+item.Number.String()+"   "+item.Title+"   ·   "+item.Head.Ref+" → "+item.Base.Ref)
	}
	for _, item := range d.data.comments {
		author := item.User.Login
		if author == "" {
			author = item.Author.Username
		}
		label := author + "   " + item.Body
		if item.Path != "" {
			label = fmt.Sprintf("%s:%d   %s", item.Path, max(item.Line, item.EndLine), label)
		}
		labels = append(labels, label)
	}
	for _, item := range d.data.reviews {
		author := item.User.Login
		if author == "" {
			author = item.Author.Username
		}
		labels = append(labels, item.State+"   "+author+"   "+item.Body)
	}
	var rows []int
	filter := strings.ToLower(strings.TrimSpace(d.query.Text()))
	for i, label := range labels {
		if strings.Contains(strings.ToLower(label), filter) {
			rows = append(rows, i)
		}
	}
	if len(rows) == 0 {
		ui.Text(c, uiText("暂无记录")).Muted()
	}
	ui.List(c.Part("items"), &d.list, len(rows), func(r ui.ListRow) {
		i := rows[r.Index]
		label := labels[i]
		r.Element.Height(38).Children(func() {
			if d.section == "comments" || d.section == "reviews" {
				ui.Text(r.C, strings.ReplaceAll(label, "\n", " ")).FillWidth().Ellipsis().Hit(ui.ID(r.C.Part("hint")), label).Tooltip(label)
				return
			}
			if ui.Button(r.C.Part("choose"), label).Ghost().FillWidth().Height(34).Ellipsis().Tooltip(label).Clicked() {
				r.C.After(func() {
					if d.clone != nil {
						d.clone.location.SetText("https://" + d.host + "/" + label + ".git")
						d.clone.name.SetText(path.Base(label))
						closeDialog()
						return
					}
					d.pull = d.data.pulls[i]
					d.body.SetText("")
					d.feedback = "comment"
					d.load("files", 1)
				})
			}
		})
	}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
}

func (m *editorApp) gitHostedFiles(c ui.C, d *gitHostingDialog) {
	ui.Row(c.Part("body")).FillWidth().Grow(1).MinHeight(0).Gap(8).Children(func() {
		ui.List(c.Part("files"), &d.list, len(d.data.files), func(row ui.ListRow) {
			f := d.data.files[row.Index]
			row.Element.Height(32).Children(func() {
				item := ui.Button(row.C, fmt.Sprintf("+%d −%d  %s", f.Additions, f.Deletions, f.Filename)).Ghost().FillWidth().Height(30).Ellipsis().Tooltip(f.Filename)
				if d.file == row.Index {
					item.Secondary()
				}
				if item.Clicked() {
					row.C.After(func() { d.selectFile(row.Index) })
				}
			})
		}).Width(min(275, c.Bounds().Width*.29)).FillHeight().Scrollbars()
		if d.file < 0 || d.data.files[d.file].Patch == "" {
			ui.Text(c, uiText("没有文本差异，请在网页查看")).Muted()
			return
		}
		ui.List(c.Part("diff"), &d.lines, len(d.rows), func(r ui.ListRow) {
			line := d.rows[r.Index]
			r.Element.Height(27).Children(func() {
				ui.Row(r.C).Fill().Gap(6).Items(ui.Center).Children(func() {
					if line.number > 0 {
						item := ui.Button(r.C.Part("line"), strconv.Itoa(line.number)).Width(57).Height(25).Ghost().Tooltip(uiText("选择此行添加评论"))
						if d.line == r.Index {
							item.Secondary()
						}
						if item.Clicked() {
							if d.line == r.Index {
								d.line = -1
							} else {
								d.line = r.Index
							}
							d.feedback = "comment"
						}
					}
					label := ui.Text(r.C, line.text).Grow(1).MinWidth(0).Ellipsis().Hit(ui.ID(r.C.Part("hint")), line.text).Tooltip(line.text)
					if strings.HasPrefix(line.text, "+") {
						label.Color(m.theme.Success)
					} else if strings.HasPrefix(line.text, "-") {
						label.Color(m.theme.Danger)
					}
				})
			})
		}).Grow(1).MinWidth(0).FillHeight().Scrollbars()
	})
	if file, line := d.selectedLine(); file != "" {
		ui.Text(c, fmt.Sprintf("%s · %s %d", file, line.side, line.number)).FillWidth().Ellipsis().Muted()
	}
	ui.Row(c.Part("feedback")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		ui.Select(c.Part("event"), &d.feedback, []string{"comment", "approve", "request_changes"}, gitFeedbackLabel).Width(130).Disabled(d.line >= 0)
		ui.TextField(c.Part("body"), &d.body, uiText("审阅意见"), uiText("填写审阅意见，点击行号可指定评论位置")).Grow(1)
	})
}
