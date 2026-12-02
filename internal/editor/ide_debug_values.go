package editor

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type ideBreakpointStatus struct {
	ID       int  `json:"id"`
	Line     int  `json:"line"`
	Verified bool `json:"verified"`
}

func (s *ideDebugSession) noteBreakpointEvent(raw json.RawMessage) {
	var event struct {
		Breakpoint ideBreakpointStatus `json:"breakpoint"`
	}
	if json.Unmarshal(raw, &event) != nil || event.Breakpoint.ID == 0 {
		return
	}
	s.breakpointMu.Lock()
	defer s.breakpointMu.Unlock()
	if s.breakpointEvents == nil {
		s.breakpointEvents = make(map[int]bool)
	}
	s.breakpointEvents[event.Breakpoint.ID] = event.Breakpoint.Verified
}

func (s *ideDebugSession) breakpointVerified(path string, line int) bool {
	s.breakpointMu.Lock()
	defer s.breakpointMu.Unlock()
	for _, breakpoint := range s.breakpointStates[strings.ToLower(path)] {
		if breakpoint.Line == line {
			if verified, found := s.breakpointEvents[breakpoint.ID]; found {
				return verified
			}
			return breakpoint.Verified
		}
	}
	return false
}

func (d *ideDebugState) queueBreakpoint(path string) {
	if d.session == nil && d.starting == nil || d.staleSources[path] {
		return
	}
	if d.pendingBreakpoints == nil {
		d.pendingBreakpoints = make(map[string]bool)
	}
	d.pendingBreakpoints[path] = true
}

func (d *ideDebugState) relocateBreakpoints(renamePath func(string) string) {
	moved := make(map[string][]int)
	for path, lines := range d.breakpoints {
		if newPath := renamePath(path); newPath != path {
			moved[path] = lines
			delete(d.breakpoints, path)
			delete(d.staleSources, path)
			d.queueBreakpoint(path)
		}
	}
	for path, lines := range moved {
		newPath := breakpointFilePath(d.breakpoints, renamePath(path))
		merged := append(slices.Clone(d.breakpoints[newPath]), lines...)
		slices.Sort(merged)
		d.breakpoints[newPath] = slices.Compact(merged)
		if conditions := d.breakpointConditions[path]; len(conditions) != 0 {
			delete(d.breakpointConditions, path)
			if d.breakpointConditions[newPath] == nil {
				d.breakpointConditions[newPath] = conditions
			} else {
				for line, condition := range conditions {
					if d.breakpointConditions[newPath][line] == "" {
						d.breakpointConditions[newPath][line] = condition
					}
				}
			}
		}
		if d.session != nil || d.starting != nil {
			if d.staleSources == nil {
				d.staleSources = make(map[string]bool)
			}
			d.staleSources[newPath] = true
			delete(d.pendingBreakpoints, newPath)
			d.status = uiText("源码已有变化，重启调试后同步断点")
		}
	}
}

func (m *editorApp) syncOpenDebugBreakpoints(d *ideDebugState) {
	for _, tab := range m.tabs {
		if d == &m.ide.java.debug && m.javaTab(tab) ||
			d == &m.ide.python.debug.state && m.pythonTab(tab) ||
			d == &m.ide.browser.state && m.frontendTab(tab) {
			m.syncIDEBreakpointLines(tab, d)
		}
	}
}

func (m *editorApp) syncIDEBreakpointLines(tab *editorTab, d *ideDebugState) {
	path := breakpointFilePath(d.breakpoints, tab.doc.path)
	lines := d.breakpoints[path]
	editor, tracked := tab.source.text, &tab.debugLines
	if tracked.editor != editor {
		tracked.editor, tracked.revision = editor, editor.TrackLineEdits()
		return
	}
	changes, revision, ok := editor.LineEditsSince(tracked.revision, nil)
	tracked.revision = revision
	if d.session != nil || d.starting != nil {
		if len(changes) != 0 || !ok {
			if d.staleSources == nil {
				d.staleSources = make(map[string]bool)
			}
			d.staleSources[path] = true
			delete(d.pendingBreakpoints, path)
			if len(lines) != 0 {
				d.status = uiText("源码已有变化，重启调试后同步断点")
			}
		}
	}
	if ok && len(changes) != 0 && len(lines) != 0 {
		d.breakpoints[path] = remapEditorLines(lines, changes, 1)
		if conditions := d.breakpointConditions[path]; len(conditions) != 0 {
			mapped := make(map[int]string, len(conditions))
			for _, line := range lines {
				if condition := conditions[line]; condition != "" {
					revised := remapEditorLines([]int{line}, changes, 1)
					if len(revised) != 0 && mapped[revised[0]] == "" {
						mapped[revised[0]] = condition
					}
				}
			}
			d.breakpointConditions[path] = mapped
		}
	}
}

func (m *editorApp) updateBreakpointSync(c ui.C, d *ideDebugState) {
	if d.breakpointSync != nil {
		ui.Effect(c.Part("breakpoint-sync"), d.breakpointSync, 0)
		_, err, done := d.breakpointSync.Take()
		if !done {
			return
		}
		d.breakpointSync, d.breakpointSyncPath = nil, ""
		if err != nil {
			d.status = err.Error()
		}
	}
	if d.session == nil || d.action != nil || len(d.pendingBreakpoints) == 0 {
		return
	}
	for path := range d.pendingBreakpoints {
		delete(d.pendingBreakpoints, path)
		if d.staleSources[path] {
			continue
		}
		lines, session := slices.Clone(d.breakpoints[path]), d.session
		conditions := maps.Clone(d.breakpointConditions[path])
		d.breakpointSyncPath = path
		d.breakpointSync = ui.NewEffect[struct{}, int](func(ctx context.Context) (struct{}, error) {
			ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			return struct{}{}, session.setBreakpoints(ctx, path, lines, conditions)
		})
		ui.Effect(c.Part("breakpoint-sync"), d.breakpointSync, 0)
		break
	}
}

type ideDebugValues struct {
	items      []ideDebugVariable
	reference  int
	evaluation *ideDebugVariable
	page       ideDebugPage
}

func (d *ideDebugState) clearFrameValues() {
	d.frameID, d.values, d.children, d.evaluation = 0, nil, nil, nil
	d.variablePages, d.watchJob, d.watchResults, d.watchDirty = nil, nil, nil, true
}

func (s *ideDebugSession) debugVariables(ctx context.Context, reference int) ([]ideDebugVariable, error) {
	items, err := s.requestDebugVariables(ctx, map[string]any{"variablesReference": reference})
	return items[:min(100, len(items))], err
}

func (s *ideDebugSession) requestDebugVariables(ctx context.Context, args map[string]any) ([]ideDebugVariable, error) {
	var response struct {
		Variables []ideDebugVariable `json:"variables"`
	}
	err := s.rpc.call(ctx, "variables", args, &response)
	return response.Variables, err
}

const ideDebugPageSize = 50

type ideDebugPage struct {
	next, total int
	local       []ideDebugVariable
}

func (s *ideDebugSession) debugVariablePage(ctx context.Context, variable ideDebugVariable, page ideDebugPage) (ideDebugValues, error) {
	result := ideDebugValues{reference: variable.Reference}
	if page.local == nil && variable.Indexed > 0 && variable.Named == 0 {
		count := min(ideDebugPageSize, variable.Indexed-page.next)
		if count <= 0 {
			return result, nil
		}
		items, err := s.requestDebugVariables(ctx, map[string]any{
			"variablesReference": variable.Reference, "filter": "indexed", "start": page.next, "count": count,
		})
		if err == nil && len(items) <= count {
			result.items = items
			result.page = ideDebugPage{next: page.next + len(items), total: variable.Indexed}
			if len(items) == 0 {
				result.page.total = page.next
			}
			return result, nil
		}
		// Older adapters may ignore pagination or only accept an unrestricted request.
		if err == nil && len(items) > count && page.next == 0 {
			page.local = items
		}
	}
	if page.local == nil {
		items, err := s.requestDebugVariables(ctx, map[string]any{"variablesReference": variable.Reference})
		if err != nil {
			return result, err
		}
		page.local = items
	}
	start := min(page.next, len(page.local))
	end := min(start+ideDebugPageSize, len(page.local))
	result.items = page.local[start:end]
	result.page = ideDebugPage{next: end, total: len(page.local), local: page.local}
	return result, nil
}

func (d *ideDebugState) loadDebugPage(variable ideDebugVariable, page ideDebugPage) {
	session := d.session
	d.values = ui.NewEffect[ideDebugValues, int](func(ctx context.Context) (ideDebugValues, error) {
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		return session.debugVariablePage(ctx, variable, page)
	})
}

func (m *editorApp) selectDebugFrame(d *ideDebugState, frame ideDebugFrame) {
	if d.session == nil || d.thread == 0 {
		return
	}
	m.openIDEDebugFrame(frame)
	d.clearFrameValues()
	d.frameID, d.variables = frame.ID, nil
	session := d.session
	d.values = ui.NewEffect[ideDebugValues, int](func(ctx context.Context) (ideDebugValues, error) {
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		items, err := session.frameVariables(ctx, frame.ID)
		return ideDebugValues{items: items}, err
	})
}

func (m *editorApp) updateDebugValues(c ui.C, d *ideDebugState) {
	if d.values == nil {
		return
	}
	ui.Effect(c.Part("frame-values"), d.values, d.frameID)
	if result, err, done := d.values.Take(); done {
		d.values = nil
		if err != nil {
			d.status = err.Error()
			return
		}
		switch {
		case result.evaluation != nil:
			d.evaluation = result.evaluation
		case result.reference > 0:
			if d.children == nil {
				d.children = make(map[int][]ideDebugVariable)
			}
			d.children[result.reference] = append(d.children[result.reference], result.items...)
			if d.variablePages == nil {
				d.variablePages = make(map[int]ideDebugPage)
			}
			d.variablePages[result.reference] = result.page
		default:
			d.variables = result.items
		}
	}
}

func (m *editorApp) debugVariableRows(c ui.C, d *ideDebugState, variables []ideDebugVariable, depth int) {
	for index, variable := range variables {
		ui.Column(c.KeyInt(index)).FillWidth().MinWidth(0).Children(func() {
			text := variable.Name + " = " + variable.Value
			items, expanded := d.children[variable.Reference]
			if variable.Reference <= 0 || depth >= 6 {
				ui.Text(c, text).FillWidth().FontSize(12).Ellipsis()
				return
			}
			icon := chevronRightIcon
			if expanded {
				icon = chevronDownIcon
			}
			if ui.Button(c.Part("value"), text).Icon(icon).Ghost().FillWidth().Justify(ui.Start).Height(22).
				Disabled(d.values != nil || d.thread == 0).Clicked() {
				if expanded {
					delete(d.children, variable.Reference)
					delete(d.variablePages, variable.Reference)
				} else {
					d.loadDebugPage(variable, ideDebugPage{})
				}
			}
			if expanded {
				ui.Column(c.Part("children")).FillWidth().PadLeft(12).Children(func() {
					m.debugVariableRows(c, d, items, depth+1)
					page := d.variablePages[variable.Reference]
					if page.next < page.total && ui.Button(c.Part("more"), uiText("加载更多变量")).Ghost().
						Height(23).Disabled(d.values != nil || d.thread == 0).Clicked() {
						d.loadDebugPage(variable, page)
					}
				})
			}
		})
	}
}

func (m *editorApp) debugExpressionField(c ui.C, d *ideDebugState) {
	if d.session == nil || d.thread == 0 || len(d.frames) == 0 {
		return
	}
	ui.Row(c.Part("evaluate")).FillWidth().Gap(4).Children(func() {
		field := ui.TextField(c.Part("expression"), &d.watch, uiText("调试表达式"), uiText("输入表达式")).Height(26).Grow(1).MinWidth(0)
		expression := strings.TrimSpace(d.watch.Text())
		disabled := d.values != nil || expression == "" || len(expression) > 4096
		button := ui.Button(c.Part("run"), uiText("求值")).Ghost().Height(26).Disabled(disabled)
		if !disabled && (button.Clicked() || field.Submitted()) {
			session, frame := d.session, d.frameID
			d.values = ui.NewEffect[ideDebugValues, int](func(ctx context.Context) (ideDebugValues, error) {
				ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
				defer cancel()
				result, err := session.evaluateDebugExpression(ctx, frame, expression)
				return ideDebugValues{evaluation: &result}, err
			})
		}
		if d == &m.ide.java.debug && ui.Button(c.Part("watch"), uiText("添加观察")).Ghost().Height(26).
			Disabled(disabled || len(d.watches) >= 20 || slices.Contains(d.watches, expression)).Clicked() {
			d.watches = append(d.watches, expression)
			d.watchDirty = true
		}
	})
}

func (s *ideDebugSession) evaluateDebugExpression(ctx context.Context, frame int, expression string) (ideDebugVariable, error) {
	var result struct {
		ideDebugVariable
		Result string `json:"result"`
	}
	err := s.rpc.call(ctx, "evaluate", map[string]any{"expression": expression, "frameId": frame, "context": "watch"}, &result)
	result.Name, result.Value = expression, result.Result
	return result.ideDebugVariable, err
}

func (m *editorApp) updateDebugWatches(c ui.C, d *ideDebugState) {
	if d.watchJob != nil {
		ui.Effect(c, d.watchJob, 0)
		if results, _, ready := d.watchJob.Take(); ready {
			d.watchResults, d.watchJob = results, nil
		}
	}
	if !d.watchDirty || d.watchJob != nil || d.values != nil || d.inspect != nil || d.thread == 0 || len(d.frames) == 0 || len(d.watches) == 0 {
		return
	}
	d.watchDirty = false
	session, frame, expressions := d.session, d.frameID, slices.Clone(d.watches)
	d.watchJob = ui.NewEffect[[]ideDebugVariable, int](func(ctx context.Context) ([]ideDebugVariable, error) {
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		var results []ideDebugVariable
		for _, expression := range expressions {
			if ctx.Err() != nil {
				break
			}
			result, err := session.evaluateDebugExpression(ctx, frame, expression)
			if err != nil {
				result = ideDebugVariable{Name: expression, Value: err.Error()}
			}
			results = append(results, result)
		}
		return results, nil
	})
	ui.Effect(c, d.watchJob, 0)
}

func (m *editorApp) debugWatchRows(c ui.C, d *ideDebugState) {
	if d.evaluation != nil {
		ui.Column(c.Part("evaluation")).FillWidth().Children(func() { m.debugVariableRows(c, d, []ideDebugVariable{*d.evaluation}, 0) })
	}
	if len(d.watches) == 0 {
		return
	}
	ui.Column(c.Part("watch-rows")).FillWidth().MinWidth(0).Children(func() {
		ui.Text(c, uiText("观察表达式")).Muted().FontSize(11)
		for _, expression := range d.watches {
			ui.Row(c.Key(expression)).FillWidth().MinWidth(0).Children(func() {
				ui.Column(c.Part("value")).Grow(1).MinWidth(0).Children(func() {
					if index := slices.IndexFunc(d.watchResults, func(variable ideDebugVariable) bool { return variable.Name == expression }); index >= 0 {
						m.debugVariableRows(c, d, d.watchResults[index:index+1], 0)
					} else {
						ui.Text(c, expression).FillWidth().FontSize(12).Ellipsis()
					}
				})
				if ui.Button(c.Part("remove"), uiText("移除观察")).Icon(closeIcon).IconOnly().Ghost().Size(22, 22).Clicked() {
					c.After(func() {
						d.watches = slices.DeleteFunc(d.watches, func(value string) bool { return value == expression })
					})
				}
			})
		}
	})
}
