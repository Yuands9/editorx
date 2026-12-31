package editor

import (
	"context"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitWorkspaceRepository struct {
	sources                           map[string]gitFetchSource
	root, head, tracking, aheadBehind string
	operation                         string
	ahead, behind                     int
	upstreamGone                      bool
	recent                            []string
	remotes                           []string
	branches                          []gitBranchRef
	detached                          bool
	issue                             string
	readAt                            time.Time
}

func (repo gitWorkspaceRepository) canSync(action gitAction) bool {
	if repo.root == "" {
		return false
	}
	if action == gitFetch {
		return len(repo.remotes) > 0
	}
	return repo.head != "" && !repo.detached && repo.tracking != "" && !repo.upstreamGone && repo.operation == ""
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
	pending                map[string]*gitStatus
	reading                []string
	data                   []gitWorkspaceRepository
	commonRefs             map[string]int
	request                *ui.EffectState[[]gitWorkspaceRepository, int]
	task                   *gitReferenceDialog
	confirm                *gitBranchActionDialog
	branchMenu             string
	branchMenuOpen         bool
	moreActionsOpen        bool
	favorites              map[string][]string
	closedPrefixes         map[string]bool
}

func readGitWorkspaceRepository(ctx context.Context, git, root string, status *gitStatus) gitWorkspaceRepository {
	result := gitWorkspaceRepository{root: root}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var reads sync.WaitGroup
	var remotes, operation, log, pushDefault string
	if status != nil {
		result.remotes, operation = status.remotes, status.operation
		result.sources = status.sources
	} else {
		reads.Go(func() {
			remotes, _ = runGitCommand(ctx, git, root, "remote", "-v")
		})
		reads.Go(func() {
			operation = gitBranchOperation(ctx, git, root)
		})
	}
	reads.Go(func() {
		log, _ = runGitCommand(ctx, git, root, "reflog", "-n", "35", "--format=%gs", "HEAD")
	})
	reads.Go(func() {
		pushDefault = readGitPushDefault(ctx, git, root)
	})
	output, err := runGitCommand(ctx, git, root, "for-each-ref",
		"--format=%(HEAD)%00%(refname)%00%(symref)%00%(upstream:track)%00"+gitUpstreamFormat+"%00"+gitPushMappingFormat,
		"refs/heads", "refs/remotes")
	if err != nil {
		cancel()
		reads.Wait()
		result.issue = err.Error()
		return result
	}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "\x00")
		if len(fields) != 10 || fields[2] != "" {
			continue
		}
		ref, upstream := fields[1], fields[4]
		name := strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/remotes/")
		result.branches = append(result.branches, gitBranchRef{name: name, ref: ref, upstream: upstream,
			mapping: gitUpstream{upstream, fields[5], fields[6]}, push: gitUpstream{fields[7], fields[8], fields[9]}})
		if fields[0] == "*" {
			result.head = name
			result.tracking = strings.TrimPrefix(upstream, "refs/remotes/")
			result.upstreamGone = fields[3] == "[gone]"
			for _, count := range strings.Split(strings.Trim(fields[3], "[]"), ", ") {
				switch kind, value, _ := strings.Cut(count, " "); kind {
				case "ahead":
					result.ahead, _ = strconv.Atoi(value)
				case "behind":
					result.behind, _ = strconv.Atoi(value)
				}
			}
			if result.behind > 0 {
				result.aheadBehind = "<"
			}
			if result.ahead > 0 {
				result.aheadBehind += ">"
			}
		}
	}
	if result.head == "" {
		if head, err := runGitCommand(ctx, git, root, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil {
			result.head = strings.TrimSpace(head)
		} else if commit, err := runGitCommand(ctx, git, root, "rev-parse", "--short", "HEAD"); err == nil {
			result.head, result.detached = strings.TrimSpace(commit), true
		}
	}
	reads.Wait()
	for i := range result.branches {
		result.branches[i].pushDefault = pushDefault
	}
	if status == nil {
		result.remotes, result.sources = gitRemoteSources(remotes)
	}
	result.operation = operation
	for line := range strings.SplitSeq(log, "\n") {
		if line, ok := strings.CutPrefix(line, "checkout: moving from "); ok {
			_, name, ok := strings.Cut(line, " to ")
			if ok && !slices.Contains(result.recent, name) {
				result.recent = append(result.recent, name)
			}
		}
	}
	return result
}

func readGitWorkspace(ctx context.Context, roots []string, statuses map[string]*gitStatus) ([]gitWorkspaceRepository, error) {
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
			output[i] = readGitWorkspaceRepository(read, git, root, statuses[strings.ToLower(root)])
			output[i].readAt = time.Now()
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
	rootsChanged := !slices.Equal(roots, state.roots)
	if rootsChanged {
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
	state.updateCatalogRoots(catalogRoots)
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
	for _, root := range roots {
		cached := state.repository(root)
		if !slices.Contains(state.reading, root) && (cached.readAt.IsZero() || (rootsChanged || state.open) && time.Since(cached.readAt) >= gitStatusRefreshInterval) {
			state.refreshRepository(root, nil)
		}
	}
	if state.request == nil && state.refresh {
		targets := state.takeRefreshRoots()
		if len(targets) > 0 {
			statuses := state.pending
			state.pending = nil
			state.reading = targets
			state.request = ui.NewEffect[[]gitWorkspaceRepository, int](func(ctx context.Context) ([]gitWorkspaceRepository, error) {
				return readGitWorkspace(ctx, targets, statuses)
			})
		}
	}
	if state.request != nil {
		ui.Effect(c, state.request, 0)
		if data, err, done := state.request.Take(); done {
			state.request = nil
			if err != nil {
				for _, root := range state.reading {
					data = append(data, gitWorkspaceRepository{root: root, readAt: time.Now(), issue: err.Error()})
				}
			}
			state.reading = nil
			state.mergeRepositories(data)
			if state.refresh {
				m.invalidator.Invalidate()
			}
		}
	}
}

func (s *gitWorkspaceState) updateCatalogRoots(roots []string) {
	if slices.Equal(roots, s.catalogRoots) {
		return
	}
	previous := s.catalogRoots
	s.catalogRoots = roots
	for _, root := range roots {
		if slices.Contains(s.roots, root) && !slices.Contains(previous, root) {
			s.refreshRepository(root, nil)
		}
	}
	for key := range s.pending {
		if !slices.ContainsFunc(roots, func(root string) bool { return strings.EqualFold(root, key) }) {
			delete(s.pending, key)
		}
	}
	s.refresh = len(s.pending) > 0
	s.mergeRepositories(nil)
}

func (s *gitWorkspaceState) refreshRepository(root string, status *gitStatus) {
	if root == "" {
		return
	}
	if s.pending == nil {
		s.pending = make(map[string]*gitStatus)
	}
	key := strings.ToLower(root)
	if _, queued := s.pending[key]; !queued || status != nil {
		s.pending[key] = status
	}
	s.refresh = true
}

func (s *gitWorkspaceState) takeRefreshRoots() []string {
	s.refresh = false
	var roots []string
	for _, root := range s.catalogRoots {
		if _, queued := s.pending[strings.ToLower(root)]; queued {
			roots = append(roots, root)
		}
	}
	if len(roots) == 0 {
		s.pending = nil
	}
	return roots
}

func (s *gitWorkspaceState) mergeRepositories(updates []gitWorkspaceRepository) {
	merged := make([]gitWorkspaceRepository, 0, len(s.catalogRoots))
	for _, root := range s.catalogRoots {
		i := slices.IndexFunc(updates, func(repo gitWorkspaceRepository) bool { return strings.EqualFold(repo.root, root) })
		if i >= 0 {
			merged = append(merged, updates[i])
		} else if i = slices.IndexFunc(s.data, func(repo gitWorkspaceRepository) bool { return strings.EqualFold(repo.root, root) }); i >= 0 {
			merged = append(merged, s.data[i])
		}
	}
	s.setRepositories(merged)
}

func (s *gitWorkspaceState) selectRepository(root string) {
	if strings.EqualFold(s.root, root) {
		return
	}
	s.root = root
	s.highlight = 0
	s.branchMenu = ""
	s.branchMenuOpen, s.moreActionsOpen = false, false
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
			s.kind == "favorite" && !s.favorite(repo.root, branch.ref) ||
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
		if s.favorite(repo.root, a.ref) != s.favorite(repo.root, b.ref) {
			if s.favorite(repo.root, a.ref) {
				return -1
			}
			return 1
		}
		if s.kind == "recent" {
			return slices.Index(repo.recent, a.name) - slices.Index(repo.recent, b.name)
		}
		return 0
	})
	return result
}
