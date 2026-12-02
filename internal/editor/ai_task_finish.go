package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

func finishAITask(ctx context.Context, settings aiSettings, mode int, system string, messages []aiMessage, targets []aiTarget, effort aiReasoning, stream func(string), picture []byte) (aiResult, error) {
	historyTrimmed := false
	if aiAgentMode(mode) {
		stream = nil
	}
	for attempt := 0; ; attempt++ {
		reply, err := settings.completeTaskStep(ctx, system, messages, effort, stream, picture)
		if err != nil {
			return aiResult{}, err
		}
		if !aiAgentMode(mode) {
			return aiResult{answer: reply}, nil
		}

		result, err := parseAIChanges(reply, mode, targets)
		if err == nil && mode == aiDraft && (len(result.changes) != 1 || strings.TrimSpace(result.changes[0].value) == "") {
			err = errors.New(uiText("草稿需要一项 id 为 0 且包含正文的修改"))
		}
		if err == nil {
			for _, change := range result.changes {
				if change.error != "" {
					err = fmt.Errorf("id %d · %s", change.target.file.ID, change.error)
					break
				}
			}
		}
		if err == nil {
			result.historyTrimmed = historyTrimmed
			return result, nil
		}
		if attempt == 1 {
			return aiResult{}, fmt.Errorf(uiText("修正后的修改建议仍未通过校验：%w"), err)
		}

		// Regenerate from the original task if echoing the bad proposal would crowd out the source.
		feedback, marshalErr := json.Marshal(struct {
			ValidationError string `json:"validation_error"`
			Instruction     string `json:"instruction"`
		}{err.Error(), "根据原指令和校验错误，重新生成整份 changes 对象。保留所有需要的修改，每个 id 只出现一次。"})
		if marshalErr != nil {
			return aiResult{}, marshalErr
		}
		const omittedReply = "[上一次修改建议过长，已省略。]"
		if estimateAITextTokens(reply) > 4096 {
			reply = omittedReply
		}
		if window := settings.ContextWindow; window > 0 {
			remaining := window - min(4096, window/8) - estimateAITextTokens(system) - estimateAITextTokens(string(feedback))
			for _, message := range messages {
				remaining -= estimateAITextTokens(message.Content)
			}
			if estimateAITextTokens(reply) > remaining && estimateAITextTokens(reply) > estimateAITextTokens(omittedReply) {
				reply = omittedReply
			}
			for len(messages) >= 3 && estimateAITextTokens(reply) > remaining {
				remaining += estimateAITextTokens(messages[0].Content) + estimateAITextTokens(messages[1].Content)
				messages = messages[2:]
				historyTrimmed = true
			}
			if estimateAITextTokens(reply) > remaining {
				return aiResult{}, fmt.Errorf(uiText("上下文窗口不足以修正修改建议：%w"), err)
			}
		}
		messages = append(slices.Clip(messages), aiMessage{Role: "assistant", Content: reply}, aiMessage{Role: "user", Content: string(feedback)})
	}
}
