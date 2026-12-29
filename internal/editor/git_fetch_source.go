package editor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Keep only a display label and a comparison key in the UI. A remote URL
// may contain a password, a query token or different fetch and push hosts.
type gitFetchSource struct {
	label, key string
	ref        string
}

func gitRemoteSources(output string) ([]string, map[string]gitFetchSource) {
	var names []string
	sources := make(map[string]gitFetchSource)
	for line := range strings.SplitSeq(output, "\n") {
		name, value, ok := strings.Cut(line, "\t")
		if !ok || name == "" {
			continue
		}
		address, _, fetch := strings.Cut(value, " (fetch)")
		if !fetch {
			continue
		}
		if _, seen := sources[name]; seen {
			continue
		}
		names = append(names, name)
		sources[name] = gitEndpointLabel(name, address)
	}
	return names, sources
}

func gitEndpointLabel(name, address string) gitFetchSource {
	label, _, _ := strings.Cut(address, "?")
	label, _, _ = strings.Cut(label, "#")
	if strings.Contains(label, "://") {
		u, err := url.Parse(label)
		if err != nil || u.Opaque != "" {
			label = name
		} else {
			u.User = nil
			label = u.String()
		}
	} else if i := strings.LastIndex(label, "@"); i >= 0 {
		label = label[i+1:]
	}
	return gitFetchSource{label: label, key: fmt.Sprintf("%x", sha256.Sum256([]byte(name+"\x00"+address)))}
}

func (s gitStatus) trackingSource() gitFetchSource {
	if s.mapping.remote != "" {
		source := s.sources[s.mapping.remote]
		source.ref = s.mapping.ref
		return source
	}
	remote, _ := gitRemoteTarget(s.remotes, s.tracking)
	return s.sources[remote]
}

// A tracking ref may have a different prefix, suffix or even a different
// branch name. Read the configured fetch refspecs in one pass for the picker.
type gitFetchRule struct {
	remote, source, local string
}

type gitFetchRules []gitFetchRule

func readGitFetchRules(ctx context.Context, git, root string) (gitFetchRules, error) {
	out, err := runGitCommand(ctx, git, root, "config", "--null", "--get-regexp", "^remote\\..*\\.fetch$")
	if err != nil {
		return nil, errors.New(uiText("无法确认上游映射，请检查远程配置。"))
	}
	var rules gitFetchRules
	for entry := range strings.SplitSeq(out, "\x00") {
		key, spec, ok := strings.Cut(entry, "\n")
		if !ok {
			continue
		}
		remote := strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".fetch")
		source, local, _ := strings.Cut(strings.TrimPrefix(spec, "+"), ":")
		rules = append(rules, gitFetchRule{remote, source, local})
	}
	return rules, nil
}

func gitMapRef(pattern, replacement, ref string) string {
	prefix, suffix, wildcard := strings.Cut(pattern, "*")
	if !wildcard {
		if ref == pattern {
			return replacement
		}
		return ""
	}
	part, ok := strings.CutPrefix(ref, prefix)
	if !ok || !strings.HasSuffix(part, suffix) {
		return ""
	}
	return strings.Replace(replacement, "*", strings.TrimSuffix(part, suffix), 1)
}

func (rules gitFetchRules) upstream(local string) gitUpstream {
	var result gitUpstream
	for _, rule := range rules {
		ref := gitMapRef(rule.local, rule.source, local)
		if ref == "" {
			continue
		}
		match := gitUpstream{local: local, remote: rule.remote, ref: ref}
		if match.branch() == "" || result.remote != "" && result != match {
			return gitUpstream{}
		}
		result = match
	}
	for _, rule := range rules {
		if excluded, ok := strings.CutPrefix(rule.source, "^"); ok && rule.remote == result.remote && gitMapRef(excluded, "excluded", result.ref) != "" {
			return gitUpstream{}
		}
	}
	return result
}

func (rules gitFetchRules) trackingRef(remote, target string) string {
	var result string
	for _, rule := range rules {
		if rule.remote != remote {
			continue
		}
		local := gitMapRef(rule.source, rule.local, target)
		if local == "" {
			continue
		}
		if !strings.HasPrefix(local, "refs/remotes/") || result != "" && result != local {
			return ""
		}
		result = local
	}
	if result != "" && rules.upstream(result) != (gitUpstream{local: result, remote: remote, ref: target}) {
		return ""
	}
	return result
}

func gitPullSelection(branch, tracking string, source gitFetchSource) string {
	input := branch + "\x00" + tracking
	if source.key != "" {
		input += "\x00" + source.key
		if source.ref != "" {
			input += "\x00" + source.ref
		}
	}
	return input
}

func checkGitFetchSource(ctx context.Context, git, root, tracking, expected string) error {
	out, err := runGitCommand(ctx, git, root, "remote", "-v")
	if err != nil {
		return err
	}
	_, sources := gitRemoteSources(out)
	rules, err := readGitFetchRules(ctx, git, root)
	if err != nil {
		return err
	}
	upstream := rules.upstream("refs/remotes/" + tracking)
	key, ref, _ := strings.Cut(expected, "\x00")
	if key == "" || sources[upstream.remote].key != key {
		return errors.New(uiText("远程获取地址已变化，请刷新后重新确认拉取来源。"))
	}
	if ref != "" && upstream.ref != ref {
		return errors.New(uiText("分支或上游已变化，请重新发起拉取。"))
	}
	return nil
}
