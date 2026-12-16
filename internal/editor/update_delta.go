package editor

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Yuands9/editorx/internal/updatedelta"
)

func downloadEditorUpgrade(ctx context.Context, official, mirror *http.Client, repository string, release editorRelease, current, target string, progress *dictionaryProgress) error {
	if err := tryEditorDelta(ctx, official, mirror, repository, release, current, target, progress); err == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		os.Remove(target)
		return err
	}
	progress.received.Store(0)
	progress.total.Store(release.Size)
	progress.notified = 0
	return downloadPreferredEditorUpdate(ctx, official, mirror, repository, release, target, progress)
}

func tryEditorDelta(ctx context.Context, official, mirror *http.Client, repository string, release editorRelease, current, target string, progress *dictionaryProgress) error {
	base, err := os.Open(current)
	if err != nil {
		return err
	}
	defer base.Close()
	info, err := base.Stat()
	if err != nil {
		return err
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, base); err != nil {
		return err
	}
	name := updatedelta.Filename(updateExecutable, [sha256.Size]byte(digest.Sum(nil)))
	if repository == "" && release.CNB {
		repository = officialCNBRepository
	}
	if endpoint := cnbReleaseAsset(repository, release); endpoint != "" {
		if err := receiveEditorDelta(ctx, mirror, endpoint, name, release, base, info.Size(), target, progress); err == nil {
			return nil
		}
	}
	return receiveEditorDelta(ctx, official, release.Download, name, release, base, info.Size(), target, progress)
}

func receiveEditorDelta(ctx context.Context, client *http.Client, download, name string, release editorRelease, base io.ReaderAt, baseSize int64, target string, progress *dictionaryProgress) error {
	prefix, ok := strings.CutSuffix(download, "/"+updateExecutable)
	if !ok {
		return errors.New("invalid update asset address")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, prefix+"/"+name, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept-Encoding", "identity")
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	limit := int64(maxUpdateBytes)
	if release.Size > 0 {
		limit = release.Size
	}
	if response.StatusCode != http.StatusOK || response.ContentLength >= limit || response.ContentLength == 0 {
		return errors.New("incremental update is unavailable")
	}
	progress.received.Store(0)
	progress.total.Store(max(0, response.ContentLength))
	progress.notified = 0
	file, err := os.OpenFile(target, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	digest := sha256.New()
	patch := io.TeeReader(io.LimitReader(response.Body, limit), progress)
	size, err := updatedelta.Apply(io.MultiWriter(file, digest), base, baseSize, patch, limit)
	if err != nil {
		return err
	}
	if (release.Size != 0 && size != release.Size) || [sha256.Size]byte(digest.Sum(nil)) != release.Checksum {
		return errors.New(uiText("更新文件的大小或 SHA-256 校验失败"))
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return validateEditorUpdate(ctx, target)
}
