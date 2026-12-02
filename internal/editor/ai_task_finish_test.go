package editor

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAITaskRepairsRejectedProposal(t *testing.T) {
	targets := []aiTarget{
		{file: aiFileContext{ID: 1, Format: "JSON", Text: "{}"}, base: "{}", end: 2},
		{file: aiFileContext{ID: 2, Text: "old"}, base: "old", end: 3},
	}
	for _, sample := range []struct {
		name         string
		mode         int
		first, fixed string
	}{
		{"malformed", aiEdit, "{", `{"changes":[{"id":2,"text":"fixed"}]}`},
		{"unauthorized", aiEdit, `{"changes":[{"id":55,"text":"unseen"}]}`, `{"changes":[{"id":2,"text":"fixed"}]}`},
		{"duplicate", aiEdit, `{"changes":[{"id":2,"text":"a"},{"id":2,"text":"b"}]}`, `{"changes":[{"id":2,"text":"fixed"}]}`},
		{"document validation", aiEdit, `{"changes":[{"id":2,"text":"partial"},{"id":1,"text":"broken"}]}`, `{"changes":[{"id":1,"text":"[]"}]}`},
		{"draft", aiDraft, `{"changes":[]}`, `{"changes":[{"id":0,"text":"# 草稿"}]}`},
	} {
		t.Run(sample.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					writeTestAIResponse(w, sample.first)
					return
				}
				var request struct{ Messages []aiMessage }
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) != 4 {
					t.Errorf("repair request: %+v, %v", request, err)
					http.Error(w, "invalid repair request", http.StatusBadRequest)
					return
				}
				messages := request.Messages
				var feedback struct {
					Error string `json:"validation_error"`
				}
				if messages[1].Content != "original" || messages[2] != (aiMessage{Role: "assistant", Content: sample.first}) ||
					messages[3].Role != "user" || json.Unmarshal([]byte(messages[3].Content), &feedback) != nil || feedback.Error == "" {
					t.Errorf("missing original request, rejected response or validation feedback: %v", messages)
				}
				if sample.name == "document validation" && !strings.Contains(feedback.Error, "id 1") {
					t.Errorf("missing rejected file id: %q", feedback.Error)
				}
				writeTestAIResponse(w, sample.fixed)
			}))
			defer server.Close()
			settings := aiSettings{BaseURL: server.URL, Model: "test"}
			result, err := finishAITask(context.Background(), settings, sample.mode, "system", []aiMessage{{Role: "user", Content: "original"}}, targets, "", nil, nil)
			if err != nil || len(result.changes) != 1 || result.changes[0].error != "" || result.changes[0].value == "partial" || calls.Load() != 2 {
				t.Fatalf("proposals=%+v, calls=%d, err=%v", result, calls.Load(), err)
			}
		})
	}
}

func TestAITaskStopsOnRejectedRepairAndServiceFailure(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusTooManyRequests} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if status != http.StatusOK {
					http.Error(w, "please wait", status)
					return
				}
				writeTestAIResponse(w, `{"changes":[{"id":0,"text":"draft"},{"id":99,"text":"unauthorized"}]}`)
			}))
			defer server.Close()
			settings := aiSettings{BaseURL: server.URL, Model: "test"}
			messages := []aiMessage{{Role: "user", Content: "draft"}}
			result, err := finishAITask(context.Background(), settings, aiDraft, "system", messages, nil, "", nil, nil)
			wantCalls := int32(2)
			if status == http.StatusTooManyRequests {
				wantCalls = 1
			}
			if err == nil || len(result.changes) != 0 || calls.Load() != wantCalls {
				t.Fatalf("proposals=%+v, calls=%d, err=%v", result, calls.Load(), err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			_, err = finishAITask(ctx, settings, aiDraft, "system", messages, nil, "", nil, nil)
			if !errors.Is(err, context.Canceled) || calls.Load() != wantCalls {
				t.Fatalf("started a canceled task: calls=%d err=%v", calls.Load(), err)
			}
		})
	}
}

func TestAITaskRetriesGatewayBeforeStreaming(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "gateway timeout", http.StatusGatewayTimeout)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))
	}))
	defer server.Close()
	var output strings.Builder
	settings := aiSettings{BaseURL: server.URL, Model: "test"}
	reply, err := settings.completeTaskStep(t.Context(), "system", []aiMessage{{Role: "user", Content: "hello"}}, "", func(delta string) {
		output.WriteString(delta)
	}, nil)
	if err != nil || calls.Load() != 2 || reply != "ok" || output.String() != "ok" {
		t.Fatalf("reply=%q output=%q calls=%d err=%v", reply, output.String(), calls.Load(), err)
	}
}
