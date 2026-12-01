package editor

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

type ideBrowserDebug struct {
	state                ideDebugState
	url, output          ui.Field
	log                  *ideBuildRun
	revision             uint64
	cancel               context.CancelFunc
	launch               *ui.EffectState[*ideDebugSession, int]
	install              *ui.EffectState[bool, int]
	hasAdapter           bool
	project, workingRoot string
	profiles             []vsCodeBrowserProfile
	profile              int
}

func (d *ideBrowserDebug) stop() {
	if d.state.session == nil && d.cancel != nil {
		d.cancel()
	}
	d.cancel, d.launch = nil, nil
	d.state.stop()
}

var localDevURL = regexp.MustCompile(`https?://(?:localhost|127\.0\.0\.1|\[::1\])(?::\d+)?(?:/[^\s\x1b]*)?`)

func frontendDebugURL(value string) string {
	address, err := url.Parse(strings.TrimSpace(value))
	if err != nil || (address.Scheme != "http" && address.Scheme != "https") || address.User != nil {
		return ""
	}
	host := address.Hostname()
	if ip := net.ParseIP(host); !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
		return ""
	}
	return address.String()
}

func (m *editorApp) showBrowserDebug() {
	dock := &m.ide.dock
	dock.frontendDebug, dock.pythonDebug, dock.hasDebug = true, false, true
	state := &m.ide.browser
	if state.launch == nil && state.state.session == nil {
		project, module := m.browserDebugProject()
		profiles := readVSCodeBrowserProfiles(module)
		if len(profiles) == 0 && project != module {
			profiles = readVSCodeBrowserProfiles(project)
		}
		if state.project != project || state.workingRoot != module || state.url.Text() == "" || !slices.Equal(state.profiles, profiles) {
			state.project, state.workingRoot = project, module
			state.profiles, state.profile = profiles, 0
			if len(state.profiles) > 0 {
				state.profile = 1
				state.url.SetText(state.profiles[0].URL)
			} else {
				address := "http://localhost:5173/"
				if task := m.ide.build.output; task != nil && task.directory == module {
					if detected := localDevURL.FindString(m.ide.build.field.Text()); detected != "" {
						address = detected
					}
				}
				state.url.SetText(address)
			}
		}
	}
	info, err := os.Stat(browserAdapterPath(m.dataDirectory))
	state.hasAdapter = err == nil && info.Mode().IsRegular()
	m.showIDETool(ideDebug)
}

func (m *editorApp) browserDebugProject() (string, string) {
	root := m.currentToolbarProject()
	module := ""
	if m.frontendTab(m.active) {
		file := m.active.doc.path
		if current := m.projectRoot(file); current != "" {
			root = current
		}
		if root == "" {
			root = filepath.Dir(file)
		}
		for directory := filepath.Dir(file); gitPathWithin(root, directory); directory = filepath.Dir(directory) {
			if info, err := os.Stat(filepath.Join(directory, "package.json")); err == nil && info.Mode().IsRegular() {
				module = directory
				break
			}
			if filepath.Dir(directory) == directory {
				break
			}
		}
	}
	if module == "" {
		module = root
	}
	return root, module
}

func (m *editorApp) startBrowserDebug() {
	d := &m.ide.browser
	if d.launch != nil || d.install != nil || d.state.session != nil {
		return
	}
	address := frontendDebugURL(d.url.Text())
	if address == "" {
		d.state.status = uiText("请输入本机 HTTP 开发服务器地址。")
		return
	}
	if d.workingRoot == "" {
		d.state.status = uiText("打开前端项目后再开始调试。")
		return
	}
	webRoot, preferred := d.workingRoot, ""
	if d.profile > 0 && d.profile <= len(d.profiles) {
		profile := d.profiles[d.profile-1]
		webRoot, preferred = profile.WebRoot, profile.Type
	}
	browser, adapterType := browserRuntime(preferred)
	if browser == "" && preferred != "" {
		name := "Microsoft Edge"
		if preferred == "pwa-chrome" {
			name = "Google Chrome"
		}
		d.state.status = fmt.Sprintf(uiText("未找到配置使用的浏览器 %s。"), name)
		return
	}
	adapter := browserAdapterPath(m.dataDirectory)
	breakpoints := cloneIDEBreakpoints(d.state.breakpoints)
	for path := range breakpoints {
		if !gitPathWithin(d.project, path) {
			delete(breakpoints, path)
		}
	}
	process, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	log := &ideBuildRun{}
	d.log, d.revision = log, 0
	d.output.ReadOnly = true
	d.output.SetText("")
	d.state.status = uiText("正在启动浏览器调试…")
	root := d.workingRoot
	data, project := m.dataDirectory, d.project
	d.launch = ui.NewEffect[*ideDebugSession, int](func(ctx context.Context) (*ideDebugSession, error) {
		session, err := launchBrowserDebug(ctx, process, cancel, adapter, root, webRoot, address, browser, adapterType, nil,
			breakpoints, log, m.invalidator.Invalidate, readIDERuntimeToolPaths(data, project)["Node.js"])
		if err != nil {
			cancel()
		}
		return session, err
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) updateBrowserDebug(c ui.C) {
	d := &m.ide.browser
	if d.install != nil {
		ui.Effect(c.Part("install"), d.install, 0)
		if installed, err, done := d.install.Take(); done {
			d.install, d.hasAdapter = nil, installed
			d.state.status = uiText("浏览器调试器已安装。")
			if err != nil {
				d.state.status = err.Error()
			}
		}
	}
	if d.launch != nil {
		ui.Effect(c.Part("launch"), d.launch, 0)
		if session, err, done := d.launch.Take(); done {
			d.launch = nil
			if err == nil {
				d.state.session = session
				d.state.status = uiText("浏览器已启动，等待断点。")
			} else {
				d.state.status = err.Error()
			}
		}
	}
	if d.log != nil {
		if text, revision, _ := d.log.snapshot(d.revision, ideBuildDisplayLimit); revision != d.revision {
			d.output.SetText(text)
			d.revision = revision
		}
	}
	m.updateIDEDebug(c.Part("session"), &d.state)
}

func (m *editorApp) browserDebugPanel(c ui.C, blocked bool) {
	d := &m.ide.browser
	busy := d.state.session != nil || d.launch != nil || d.install != nil
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Pad(8).Gap(6).Children(func() {
		if len(d.profiles) > 0 {
			choices := make([]int, len(d.profiles)+1)
			for index := range choices {
				choices[index] = index
			}
			if ui.Select(c.Part("profiles"), &d.profile, choices, func(index int) string {
				if index == 0 {
					return uiText("手动设置")
				}
				return d.profiles[index-1].Name
			}).Label(uiText("浏览器启动配置")).Width(240).Height(29).Disabled(busy || blocked).Changed() && d.profile > 0 {
				d.url.SetText(d.profiles[d.profile-1].URL)
			}
			if d.profile > 0 && d.profiles[d.profile-1].PreLaunchTask != "" && !busy {
				profile := d.profiles[d.profile-1]
				if profile.taskScript == "" {
					ui.Wrap(c.Part("prelaunch"), fmt.Sprintf(uiText("请先启动 VS Code 配置引用的任务 %s。"), profile.PreLaunchTask)).
						FillWidth().FontSize(12).Muted()
				} else if m.ide.build.run == nil && ui.Button(c.Part("prelaunch"), fmt.Sprintf(uiText("运行前置任务 %s"), profile.PreLaunchTask)).
					Icon(runTaskIcon).Ghost().Height(29).Disabled(blocked).Clicked() {
					c.After(func() {
						m.openIDEFrontend()
						m.startIDETask(ideBuildTarget{profile.taskDirectory, ideNodeTool}, "run", profile.taskScript)
					})
				}
			}
		}
		ui.Row(c.Part("tools")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.TextField(c.Part("url"), &d.url, uiText("本机开发服务器"), "http://localhost:5173/").
				Grow(1).MinWidth(90).Height(29).Disabled(busy || blocked)
			if !d.hasAdapter {
				if ui.Button(c.Part("install"), uiText("安装浏览器调试器…")).Ghost().Height(29).Disabled(busy || blocked).Clicked() {
					data := m.dataDirectory
					d.state.status = uiText("正在安装浏览器调试器…")
					d.install = ui.NewEffect[bool, int](func(ctx context.Context) (bool, error) {
						err := installBrowserAdapter(ctx, data)
						return err == nil, err
					})
				}
			} else if d.state.session == nil && d.launch == nil {
				if ui.Button(c.Part("launch"), uiText("启动浏览器调试")).Icon(runTaskIcon).Secondary().Height(29).Disabled(busy || blocked).Clicked() {
					c.After(m.startBrowserDebug)
				}
			}
			if d.state.session != nil {
				for _, item := range []struct{ label, command string }{{"继续", "continue"}, {"单步跳过", "next"}, {"单步进入", "stepIn"}, {"跳出", "stepOut"}} {
					if ui.Button(c.Key(item.command), uiText(item.label)).Ghost().Height(29).
						Disabled(blocked || d.state.thread == 0 || d.state.action != nil).Clicked() {
						c.After(func() { m.runIDEDebugCommand(&d.state, item.command) })
					}
				}
			}
			if (d.state.session != nil || d.launch != nil) && ui.Button(c.Part("stop"), uiText("停止调试")).Outline().Height(29).Disabled(blocked).Clicked() {
				c.After(func() {
					d.stop()
					d.state.status = uiText("调试会话已结束")
				})
			}
		})
		if d.state.status != "" {
			ui.Text(c, d.state.status).Muted().FontSize(12).FillWidth().Ellipsis()
		} else {
			ui.Text(c, uiText("在源码上按 F9 设置断点。")).Muted().FontSize(12)
		}
		m.ideDebugDetails(c.Part("details"), &d.state, &d.output)
	})
}
