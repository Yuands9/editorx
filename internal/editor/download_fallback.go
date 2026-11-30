package editor

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/vivaui/viva/ui"
)

type downloadFallback struct {
	probe *ui.EffectState[bool, int]
	open  bool
}

func githubUnavailable(err error) bool {
	var accessError *githubUpdateResponseError
	var networkError *url.Error
	if errors.As(err, &accessError) {
		return accessError.status == http.StatusUnauthorized ||
			accessError.status == http.StatusForbidden ||
			accessError.status == http.StatusTooManyRequests ||
			accessError.status == http.StatusUnavailableForLegalReasons ||
			accessError.status >= http.StatusInternalServerError
	}
	return errors.As(err, &networkError) && !errors.Is(err, context.Canceled)
}

func probeGitHubDownload(ctx context.Context, client *http.Client, address string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return false, err
	}
	request.Header.Set("Range", "bytes=0-0")
	request.Header.Set("User-Agent", applicationName)
	response, err := client.Do(request)
	if err != nil {
		return false, err
	}
	_ = response.Body.Close()
	if response.StatusCode == http.StatusOK || response.StatusCode == http.StatusPartialContent {
		return true, nil
	}
	return false, &githubUpdateResponseError{status: response.StatusCode}
}

func (m *editorApp) openTodoXGitHubDownload() {
	state := &m.todoXDownload
	if state.probe != nil {
		return
	}
	client := editorUpdateHTTP
	state.probe = ui.NewEffect[bool, int](func(ctx context.Context) (bool, error) {
		return probeGitHubDownload(ctx, client, todoxGitHubRelease+"/download/TodoX.exe")
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) downloadFallbackDialog(c ui.C) {
	state := &m.todoXDownload
	if state.probe != nil {
		ui.Effect(c.Part("probe"), state.probe, 0)
		if _, err, ready := state.probe.Take(); ready {
			state.probe = nil
			if githubUnavailable(err) {
				m.todoX.open = false
				state.open = true
			} else {
				m.openReleasePage(todoxGitHubRelease)
			}
		}
	}
	if !state.open {
		return
	}
	ui.ModalWith(c, &state.open, "TodoX", ui.ModalSpec{Width: 420}, func() {
		ui.Wrap(c, uiText("GitHub 下载暂时不可用。")).FillWidth()
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			state.open = false
		}
		if ui.Button(c.Part("mirror"), uiText("从 CNB 下载")).Clicked() {
			state.open = false
			c.After(func() { m.openReleasePage(todoxCNBRelease) })
		}
	})
}
