package editor

import (
	"slices"
	"strings"
)

type gitWorkspaceBranchRow struct {
	branch  gitBranchRef
	prefix  string
	count   int
	grouped bool
}

func (s *gitWorkspaceState) favorite(root, reference string) bool {
	return slices.Contains(s.favorites[strings.ToLower(root)], reference)
}

func (s *gitWorkspaceState) toggleFavorite(root, reference string) {
	key := strings.ToLower(root)
	if s.favorites == nil {
		s.favorites = make(map[string][]string)
	}
	refs := slices.Clone(s.favorites[key])
	if index := slices.Index(refs, reference); index >= 0 {
		refs = slices.Delete(refs, index, index+1)
	} else {
		refs = append(refs, reference)
	}
	if len(refs) == 0 {
		delete(s.favorites, key)
	} else {
		s.favorites[key] = refs
	}
}

func gitBranchPrefix(branch gitBranchRef) string {
	prefix, name, found := strings.Cut(branch.name, "/")
	if !found {
		return ""
	}
	if branch.remote() {
		if group, _, found := strings.Cut(name, "/"); found {
			prefix += "/" + group
		}
	}
	return prefix
}

func (s *gitWorkspaceState) branchRows(repo gitWorkspaceRepository) []gitWorkspaceBranchRow {
	branches := s.visibleBranches(repo)
	rows := make([]gitWorkspaceBranchRow, 0, len(branches))
	prefixes := make(map[string][]gitBranchRef)
	branchPrefix := func(branch gitBranchRef) string {
		if s.queryText != "" || s.kind == "recent" || s.kind == "favorite" || s.favorite(repo.root, branch.ref) ||
			!branch.remote() && branch.name == repo.head {
			return ""
		}
		return gitBranchPrefix(branch)
	}
	for _, branch := range branches {
		if prefix := branchPrefix(branch); prefix != "" {
			prefixes[prefix] = append(prefixes[prefix], branch)
		}
	}
	for _, branch := range branches {
		prefix := branchPrefix(branch)
		group := prefixes[prefix]
		if len(group) < 2 {
			rows = append(rows, gitWorkspaceBranchRow{branch: branch})
			continue
		}
		if group[0].ref != branch.ref {
			continue
		}
		rows = append(rows, gitWorkspaceBranchRow{prefix: prefix, count: len(group)})
		if !s.closedPrefixes[repo.root+"\x00"+prefix] {
			for _, member := range group {
				rows = append(rows, gitWorkspaceBranchRow{branch: member, grouped: true})
			}
		}
	}
	return rows
}
