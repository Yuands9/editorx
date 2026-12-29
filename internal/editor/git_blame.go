package editor

import (
	"context"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

const (
	gitBlameMaxBytes = 2 << 20
	gitBlameMaxLines = 40_000
	gitBlameRefresh  = 15 * time.Second
)

type gitBlameSource struct {
	tab      *editorTab
	path     string
	revision uint64
	diskHash [32]byte
}

type gitBlameResult struct {
	root, path string
	hashes     []string
	head       string
	lines      []string
}

type gitBlameState struct {
	source  gitBlameSource
	result  gitBlameResult
	request *ui.EffectState[gitBlameResult, int]
	next    time.Time
}

func gitBlameEligible(tab *editorTab) bool {
	return historyEditableTab(tab) && tab.doc.path != "" && len(tab.source.text.CommittedString()) <= gitBlameMaxBytes
}

func (m *editorApp) updateGitBlame(c ui.C) {
	state, tab := &m.ide.gitBlame, m.active
	if m.editorPrefs.DisableGitLineHistory || !gitBlameEligible(tab) {
		state.clearAnnotations()
		*state = gitBlameState{}
		return
	}
	now := time.Now()
	source := gitBlameSource{tab: tab, path: tab.doc.path, revision: tab.source.text.TrackEdits(), diskHash: tab.doc.diskHash}
	if source != state.source {
		delay := time.Duration(0)
		if state.source.tab == tab {
			delay = 400 * time.Millisecond
		}
		state.clearAnnotations()
		*state = gitBlameState{source: source, next: now.Add(delay)}
	}
	if state.request != nil {
		ui.Effect(c, state.request, 0)
		if result, _, ready := state.request.Take(); ready {
			state.result, state.request, state.next = result, nil, now.Add(gitBlameRefresh)
		}
	}
	if state.request == nil && !now.Before(state.next) {
		doc, value := tab.doc, tab.source.text.CommittedString()
		previous := state.result
		state.request = ui.NewEffect[gitBlameResult, int](func(ctx context.Context) (gitBlameResult, error) {
			return readGitBlame(ctx, doc, value, previous)
		})
		ui.Effect(c, state.request, 0)
	}
	if state.request == nil && c.Canvas() != nil {
		c.Canvas().RequestFrameIn(max(time.Millisecond, state.next.Sub(now)))
	}
}

func readGitBlame(ctx context.Context, doc document, value string, previous gitBlameResult) (gitBlameResult, error) {
	lineCount := strings.Count(value, "\n") + 1
	if lineCount > gitBlameMaxLines {
		return gitBlameResult{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return gitBlameResult{}, err
	}
	dir := filepath.Dir(doc.path)
	root, err := gitRepositoryRoot(ctx, git, dir)
	if err != nil || root == "" {
		return gitBlameResult{}, err
	}
	relative, inside := aiRelativeTo(root, doc.path)
	if !inside {
		return gitBlameResult{}, nil
	}
	head, err := runGitCommand(ctx, git, root, "rev-parse", "HEAD")
	if err != nil {
		return gitBlameResult{}, err
	}
	if head == previous.head {
		return previous, nil
	}
	data, err := doc.fileBytes(value)
	if err != nil {
		return gitBlameResult{}, err
	}
	output, err := runGitCommandInput(ctx, git, root, string(data), 8<<20,
		"blame", "--incremental", "--encoding=UTF-8", "--contents", "-", "--", filepath.ToSlash(relative))
	if err != nil {
		return gitBlameResult{head: head}, err
	}
	hashes := make([]string, lineCount)
	return gitBlameResult{head: head, root: root, path: filepath.ToSlash(relative), hashes: hashes, lines: parseGitBlame(output, lineCount, hashes)}, nil
}

type gitBlameCommit struct {
	author, summary string
	when            int64
}

func parseGitBlame(output string, count int, hashes ...[]string) []string {
	lines := make([]string, count)
	commits := map[string]gitBlameCommit{}
	labels := map[string]string{}
	var hash string
	var first, length int
	var commit gitBlameCommit
	for line := range strings.SplitSeq(output, "\n") {
		key, value, _ := strings.Cut(line, " ")
		switch key {
		case "author":
			commit.author = strings.TrimSpace(value)
		case "author-time":
			commit.when, _ = strconv.ParseInt(value, 10, 64)
		case "summary":
			commit.summary = strings.TrimSpace(value)
		case "filename":
			if hash == "" {
				continue
			}
			commits[hash] = commit
			if strings.Trim(hash, "0") != "" && commit.author != "" && commit.when != 0 {
				label := labels[hash]
				if label == "" {
					label = time.Unix(commit.when, 0).Local().Format("2006-01-02 15:04") + "  ·  " + commit.author + "  ·  " + commit.summary
					labels[hash] = label
				}
				for i := first; i < min(count, first+length); i++ {
					lines[i] = label
					if len(hashes) > 0 {
						hashes[0][i] = hash
					}
				}
			}
			hash = ""
		default:
			if len(key) != 40 && len(key) != 64 {
				continue
			}
			fields := strings.Fields(value)
			if len(fields) != 3 {
				continue
			}
			start, _ := strconv.Atoi(fields[1])
			n, _ := strconv.Atoi(fields[2])
			if start < 1 || start > count || n < 1 || n > count {
				continue
			}
			hash, first, length, commit = key, start-1, n, commits[key]
		}
	}
	return lines
}

func (state *gitBlameState) clearAnnotations() {
	if tab := state.source.tab; tab != nil {
		tab.source.view.Snapshot.LineAnnotations = nil
	}
}

func (m *editorApp) gitBlameLines(tab *editorTab) []string {
	if m.ide == nil || m.editorPrefs.DisableGitLineHistory || tab != m.ide.gitBlame.source.tab ||
		tab.doc.path != m.ide.gitBlame.source.path || tab.source.text.TrackEdits() != m.ide.gitBlame.source.revision {
		return nil
	}
	return m.ide.gitBlame.result.lines
}

func (m *editorApp) openGitBlameCommit(tab *editorTab, line int) bool {
	if line < 0 || line >= len(m.gitBlameLines(tab)) {
		return false
	}
	r := m.ide.gitBlame.result
	if line >= len(r.hashes) || r.hashes[line] == "" {
		return false
	}
	hash := r.hashes[line]
	m.openGitReport(gitOperationNotice{root: r.root, report: &gitSyncReport{head: hash, revision: hash, kind: gitNoticeCommit, branch: r.path}})
	m.gitActivity.report.logQuery.previewPath = r.path
	return true
}
