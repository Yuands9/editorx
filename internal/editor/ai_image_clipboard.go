package editor

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

const maxAIClipboardImageBytes = 20 << 20

func (m *editorApp) pasteAIAttachment() bool {
	a := &m.ai
	if !a.open || m.appSettings.open || m.interactionBlocked() || a.responding() || a.reviewOpen || a.referencePreview != nil {
		return false
	}
	if paths, err := app.ClipboardFiles(); err == nil && len(paths) != 0 {
		m.addAIAttachmentPaths(paths)
		return true
	}
	if !app.HasClipboardImage() {
		return false
	}
	picture, err := app.ClipboardImagePNG()
	if err != nil {
		m.ai.message = err.Error()
		return true
	}
	if len(picture) == 0 || len(picture) > maxAIClipboardImageBytes {
		m.ai.message = uiText("请使用不超过 20 MiB 的图片")
		return true
	}
	m.ai.clipboardImage, m.ai.message = picture, ""
	return true
}

func (m *editorApp) aiClipboardImageChip(c ui.C, blocked bool) {
	if len(m.ai.clipboardImage) != 0 {
		if ui.Button(c, uiText("已附加剪贴板图片 · 移除")).Icon(imageIcon).Secondary().Height(25).
			Disabled(blocked || m.ai.responding()).Clicked() {
			m.ai.clipboardImage = nil
		}
	}
}

func (settings aiSettings) acceptsImage() bool {
	return !settings.usesCLI() || settings.Provider == aiCodexCLI
}

func (settings aiSettings) completeImage(ctx context.Context, system string, messages []aiMessage, picture []byte, effort aiReasoning, stream func(string)) (string, error) {
	if !settings.acceptsImage() {
		return "", errors.New(uiText("请选择 Codex CLI 或支持图片的 API 模型"))
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(picture))
	if err != nil || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 20_000_000 {
		return "", errors.New(uiText("请使用可打开且不超过 2000 万像素的图片"))
	}
	pixelImage, _, err := image.Decode(bytes.NewReader(picture))
	if err != nil {
		return "", err
	}
	if settings.Provider == aiCodexCLI {
		var pngImage bytes.Buffer
		encoder := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := encoder.Encode(&pngImage, pixelImage); err != nil {
			return "", err
		}
		reply, sent, err := settings.runCodex(ctx, system, messages, effort, stream, pngImage.Bytes())
		if err != nil && !sent && ctx.Err() == nil {
			reply, err = settings.runCLI(ctx, system, messages, effort, pngImage.Bytes())
		}
		if err != nil {
			return "", err
		}
		if reply.Truncated || strings.TrimSpace(reply.Text) == "" {
			return "", errors.New(uiText("模型未返回完整的识图结果"))
		}
		return reply.Text, nil
	}
	prompt, err := cliUserPrompt(messages, true)
	if err != nil {
		return "", err
	}
	return settings.recognizeImageWithAI(ctx, prompt, imageToVivaBitmap(pixelImage), system)
}

func writeCLIImage(job string, picture []byte) (string, error) {
	path := filepath.Join(job, "clipboard-image.png")
	return path, os.WriteFile(path, picture, 0600)
}
