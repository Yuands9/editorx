package editor

import (
	"context"
	"encoding/json"
	"strings"
)

func (s *ideLanguageServer) query(ctx context.Context, action string, params map[string]any) ([]lspCompletionItem, []lspLocation, error) {
	var raw json.RawMessage
	if err := s.rpc.call(ctx, "textDocument/"+action, params, &raw); err != nil {
		return nil, nil, err
	}
	if action == "completion" {
		var items []lspCompletionItem
		if len(raw) > 0 && raw[0] == '{' {
			var list struct {
				Items []lspCompletionItem `json:"items"`
			}
			if err := json.Unmarshal(raw, &list); err != nil {
				return nil, nil, err
			}
			items = list.Items
		} else if err := json.Unmarshal(raw, &items); err != nil {
			return nil, nil, err
		}
		return items[:min(len(items), completionItemLimit)], nil, nil
	}
	locations, err := lspLocations(raw)
	if err == nil && action == "implementation" && len(locations) == 0 {
		if err := s.rpc.call(ctx, "textDocument/definition", params, &raw); err != nil {
			return nil, nil, err
		}
		locations, err = lspLocations(raw)
	}
	return nil, locations, err
}

func (p *editorPane) showIDECompletion(items []lspCompletionItem) {
	p.openCompletion()
	if list := p.completion; list != nil {
		list.lspEdits = items
		list.items = make([]string, len(items))
		for i, item := range items {
			list.items[i] = strings.TrimSpace(item.Label)
		}
	}
}
