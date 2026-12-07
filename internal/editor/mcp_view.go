package editor

import (
	"context"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

type mcpWindowState struct {
	confirming bool
	requests   chan *mcpApproval
	pending    *mcpApproval
}

type mcpApproval struct {
	ctx             context.Context
	tool, arguments string
	result          chan bool
}

func (m *editorApp) attachMCPRequest(snapshot *aiRequestContext) error {
	if m.dataDirectory == "" || snapshot.approval == aiApprovalReadOnly {
		return nil
	}
	config, err := readEditorMCPConfig(m.dataDirectory)
	if err != nil {
		return err
	}
	for name, server := range config.Servers {
		if !server.enabled() {
			delete(config.Servers, name)
		}
	}
	if len(config.Servers) == 0 {
		return nil
	}
	if m.mcp.requests == nil {
		m.mcp.requests = make(chan *mcpApproval, 1)
	}
	requests := m.mcp.requests
	directory := m.dataDirectory
	snapshot.mcp = aiMCPRequestContext{servers: config.Servers, permit: func(name, tool string) bool {
		current, err := readEditorMCPConfig(directory)
		server, found := current.Servers[name]
		original := config.Servers[name]
		return err == nil && found && !server.Disabled && server.allowsTool(tool) &&
			server.Command == original.Command && server.URL == original.URL &&
			server.BearerTokenEnv == original.BearerTokenEnv && slices.Equal(server.Args, original.Args)
	}, confirm: func(ctx context.Context, tool, arguments string) bool {
		request := &mcpApproval{ctx: ctx, tool: tool, arguments: arguments, result: make(chan bool, 1)}
		select {
		case requests <- request:
			m.invalidator.Invalidate()
		case <-ctx.Done():
			return false
		}
		select {
		case result := <-request.result:
			return result
		case <-ctx.Done():
			m.invalidator.Invalidate()
			return false
		}
	}}
	return nil
}

func (m *editorApp) mcpApprovalDialog(c ui.C) {
	state := &m.mcp
	if state.pending != nil && state.pending.ctx.Err() != nil {
		state.confirming, state.pending = false, nil
	}
	for state.pending == nil {
		select {
		case candidate := <-state.requests:
			if candidate.ctx.Err() == nil {
				state.pending, state.confirming = candidate, true
			}
		default:
			return
		}
	}
	request := state.pending
	resolve := func(allow bool) {
		request.result <- allow
		state.confirming, state.pending = false, nil
	}
	dismissed := ui.ModalWith(c, &state.confirming, uiText("允许 MCP 工具调用？"), ui.ModalSpec{Width: 580}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Wrap(c, request.tool).FillWidth().Bold()
			scroll := ui.Scroll(c.Part("parameters")).FillWidth().Height(140).Scrollbars()
			scroll.Children(func() { ui.Wrap(c, strings.TrimSpace(request.arguments)).FillWidth() })
		})
	}, func() {
		if ui.Button(c, uiText("拒绝")).Outline().Clicked() {
			c.After(func() { resolve(false) })
		}
		if ui.Button(c, uiText("仅允许此次")).Clicked() {
			c.After(func() { resolve(true) })
		}
	})
	if dismissed {
		c.After(func() {
			if state.pending == request {
				resolve(false)
			}
		})
	}
}
