package editor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"syscall"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
)

const imageOCRWorker = `
import sys
from tesserocr import OEM, PSM, PyTessBaseAPI

width, height = map(int, sys.argv[1:3])
pixels = sys.stdin.buffer.read()
if len(pixels) != width * height:
    raise ValueError("Incomplete image")
with PyTessBaseAPI(path="tessdata", lang="chi_sim+eng", oem=OEM.LSTM_ONLY, psm=PSM.AUTO) as engine:
    engine.SetImageBytes(pixels, width, height, 1, width)
    engine.SetSourceResolution(160)
    sys.stdout.buffer.write(engine.GetUTF8Text().encode("utf-8"))
`

func recognizeImageText(ctx context.Context, directory string, bitmap gfx.Bitmap) (string, error) {
	pixels, width, height, err := imageOCRPixels(ctx, bitmap)
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	path := offlineComponentPath(directory, imageOCRComponent)
	command := exec.CommandContext(ctx, filepath.Join(path, "python.exe"), "-I", "-B", "-c", imageOCRWorker, strconv.Itoa(width), strconv.Itoa(height))
	command.Dir = path
	command.Env = append(command.Environ(), "OMP_THREAD_LIMIT=2")
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000 | 0x00004000}
	command.WaitDelay = 2 * time.Second
	command.Stdin = bytes.NewReader(pixels)
	stdout, stderr := aiCLICapture{limit: 256 << 10}, aiCLICapture{limit: 8192}
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		detail := strings.TrimSpace(stderr.String())
		if index := strings.LastIndexByte(detail, '\n'); index >= 0 {
			detail = strings.TrimSpace(detail[index+1:])
		}
		if detail != "" {
			return "", fmt.Errorf(uiText("OCR 引擎运行失败：%s"), detail)
		}
		return "", fmt.Errorf(uiText("OCR 引擎运行失败：%w"), err)
	}

	// Run waits until Python, Tesseract and the models have left memory.
	output := strings.TrimSpace(stdout.String())
	if stdout.overflow || !utf8.ValidString(output) || strings.ContainsRune(output, 0) {
		return "", errors.New(uiText("识别结果过长或无效，请尝试较小的图片"))
	}
	return output, nil
}
