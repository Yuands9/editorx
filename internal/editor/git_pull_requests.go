package editor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const gitHubHost = "github.com"
const gitCNBHost = "cnb.cool"
const gitHostingPageSize = 30

type gitHostingClient struct {
	host, repo, token string
	transport         http.RoundTripper
}
type gitHostedRepository struct {
	FullName string `json:"full_name"`
	Path     string
}
type gitHostedPull struct {
	Number      json.Number
	Title, Body string
	Head, Base  struct{ Ref, SHA string }
}
type gitHostedFile struct {
	Filename, Patch, Status string
	Additions, Deletions    int
}
type gitHostedComment struct {
	Body, Path, Side string
	Line             int
	EndLine          int    `json:"end_line"`
	EndSide          string `json:"end_side"`
	User, Author     struct{ Login, Username, Nickname string }
}
type gitHostedReview struct {
	ID           json.Number
	Body, State  string
	User, Author struct{ Login, Username, Nickname string }
}
type gitHostingPage struct {
	repos    []gitHostedRepository
	pulls    []gitHostedPull
	files    []gitHostedFile
	comments []gitHostedComment
	reviews  []gitHostedReview
}
type gitReviewLine struct {
	text, side string
	number     int
}
type gitLineFeedback struct {
	Body        string `json:"body"`
	Path        string `json:"path"`
	Line        int    `json:"line,omitempty"`
	Side        string `json:"side,omitempty"`
	SubjectType string `json:"subject_type,omitempty"`
	StartLine   int    `json:"start_line,omitempty"`
	StartSide   string `json:"start_side,omitempty"`
	EndLine     int    `json:"end_line,omitempty"`
	EndSide     string `json:"end_side,omitempty"`
}
type gitReviewFeedback struct {
	CommitID string            `json:"commit_id,omitempty"`
	Event    string            `json:"event"`
	Body     string            `json:"body,omitempty"`
	Comments []gitLineFeedback `json:"comments,omitempty"`
}

func (c gitHostingClient) endpoint(section, number string, page int) (string, error) {
	github := c.host == gitHubHost
	if !github && c.host != gitCNBHost {
		return "", errors.New(uiText("暂不支持此远程仓库的网页链接"))
	}
	base := "https://api." + c.host
	query := "?page=" + strconv.Itoa(max(1, page)) + "&page_size=30"
	if github {
		query = "?page=" + strconv.Itoa(max(1, page)) + "&per_page=30"
	}
	if section == "repos" {
		return base + "/user/repos" + query, nil
	}
	parts := strings.Split(c.repo, "/")
	if len(parts) < 2 || github && len(parts) != 2 {
		return "", errors.New(uiText("请先选择远程仓库"))
	}
	for i, part := range parts {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "\\?#%\r\n") {
			return "", errors.New(uiText("请先选择远程仓库"))
		}
		parts[i] = url.PathEscape(part)
	}
	repo := strings.Join(parts, "/")
	if github {
		base += "/repos/" + repo + "/pulls"
	} else {
		base += "/" + repo + "/-/pulls"
	}
	if section == "pulls" {
		return base + query + "&state=open", nil
	}
	if n, err := strconv.ParseUint(number, 10, 64); err != nil || n == 0 {
		return "", errors.New(uiText("请选择合并请求"))
	}
	base += "/" + number
	switch section {
	case "detail":
		return base, nil
	case "files":
		if !github {
			return base + "/files", nil
		}
	case "reviews", "comments":
	case "submit":
		return base + "/reviews", nil
	default:
		return "", errors.New(uiText("请选择合并请求"))
	}
	return base + "/" + section + query, nil
}

// Tokens live only in the current dialog and are sent to a fixed service origin.
// Never include raw HTTP error bodies, headers or redirects in diagnostics.
func (c gitHostingClient) request(ctx context.Context, section, number string, page int, feedback *gitReviewFeedback) ([]byte, error) {
	address, err := c.endpoint(section, number, page)
	if err != nil {
		return nil, err
	}
	method := http.MethodGet
	var body []byte
	if feedback != nil {
		if section != "submit" {
			return nil, errors.New(uiText("请选择合并请求"))
		}
		method = http.MethodPost
		body, err = json.Marshal(feedback)
		if err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	req.Header.Set("Accept", "application/json")
	if feedback != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{Transport: c.transport, Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New(uiText("访问托管平台失败，请检查网络"))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf(uiText("托管平台返回 HTTP %d，请检查访问令牌、权限和请求状态"), resp.StatusCode)
	}
	if feedback != nil {
		return nil, nil
	}
	const limit = 8 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, errors.New(uiText("差异过大，请在网页查看"))
	}
	return data, nil
}

func (c gitHostingClient) load(ctx context.Context, section, number string, page int) (gitHostingPage, error) {
	var result gitHostingPage
	data, err := c.request(ctx, section, number, page, nil)
	if err != nil {
		return result, err
	}
	switch section {
	case "repos":
		err = json.Unmarshal(data, &result.repos)
	case "pulls":
		err = json.Unmarshal(data, &result.pulls)
	case "files":
		err = json.Unmarshal(data, &result.files)
	case "comments":
		err = json.Unmarshal(data, &result.comments)
	case "reviews":
		err = json.Unmarshal(data, &result.reviews)
	}
	return result, err
}

func (c gitHostingClient) submit(ctx context.Context, pull gitHostedPull, event, body, path string, line gitReviewLine) error {
	if c.token == "" || pull.Head.SHA == "" || strings.TrimSpace(body) == "" {
		return errors.New(uiText("请填写访问令牌和审阅意见"))
	}
	if event != "comment" && event != "approve" && event != "request_changes" {
		return errors.New(uiText("请选择审阅操作"))
	}
	number := pull.Number.String()
	raw, err := c.request(ctx, "detail", number, 0, nil)
	if err != nil {
		return err
	}
	var live gitHostedPull
	if err := json.Unmarshal(raw, &live); err != nil {
		return err
	}
	if live.Head.SHA != pull.Head.SHA || live.Base.SHA != pull.Base.SHA || live.Number != pull.Number {
		return errors.New(uiText("合并请求已更新，请重新审阅"))
	}
	feedback := gitReviewFeedback{Event: event, Body: body}
	if c.host == gitHubHost {
		feedback.CommitID = pull.Head.SHA
		feedback.Event = strings.ToUpper(event)
	}
	if line.number > 0 {
		if path == "" || line.side != "left" && line.side != "right" {
			return errors.New(uiText("请重新选择差异行"))
		}
		comment := gitLineFeedback{Body: body, Path: path}
		if c.host == gitHubHost {
			comment.Line, comment.Side = line.number, strings.ToUpper(line.side)
		} else {
			comment.SubjectType = "line"
			comment.StartLine, comment.EndLine = line.number, line.number
			comment.StartSide, comment.EndSide = line.side, line.side
		}
		feedback.Body = ""
		feedback.Comments = []gitLineFeedback{comment}
	}
	_, err = c.request(ctx, "submit", number, 0, &feedback)
	return err
}

func gitHostedLines(patch string) []gitReviewLine {
	var rows []gitReviewLine
	left, right := 0, 0
	for text := range strings.SplitSeq(patch, "\n") {
		row := gitReviewLine{text: text}
		if strings.HasPrefix(text, "@@ ") {
			fields := strings.Fields(text)
			if len(fields) >= 4 {
				left, _, _ = gitPatchRange(fields[1], '-')
				right, _, _ = gitPatchRange(fields[2], '+')
			}
		} else if strings.HasPrefix(text, "-") {
			row.side, row.number = "left", left
			left++
		} else if strings.HasPrefix(text, "+") {
			row.side, row.number = "right", right
			right++
		} else if strings.HasPrefix(text, " ") {
			row.side, row.number = "right", right
			left++
			right++
		}
		rows = append(rows, row)
	}
	return rows
}
