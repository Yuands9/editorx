package editor

import (
	"slices"
	"strings"
	"sync/atomic"

	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

var aiAgentModes = []int{aiAgentAuto, aiProject, aiEdit, aiDraft}
var aiAskModes = []int{aiAsk, aiExplain, aiSummarize, aiInspect, aiPlan}
var aiFontSizes = []int{12, 14, 16, 18, 20}

type aiTurn struct {
	prompt, provider, model, reply, notice string
	workspace                              string
	activityOpen                           bool
	activity                               atomic.Pointer[[]string]
	projectDirectory                       string
	failed, stopped                        bool
	approval                               aiApprovalMode
	originTab                              int
	originAttached                         bool
	stream                                 *aiReplyStream
	partial                                string
	request                                *ui.EffectState[aiResult, int]
	changes                                []aiChange
	applied                                []aiAppliedFile
	questionBody, answerBody               aiMessageBody
}

type aiConversation struct {
	name        string
	approval    aiApprovalMode
	effort      aiReasoning
	turns       []*aiTurn
	draft       string
	attachments []aiAttachment
	references  []aiReference
}

func aiPendingTurn(turns []*aiTurn) *aiTurn {
	if len(turns) == 0 {
		return nil
	}
	last := turns[len(turns)-1]
	if last.request == nil {
		return nil
	}
	return last
}

func (a *aiAssistant) responding() bool {
	return aiPendingTurn(a.turns) != nil
}

func (a *aiAssistant) hasPendingRequest() bool {
	return a.responding() || slices.ContainsFunc(a.history, func(record aiConversation) bool {
		return aiPendingTurn(record.turns) != nil
	})
}

func aiModeLabel(mode int) string {
	switch mode {
	case aiEdit:
		return "修改文件"
	case aiDraft:
		return "新建草稿"
	case aiAgentAuto:
		return "自动"
	case aiProject:
		return "创建项目"
	case aiExplain:
		return "解释内容"
	case aiSummarize:
		return "提炼要点"
	case aiInspect:
		return "审阅建议"
	case aiPlan:
		return "制定计划"
	default:
		return "通用问答"
	}
}

func aiAgentMode(mode int) bool {
	return slices.Contains(aiAgentModes, mode)
}

func (profiles aiProfiles) chatFontSize() int {
	if profiles.ChatFont == 0 {
		return 14
	}
	return profiles.ChatFont
}

func (a *aiAssistant) currentConversation() aiConversation {
	record := a.aiConversation
	if editor := a.prompt.GetEditor(); editor != nil {
		record.draft = editor.CommittedString()
	}
	return record
}

func (h aiConversation) hasContent() bool {
	return h.name != "" || len(h.turns) != 0 || strings.TrimSpace(h.draft) != "" || len(h.references) != 0 ||
		slices.ContainsFunc(h.attachments, func(item aiAttachment) bool { return !item.automatic })
}

func (a *aiAssistant) rememberConversation() {
	record := a.currentConversation()
	if record.hasContent() {
		record.attachments = slices.Clone(record.attachments)
		record.references = slices.Clone(record.references)
		a.history = append(a.history, record)
	}
}

func (a *aiAssistant) newConversation() {
	a.rememberConversation()
	a.resetConversation()
}

func (a *aiAssistant) resetConversation() {
	a.clipboardImage = nil
	a.dismissedCommand = ""
	a.referencePreview = nil
	context := slices.DeleteFunc(a.attachments, func(item aiAttachment) bool { return !item.automatic })
	a.aiConversation = aiConversation{attachments: context}
	a.prompt.Bind(text.NewEditor(""))
	a.message, a.scrollEnd, a.focusPrompt = "", true, true
}

func (m *editorApp) switchAIConversation(index int) {
	a := &m.ai
	a.clipboardImage = nil
	a.dismissedCommand = ""
	a.referencePreview = nil
	conversation := a.history[index]
	a.history = slices.Delete(a.history, index, index+1)
	a.rememberConversation()
	a.aiConversation = conversation
	a.attachments = slices.DeleteFunc(conversation.attachments, func(item aiAttachment) bool {
		return item.tabID != 0 && !aiTextTab(m.aiTab(item.tabID))
	})
	a.prompt.Bind(text.NewEditor(conversation.draft))
	a.message, a.scrollEnd, a.focusPrompt = "", true, true
}

func (a *aiAssistant) stopRequest() {
	if turn := aiPendingTurn(a.turns); turn != nil {
		if turn.stream != nil {
			turn.reply = turn.stream.text()
		}
		turn.stream, turn.partial = nil, ""
		turn.request, turn.notice, turn.stopped = nil, uiText("请求已停止"), true
	}
}

func (a *aiAssistant) conversationMessages(workspace ...string) []aiMessage {
	messages := make([]aiMessage, 0, len(a.turns)*2+1)
	for _, turn := range a.turns {
		if turn.reply == "" || turn.failed || turn.stopped || len(workspace) > 0 && turn.workspace != "" && !strings.EqualFold(turn.workspace, workspace[0]) {
			continue
		}
		messages = append(messages,
			aiMessage{Role: "user", Content: turn.prompt},
			aiMessage{Role: "assistant", Content: turn.reply})
	}
	return messages
}

// Budget only complete pairs from chat history. The current request stays intact.
func aiHistoryWithinWindow(messages []aiMessage, window int, system, current string) []aiMessage {
	budget := window - min(window/8, 4096) - estimateAITextTokens(system) - estimateAITextTokens(current)
	first := len(messages)
	for first >= 2 {
		cost := estimateAITextTokens(messages[first-2].Content) + estimateAITextTokens(messages[first-1].Content)
		if cost > budget {
			break
		}
		budget -= cost
		first -= 2
	}
	return messages[first:]
}

// A rough estimate for models with different tokenizers.
func estimateAITextTokens(value string) int {
	var ascii, other int
	for _, char := range value {
		if char < 128 {
			ascii++
		} else {
			other++
		}
	}
	return 4 + (ascii+3)/4 + other
}

func (h aiConversation) title() string {
	if h.name != "" {
		return h.name
	}
	title := h.draft
	if len(h.turns) > 0 {
		title = h.turns[0].prompt
	}
	line, _, _ := strings.Cut(strings.TrimSpace(title), "\n")
	if line == "" {
		return "未发送的对话"
	}
	if chars := []rune(line); len(chars) > 28 {
		return string(chars[:28]) + "…"
	}
	return line
}
