package editor

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitWorkspaceRepository struct {
	root, head, tracking, aheadBehind string
	operation                         string
	recent                            []string
	remotes                           []string
	branches                          []gitBranchRef
	detached                          bool
	issue                             string
}

func (repo gitWorkspaceRepository) canSync(action gitAction) bool {
	if repo.root == "" {
		return false
	}
	if action == gitFetch {
		return len(repo.remotes) > 0
	}
	return repo.head != "" && !repo.detached && repo.tracking != "" && repo.aheadBehind != "<>" && repo.operation == ""
}

type gitWorkspaceState struct {
	open, focus, refresh   bool
	common                 bool
	root, kind             string
	query                  ui.Field
	queryText              string
	highlight              int
	branches, repositories ui.ListState
	roots, catalogRoots    []string
	data                   []gitWorkspaceRepository
	commonRefs             map[string]int
	request                *ui.EffectState[[]gitWorkspaceRepository, int]
	task                   *gitReferenceDialog
	confirm                *gitBranchActionDialog
	branchMenu             string
	branchMenuOpen         bool
}

func readGitWorkspaceRepository(ctx context.Context, git, root string) gitWorkspaceRepository {
	result := gitWorkspaceRepository{root: root}
	output, err := runGitCommand(ctx, git, root, "for-each-ref",
		"--format=%(HEAD)%00%(refname)%00%(symref)%00%(upstream)%00%(upstream:trackshort)",
		"refs/heads", "refs/remotes")
	if err != nil {
		result.issue = err.Error()
		return result
	}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "\x00")
		if len(fields) != 5 || fields[2] != "" {
			continue
		}
		ref, upstream := fields[1], fields[3]
		name := strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/remotes/")
		result.branches = append(result.branches, gitBranchRef{name: name, ref: ref, upstream: upstream})
		if fields[0] == "*" {
			result.head = name
			result.tracking = strings.TrimPrefix(upstream, "refs/remotes/")
			result.aheadBehind = fields[4]
		}
	}
	if result.head == "" {
		if head, err := runGitCommand(ctx, git, root, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil {
			result.head = strings.TrimSpace(head)
		} else if commit, err := runGitCommand(ctx, git, root, "rev-parse", "--short", "HEAD"); err == nil {
			result.head, result.detached = strings.TrimSpace(commit), true
		}
	}
	if remotes, err := runGitCommand(ctx, git, root, "remote"); err == nil {
		result.remotes = strings.Fields(remotes)
	}
	result.operation = gitBranchOperation(ctx, git, root)
	if log, err := runGitCommand(ctx, git, root, "reflog", "-n", "35", "--format=%gs", "HEAD"); err == nil {
		for line := range strings.SplitSeq(log, "\n") {
			if line, ok := strings.CutPrefix(line, "checkout: moving from "); ok {
				_, name, ok := strings.Cut(line, " to ")
				if ok && !slices.Contains(result.recent, name) {
					result.recent = append(result.recent, name)
				}
			}
		}
	}
	return result
}

func readGitWorkspace(ctx context.Context, roots []string) ([]gitWorkspaceRepository, error) {
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return nil, err
	}
	var pending sync.WaitGroup
	workers := make(chan struct{}, 4)
	output := make([]gitWorkspaceRepository, len(roots))
	for i, root := range roots {
		pending.Go(func() {
			select {
			case <-ctx.Done():
				return
			case workers <- struct{}{}:
			}
			defer func() { <-workers }()
			read, cancel := context.WithTimeout(ctx, 7*time.Second)
			defer cancel()
			output[i] = readGitWorkspaceRepository(read, git, root)
		})
	}
	pending.Wait()
	return output, ctx.Err()
}

func (m *editorApp) updateGitWorkspace(c ui.C) {
	state := &m.workspaceToolbar.git
	project := m.currentToolbarProject()
	roots := m.tools.repositories.byProject[project]
	if len(roots) == 0 && strings.EqualFold(m.tools.git.snapshot.root, project) && project != "" {
		roots = []string{project}
	}
	if !slices.Equal(roots, state.roots) {
		state.roots = slices.Clone(roots)
		if !slices.Contains(state.roots, state.root) {
			state.selectRepository("")
		}
		if len(roots) < 2 {
			state.common = false
		}
		state.setRepositories(state.data)
	}
	var catalogRoots []string
	for _, directory := range m.projectDirectories() {
		for _, root := range m.tools.repositories.byProject[directory] {
			if !slices.Contains(catalogRoots, root) {
				catalogRoots = append(catalogRoots, root)
			}
		}
	}
	if len(roots) == 1 && !slices.Contains(catalogRoots, roots[0]) {
		catalogRoots = append(catalogRoots, roots[0])
	}
	if !slices.Equal(catalogRoots, state.catalogRoots) {
		state.catalogRoots = catalogRoots
		state.refresh = true
	}
	if state.root == "" && len(roots) > 0 {
		candidate := ""
		if m.active != nil {
			candidate = m.gitRepositoryAt(m.active.doc.path)
		}
		if !slices.Contains(roots, candidate) && slices.Contains(roots, m.tools.git.directory) {
			candidate = m.tools.git.directory
		}
		if !slices.Contains(roots, candidate) {
			candidate = roots[0]
		}
		state.selectRepository(candidate)
	}
	if state.refresh {
		state.refresh = false
		state.request = nil
		if len(catalogRoots) == 0 {
			state.setRepositories(nil)
		} else {
			targets := slices.Clone(catalogRoots)
			state.request = ui.NewEffect[[]gitWorkspaceRepository, int](func(ctx context.Context) ([]gitWorkspaceRepository, error) {
				return readGitWorkspace(ctx, targets)
			})
		}
	}
	if state.request != nil {
		ui.Effect(c, state.request, 0)
		if data, err, done := state.request.Take(); done {
			state.request = nil
			if err == nil {
				state.setRepositories(data)
			} else {
				var failures []gitWorkspaceRepository
				for _, root := range state.catalogRoots {
					failures = append(failures, gitWorkspaceRepository{root: root, issue: err.Error()})
				}
				state.setRepositories(failures)
			}
		}
	}
}

func (s *gitWorkspaceState) selectRepository(root string) {
	if strings.EqualFold(s.root, root) {
		return
	}
	s.root = root
	s.highlight = 0
	s.branchMenu = ""
	s.branches = ui.ListState{}
}

func (s *gitWorkspaceState) setRepositories(data []gitWorkspaceRepository) {
	s.data = data
	s.commonRefs = make(map[string]int)
	for _, repo := range data {
		if !slices.Contains(s.roots, repo.root) {
			continue
		}
		for _, branch := range repo.branches {
			s.commonRefs[branch.ref]++
		}
	}
}

func (s *gitWorkspaceState) repository(path string) gitWorkspaceRepository {
	if i := slices.IndexFunc(s.data, func(repo gitWorkspaceRepository) bool { return strings.EqualFold(repo.root, path) }); i >= 0 {
		return s.data[i]
	}
	return gitWorkspaceRepository{root: path}
}

func (s *gitWorkspaceState) matches(text string) bool {
	return strings.Contains(strings.ToLower(text), s.queryText) || strings.Contains(strings.ToLower(uiText(text)), s.queryText)
}

func (s *gitWorkspaceState) visibleBranches(repo gitWorkspaceRepository) []gitBranchRef {
	var result []gitBranchRef
	for _, branch := range repo.branches {
		if s.kind == "local" && branch.remote() || s.kind == "remote" && !branch.remote() ||
			s.kind == "recent" && (branch.remote() || !slices.Contains(repo.recent, branch.name)) ||
			!strings.Contains(strings.ToLower(branch.name), s.queryText) {
			continue
		}
		if s.common && s.commonRefs[branch.ref] != len(s.roots) {
			continue
		}
		result = append(result, branch)
	}
	slices.SortStableFunc(result, func(a, b gitBranchRef) int {
		current := func(ref gitBranchRef) bool { return !ref.remote() && ref.name == repo.head }
		if current(a) {
			if current(b) {
				return 0
			}
			return -1
		}
		if current(b) {
			return 1
		}
		if s.kind == "recent" {
			return slices.Index(repo.recent, a.name) - slices.Index(repo.recent, b.name)
		}
		return 0
	})
	return result
}
