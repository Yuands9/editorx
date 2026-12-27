package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strings"

	"golang.org/x/net/html"
)

func fetchEditorReleaseDigest(ctx context.Context, client *http.Client, latestPage, current string, release *editorRelease) error {
	tag := strings.TrimPrefix(release.Page, editorRepositoryURL+"/releases/tag/")
	endpoint := strings.TrimSuffix(latestPage, "/latest") + "/expanded_assets/" + tag
	page, err := fetchUpdateHTML(ctx, client, endpoint, current)
	if err != nil {
		return err
	}
	packageName := updateExecutable
	if manualPlatformUpdates {
		packageName = "EditorX-macos-" + runtime.GOARCH + ".zip"
	}
	download, err := url.Parse(editorRepositoryURL + "/releases/download/" + tag + "/" + packageName)
	if err != nil {
		return err
	}
	otherPlatform, found := false, false
	for row := range page.Descendants() {
		if row.Type != html.ElementNode || row.Data != "li" {
			continue
		}
		var hasDownload bool
		var digest string
		for node := range row.Descendants() {
			switch node.Data {
			case "a":
				address := updateHTMLAttribute(node, "href")
				hasDownload = hasDownload || address == download.Path || address == download.String()
				path := strings.TrimPrefix(address, editorRepositoryURL)
				if strings.HasPrefix(path, "/Yuands9/editorx/releases/download/"+tag+"/EditorX") {
					otherPlatform = true
				}
			case "clipboard-copy":
				digest = updateHTMLAttribute(node, "value")
			}
		}
		found = found || hasDownload
		if hasDownload && (manualPlatformUpdates || release.setDownload(digest, 0)) {
			return nil
		}
	}
	if !found && otherPlatform {
		*release = editorRelease{Pending: true, pendingVersion: release.Version}
		return nil
	}
	return fmt.Errorf(uiText("公开发布页没有可校验的 %s"), updateExecutable)
}

func fetchCNBEditorRelease(ctx context.Context, client *http.Client, current string, release editorRelease) (editorRelease, error) {
	const tagPrefix = officialCNBRepository + "/-/releases/tag/"
	const assetPrefix = "/yuands9/editorx/-/releases/download/"
	var err error
	if release.Version == "" {
		release, err = fetchEditorReleaseRedirect(ctx, client, officialCNBRepository+"/-/badge/release.link", tagPrefix, current)
		if err != nil {
			return editorRelease{}, err
		}
	}
	tag := strings.TrimPrefix(release.Page, editorRepositoryURL+"/releases/tag/")
	page, err := fetchUpdateHTML(ctx, client, tagPrefix+tag, current)
	if err != nil {
		return editorRelease{}, err
	}
	for node := range page.Descendants() {
		if node.Type != html.ElementNode || node.Data != "script" ||
			updateHTMLAttribute(node, "id") != "__NEXT_DATA__" || node.FirstChild == nil {
			continue
		}
		// CNB 在公开发布页的初始数据中提供发布状态和附件校验信息。
		var data struct {
			Props struct {
				PageProps struct {
					ReleasesDetailData struct {
						Release struct {
							TagRef, Body          string
							IsPrerelease, IsDraft bool
							Assets                []struct {
								Name, Path, HashAlgo, HashValue string
								SizeInByte                      int64
							}
						}
					}
				}
			}
		}
		if err := json.Unmarshal([]byte(node.FirstChild.Data), &data); err != nil {
			return editorRelease{}, err
		}
		record := data.Props.PageProps.ReleasesDetailData.Release
		if record.TagRef != "refs/tags/"+tag || record.IsDraft || record.IsPrerelease {
			return editorRelease{}, errors.New(uiText("CNB 没有提供对应的公开稳定版本"))
		}
		if release.comparison > 0 && editorPlatformPending(record.Body, runtime.GOOS, runtime.GOARCH) {
			return editorRelease{Pending: true, pendingVersion: release.Version}, nil
		}
		if manualPlatformUpdates {
			release.CNB, release.PageOnly = true, true
			release.Notes = editorReleaseNotes(record.Body)
			return release, nil
		}
		for _, asset := range record.Assets {
			if asset.Name == updateExecutable && asset.Path == assetPrefix+tag+"/"+updateExecutable &&
				asset.SizeInByte > 0 && release.setDownload(asset.HashAlgo+":"+asset.HashValue, asset.SizeInByte) {
				release.CNB = true
				release.Notes = editorReleaseNotes(record.Body)
				return release, nil
			}
		}
		break
	}
	return editorRelease{}, fmt.Errorf(uiText("CNB 发布页没有可校验的 %s"), updateExecutable)
}

func fetchUpdateHTML(ctx context.Context, client *http.Client, endpoint, current string) (*html.Node, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", applicationName+"/"+current)
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(uiText("公开发布页返回 HTTP %d"), response.StatusCode)
	}
	return html.Parse(io.LimitReader(response.Body, 2<<20))
}

func updateHTMLAttribute(node *html.Node, name string) string {
	for _, attribute := range node.Attr {
		if attribute.Key == name {
			return attribute.Val
		}
	}
	return ""
}
