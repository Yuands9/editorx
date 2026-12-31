package editor

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const gitPushPageSize = 100

var errGitPushBehind = errors.New("本地分支尚未包含远程提交，请先拉取并处理差异。")

type gitPushDestination struct {
	ref, remote, target, until string
	addressKey                 string
	followTags                 bool
	upstream                   gitUpstream
	retry                      *gitPushRetry
}

func (p gitPushPlan) destination() gitPushDestination {
	return gitPushDestination{ref: p.ref, remote: p.remote, target: p.target, until: p.options.until, followTags: p.options.followTags, addressKey: p.options.addressKey, upstream: p.upstream, retry: p.options.retry}
}

type gitPushRetry struct {
	tags     []gitTag
	tagsOnly bool
	checks   []gitPushCheck
	subject  string
	base     string
}

func (p gitPushPlan) retryScope(checks []gitPushCheck) *gitPushRetry {
	retry := &gitPushRetry{tags: slices.Clone(p.tags), tagsOnly: p.head == p.remoteHead, checks: checks, base: p.remoteHead}
	if len(p.commits) > 0 && p.commits[0].hash == p.head {
		retry.subject = p.commits[0].subject
	}
	return retry
}

type gitPushPlan struct {
	options                                     gitPushOptions
	localHead                                   string
	replaced                                    int
	report                                      *gitSyncReport
	root, ref, head, remote, target, remoteHead string
	endpoints                                   []string
	addresses                                   []gitFetchSource
	upstream                                    gitUpstream
	setUpstream                                 bool
	tags                                        []gitTag
	commits                                     []gitCommitRecord
	more                                        bool
}

// A fetch refspec can map refs/heads/main to refs/remotes/origin/custom/main.
// Only Git's remote ref is a push target. The local name is for display and fetch.
type gitUpstream struct {
	local, remote, ref string
}

const gitUpstreamFormat = "%(upstream)%00%(upstream:remotename)%00%(upstream:remoteref)"
const gitPushMappingFormat = "%(push)%00%(push:remotename)%00%(push:remoteref)"

func readGitPushDefault(ctx context.Context, git, root string) string {
	value, _ := runGitCommand(ctx, git, root, "config", "--default", "", "--get", "push.default")
	return strings.ToLower(strings.TrimSpace(value))
}

func readGitUpstream(ctx context.Context, git, root, ref string) (gitUpstream, error) {
	value, err := runGitCommand(ctx, git, root, "for-each-ref", "--format="+gitUpstreamFormat, ref)
	if err != nil || value == "" {
		return gitUpstream{}, err
	}
	fields := strings.Split(strings.TrimRight(value, "\r\n"), "\x00")
	if len(fields) != 3 {
		return gitUpstream{}, errors.New(uiText("无法确认上游映射，请检查远程配置。"))
	}
	return gitUpstream{local: fields[0], remote: fields[1], ref: fields[2]}, nil
}

func (u gitUpstream) branch() string {
	branch, ok := strings.CutPrefix(u.ref, "refs/heads/")
	if u.remote == "" || u.remote == "." || !ok {
		return ""
	}
	return branch
}

func (p gitPushPlan) pendingTags(ctx context.Context, git string) ([]gitTag, error) {
	local, err := runGitCommand(ctx, git, p.root, "for-each-ref", "--sort=refname", "--merged="+p.head,
		"--format=%(objecttype) %(objectname) %(refname)", "refs/tags/")
	if err != nil {
		return nil, err
	}
	var candidates []gitTag
	for line := range strings.SplitSeq(local, "\n") {
		if value, ok := strings.CutPrefix(line, "tag "); ok {
			oid, ref, _ := strings.Cut(value, " ")
			candidates = append(candidates, gitTag{name: strings.TrimPrefix(ref, "refs/tags/"), object: oid})
		}
	}
	if p.options.retry != nil {
		reachable := make(map[string]string, len(candidates))
		for _, tag := range candidates {
			reachable[tag.name] = tag.object
		}
		for _, tag := range p.options.retry.tags {
			if reachable[tag.name] != tag.object {
				return nil, errors.New(uiText("原推送的标签已删除或更改，请重新审阅推送范围。"))
			}
		}
		candidates = p.options.retry.tags
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	var tags []gitTag
	for i, endpoint := range p.endpoints {
		remote, err := runGitAtPushEndpoint(ctx, git, p.root, endpoint, []string{"ls-remote", "--refs", "--tags"})
		if err != nil {
			return nil, errors.New(uiText("无法读取远端标签，请刷新后重试"))
		}
		existing := make(map[string]string)
		for line := range strings.SplitSeq(remote, "\n") {
			oid, ref, _ := strings.Cut(line, "\t")
			existing[ref] = oid
		}
		var pending []gitTag
		for _, tag := range candidates {
			if oid := existing["refs/tags/"+tag.name]; oid == "" {
				pending = append(pending, tag)
			} else if p.options.retry != nil && oid != tag.object {
				return nil, errors.New(uiText("远端同名标签已指向其他对象，请重新核对。"))
			}
		}
		if i > 0 && !slices.Equal(tags, pending) {
			return nil, errors.New(uiText("各推送地址缺少的标签不同，请分别推送"))
		}
		tags = pending
	}
	return tags, nil
}

func gitPushTarget(branch gitBranchRef, remote string) string {
	if remote != "" && branch.push.remote == remote {
		if branch.push.ref != "" {
			return branch.push.branch()
		}
		// With a restricted fetch refspec Git may not have a local tracking
		// name for @{push}, even when push.default defines the destination.
		switch branch.pushDefault {
		case "nothing":
			return ""
		}
	}
	// A manually selected remote also follows push.default when it has no
	// explicit refspec. Its upstream may use a different branch name.
	if remote != "" && (branch.pushDefault == "current" || branch.pushDefault == "matching") {
		return branch.name
	}
	if remote != "" && branch.push.remote == remote {
		if branch.push.local != "" && branch.push.local != branch.mapping.local {
			return branch.name
		}
	}
	if branch.mapping.remote == remote && branch.mapping.remote != "" {
		return branch.mapping.branch()
	}
	if branch.upstream != "" && branch.mapping.remote == "" {
		return ""
	}
	return branch.name
}

func gitPushEndpoints(ctx context.Context, git, root, remote string) ([]string, error) {
	output, err := runGitCommand(ctx, git, root, "remote", "get-url", "--push", "--all", "--", remote)
	if err != nil || strings.TrimSpace(output) == "" {
		return nil, errors.New(uiText("找不到所选远程的推送地址"))
	}
	endpoints := strings.Split(strings.TrimSuffix(strings.TrimSuffix(output, "\n"), "\r"), "\n")
	for i, endpoint := range endpoints {
		endpoint = strings.TrimSuffix(endpoint, "\r")
		// A relative path can also name a configured remote. Git resolves
		// remote names through config, even in ls-remote and URL-specific pushes.
		if filepath.IsLocal(endpoint) && !strings.Contains(endpoint, ":") &&
			!strings.HasPrefix(endpoint, "./") && !strings.HasPrefix(endpoint, "../") {
			endpoint = "./" + filepath.ToSlash(endpoint)
		}
		endpoints[i] = endpoint
	}
	return endpoints, nil
}

func gitPushRemoteHead(ctx context.Context, git, root, target string, endpoints []string) (string, error) {
	var head string
	for i, endpoint := range endpoints {
		output, err := runGitAtPushEndpoint(ctx, git, root, endpoint, []string{"ls-remote", "--refs"}, target)
		if err != nil {
			detail := strings.ToLower(err.Error())
			if strings.Contains(detail, "authentication failed") || strings.Contains(detail, "could not read username") || strings.Contains(detail, "permission denied (publickey)") || strings.Contains(detail, "401") {
				return "", errors.New(uiText("远程认证失败，请检查 Git 凭据或 SSH 密钥后重新预览"))
			}
			if strings.Contains(detail, "403") || strings.Contains(detail, "access denied") || strings.Contains(detail, "repository not found") {
				return "", errors.New(uiText("无权访问仓库或地址有误，请检查远程配置和成员权限"))
			}
			return "", errors.New(uiText("无法读取远程推送目标，请检查网络或凭据后重试"))
		}
		var current string
		for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
			oid, ref, _ := strings.Cut(strings.TrimSpace(line), "\t")
			if ref == target && (len(oid) == 40 || len(oid) == 64) && strings.Trim(oid, "0123456789abcdef") == "" {
				current = oid
			}
		}
		if i > 0 && head != current {
			return "", errors.New(uiText("此远程的多个推送地址指向不同的提交，请检查仓库配置"))
		}
		head = current
	}
	return head, nil
}

func readGitPushPlan(ctx context.Context, root, ref, remote, branch string) (gitPushPlan, error) {
	return prepareGitPush(ctx, root, ref, remote, branch, gitPushOptions{})
}

type gitPushOptions struct {
	retry             *gitPushRetry
	until, protected  string
	addressKey        string
	force, followTags bool
}

func prepareGitPush(ctx context.Context, root, ref, remote, branch string, options gitPushOptions) (gitPushPlan, error) {
	plan := gitPushPlan{root: root, ref: ref, remote: remote, target: "refs/heads/" + strings.TrimSpace(branch)}
	plan.options = options
	if options.retry != nil && !slices.ContainsFunc(options.retry.checks, func(check gitPushCheck) bool {
		return !check.complete && check.address.key == options.addressKey
	}) {
		return plan, errors.New(uiText("请选择上次未完成的推送地址。"))
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return plan, err
	}
	if !strings.HasPrefix(ref, "refs/heads/") {
		return plan, errors.New(uiText("请选择本地分支"))
	}
	if _, err := runGitCommand(ctx, git, root, "check-ref-format", plan.target); err != nil {
		return plan, errors.New(uiText("请输入有效的远程分支名称"))
	}
	plan.head, err = gitBranchCommit(ctx, git, root, ref)
	if err != nil {
		return plan, err
	}
	plan.localHead = plan.head
	plan.upstream, err = readGitUpstream(ctx, git, root, ref)
	if err != nil {
		return plan, err
	}
	if options.until != "" {
		if _, err = runGitCommand(ctx, git, root, "merge-base", "--is-ancestor", options.until, plan.head); err != nil {
			return plan, errors.New(uiText("截止提交不在当前分支中，请从提交记录重新选择推送范围。"))
		}
		plan.head = options.until
	}
	plan.endpoints, plan.addresses, err = reviewedGitEndpoints(ctx, git, root, remote, options.addressKey)
	if err != nil {
		return plan, err
	}
	plan.remoteHead, err = gitPushRemoteHead(ctx, git, root, plan.target, plan.endpoints)
	if err != nil {
		return plan, err
	}
	if retry := options.retry; retry != nil {
		if retry.tagsOnly && plan.remoteHead != plan.head {
			return plan, errors.New(uiText("仅标签推送的目标分支已变化，请重新审阅推送范围。"))
		}
		if retry.base != "" && retry.base != plan.remoteHead {
			_, err := runGitCommand(ctx, git, root, "merge-base", "--is-ancestor", retry.base, plan.remoteHead)
			if plan.remoteHead == "" || err != nil {
				return plan, errors.New(uiText("远端分支已回退、删除或改写，原推送范围无法保留。请选择新范围并重新审阅。"))
			}
		}
	}
	if options.force {
		if gitBranchProtected(options.protected, branch) || len(plan.endpoints) != 1 || plan.remoteHead == "" {
			return plan, errors.New(uiText("目标受保护或无法安全强推"))
		}
		if _, err := gitBranchCommit(ctx, git, root, plan.remoteHead); err != nil {
			return plan, errors.New(uiText("请先获取远程更新并重新审阅"))
		}
		count, err := runGitCommand(ctx, git, root, "rev-list", "--count", plan.head+".."+plan.remoteHead, "--")
		if err != nil {
			return plan, err
		}
		plan.replaced, _ = strconv.Atoi(strings.TrimSpace(count))
	} else if plan.remoteHead != "" && plan.remoteHead != plan.head {
		if _, err := runGitCommand(ctx, git, root, "merge-base", "--is-ancestor", plan.remoteHead, plan.head); err != nil {
			if options.until != "" {
				if _, err := runGitCommand(ctx, git, root, "merge-base", "--is-ancestor", plan.remoteHead, plan.localHead); err == nil {
					return plan, errors.New(uiText("截止提交未包含已拉取的远程改动，请重新选择推送范围。"))
				}
			}
			return plan, errGitPushBehind
		}
	}
	plan.setUpstream = plan.upstream == (gitUpstream{}) && plan.ref == plan.target && options.until == "" && options.addressKey == "" && plan.head != plan.remoteHead
	if options.followTags {
		plan.tags, err = plan.pendingTags(ctx, git)
		if err != nil {
			return plan, err
		}
	}
	plan.commits, plan.more, err = readGitPushCommits(ctx, git, root, plan, 0)
	if err == nil {
		plan.report = gitRangeReport(ctx, git, root, plan.remoteHead, plan.head, plan.head, gitNoticePushed)
		plan.report.tags = len(plan.tags)
		plan.report.branch = plan.remote + "/" + strings.TrimPrefix(plan.target, "refs/heads/")
		plan.report.url = gitWebLink(plan.endpoints[0], "commit", plan.head, "")
	}
	return plan, err
}

func readGitPushCommits(ctx context.Context, git, root string, plan gitPushPlan, offset int) ([]gitCommitRecord, bool, error) {
	args := []string{"log", "--date-order", "--no-color", fmt.Sprintf("--max-count=%d", gitPushPageSize+1),
		fmt.Sprintf("--skip=%d", offset), "--format=%H%x00%an%x00%aI%x00%s%x00", plan.head}
	if plan.remoteHead != "" {
		args = append(args, "^"+plan.remoteHead)
	}
	output, err := runGitCommand(ctx, git, root, append(args, "--")...)
	if err != nil {
		return nil, false, err
	}
	fields := strings.Split(output, "\x00")
	var commits []gitCommitRecord
	for i := 0; i+3 < len(fields); i += 4 {
		commits = append(commits, gitCommitRecord{hash: strings.TrimSpace(fields[i]), author: fields[i+1], at: fields[i+2], subject: fields[i+3]})
	}
	more := len(commits) > gitPushPageSize
	return commits[:min(gitPushPageSize, len(commits))], more, nil
}

func runReviewedGitPush(ctx context.Context, plan gitPushPlan) (result gitResult) {
	result = gitResult{action: gitPushBranch, status: gitStatus{root: plan.root},
		pushTarget: plan.destination()}
	result.pushTarget.until = plan.head
	defer func() {
		if result.fail == "" || result.report != nil || len(result.pushChecks) != 0 {
			return
		}
		// Confirmation can fail before attempting any address. Retry still
		// belongs to the reviewed commit, tags and destinations.
		for _, endpoint := range plan.endpoints {
			address := gitEndpointLabel(plan.remote, endpoint)
			if i := slices.IndexFunc(plan.addresses, func(candidate gitFetchSource) bool { return candidate.key == address.key }); i >= 0 {
				address = plan.addresses[i]
			}
			result.pushChecks = append(result.pushChecks, gitPushCheck{address: address, state: uiText("未执行")})
		}
		result.pushTarget.retry = plan.retryScope(result.pushChecks)
		if len(result.pushChecks) == 1 {
			result.pushTarget.addressKey = result.pushChecks[0].address.key
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		result.fail = err.Error()
		return result
	}
	reviewAgain := uiText("分支或推送目标已变化，请重新预览后确认")
	head, err := gitBranchCommit(ctx, git, plan.root, plan.ref)
	if err != nil || head != plan.localHead {
		result.fail = reviewAgain
		return result
	}
	endpoints, _, err := reviewedGitEndpoints(ctx, git, plan.root, plan.remote, plan.options.addressKey)
	if err != nil || !slices.Equal(plan.endpoints, endpoints) {
		result.fail = reviewAgain
		return result
	}
	tip, err := gitPushRemoteHead(ctx, git, plan.root, plan.target, endpoints)
	if err != nil {
		result.fail = err.Error()
		return result
	}
	if tip != plan.remoteHead {
		result.fail = reviewAgain
		return result
	}
	// Push the reviewed object ID, so a local checkout or commit cannot add
	// unreviewed changes between confirmation and Git resolving its source.
	args := []string{"push", "--recurse-submodules=no", "--no-follow-tags"}
	if current, err := readGitUpstream(ctx, git, plan.root, plan.ref); err != nil || current != plan.upstream {
		result.fail = reviewAgain
		return result
	}
	if plan.options.followTags {
		tags, err := plan.pendingTags(ctx, git)
		if err != nil {
			result.fail = err.Error()
			return result
		}
		if !slices.Equal(tags, plan.tags) {
			result.fail = uiText("待推送标签已变化，请重新预览后确认")
			return result
		}
		if len(tags) > 1 || len(tags) > 0 && plan.head != plan.remoteHead {
			args = append(args, "--atomic")
		}
	}
	if plan.options.force {
		if gitBranchProtected(plan.options.protected, strings.TrimPrefix(plan.target, "refs/heads/")) || plan.remoteHead == "" || len(plan.endpoints) != 1 {
			result.fail = uiText("目标受保护或无法安全强推")
			return result
		}
	}
	if plan.head != plan.remoteHead {
		// Normal pushes already proved fast-forward ancestry in the review.
		// Pin the remote tip as well so a delete or rewind during upload
		// cannot silently change the set of commits received.
		args = append(args, "--force-with-lease="+plan.target+":"+plan.remoteHead)
	} else if len(plan.tags) == 0 {
		// Never let an empty refspec fall back to push.default.
		result.fail = uiText("目标分支已包含本地提交")
		return result
	}
	var refs []string
	if plan.head != plan.remoteHead {
		refs = append(refs, plan.head+":"+plan.target)
	}
	for _, tag := range plan.tags {
		refs = append(refs, tag.object+":refs/tags/"+tag.name)
	}
	var trackingRef, trackingBefore string
	if plan.options.addressKey == "" && plan.head != plan.remoteHead && (len(endpoints) == 1 || plan.setUpstream) {
		if rules, err := readGitFetchRules(ctx, git, plan.root); err == nil {
			trackingRef = rules.trackingRef(plan.remote, plan.target)
			if strings.HasPrefix(trackingRef, "refs/remotes/") {
				trackingBefore, _ = gitBranchCommit(ctx, git, plan.root, trackingRef)
			} else {
				trackingRef = ""
			}
		}
	}
	if len(endpoints) > 1 || plan.options.addressKey != "" {
		// Send only to the reviewed URLs. One invocation per URL also gives
		// us a reliable reason for each failure without displaying raw stderr.
		problems := make([]string, len(endpoints))
		for i, endpoint := range endpoints {
			if ctx.Err() != nil {
				problems[i] = uiText("未执行")
				continue
			}
			if _, pushErr := runGitAtPushEndpoint(ctx, git, plan.root, endpoint, args, refs...); pushErr != nil {
				problems[i] = gitPushFailureReason(pushErr)
			}
		}
		result.checkPushResults(ctx, git, plan, problems)
		if result.fail != "" {
			result.pushTarget.retry = plan.retryScope(result.pushChecks)
			return result
		}
	} else if _, err = runGitAtPushEndpoint(ctx, git, plan.root, endpoints[0], args, refs...); err != nil {
		result.fail = gitPushFailureReason(err)
		address := plan.addresses[0]
		result.pushTarget.addressKey = address.key
		result.pushChecks = []gitPushCheck{{address: address, state: gitPushFailureReason(err)}}
		result.pushTarget.retry = plan.retryScope(result.pushChecks)
		return result
	}
	result.report = plan.report
	local := strings.TrimPrefix(plan.ref, "refs/heads/")
	var trackingErr error
	if trackingRef != "" {
		// The process-local remote has no fetch mapping. Update only the
		// original tracking ref, unless a concurrent fetch already moved it.
		if rules, err := readGitFetchRules(ctx, git, plan.root); err == nil && rules.trackingRef(plan.remote, plan.target) == trackingRef {
			_, _ = runGitCommand(ctx, git, plan.root, "update-ref", "--no-deref", "-m", "update by push", trackingRef, plan.head, trackingBefore)
		}
	}
	if plan.setUpstream && plan.head != plan.remoteHead && plan.options.addressKey == "" {
		rules, ruleErr := readGitFetchRules(ctx, git, plan.root)
		upstream := rules.trackingRef(plan.remote, plan.target)
		if current, checkErr := readGitUpstream(ctx, git, plan.root, plan.ref); checkErr != nil || current != plan.upstream || ruleErr != nil || upstream == "" {
			trackingErr = errors.New(reviewAgain)
		} else {
			_, trackingErr = runGitCommand(ctx, git, plan.root, "branch", "--set-upstream-to="+upstream, "--", local)
			if trackingErr == nil {
				actual, err := readGitUpstream(ctx, git, plan.root, plan.ref)
				if err != nil || actual.remote != plan.remote || actual.ref != plan.target {
					trackingErr = errors.New(reviewAgain)
				}
			}
		}
	}
	result.status, err = readGitStatus(ctx, git, plan.root)
	result.statusValid = err == nil
	if trackingErr != nil {
		result.fail = uiText("已推送，但未能设置本地分支的上游")
		result.pushTarget = gitPushDestination{}
	}
	return result
}

func compareGitPushTarget(ctx context.Context, git, root, source string, values []string) (gitBranchComparison, error) {
	if len(values) < 2 || len(values) > 4 || !strings.HasPrefix(source, "refs/heads/") || !strings.HasPrefix(values[1], "refs/heads/") {
		return gitBranchComparison{}, errors.New(uiText("请选择要比对的远程分支"))
	}
	remote, target := values[0], values[1]
	if _, err := runGitCommand(ctx, git, root, "check-ref-format", target); err != nil {
		return gitBranchComparison{}, errors.New(uiText("请选择要比对的远程分支"))
	}
	key := ""
	if len(values) == 4 {
		key = values[3]
	}
	endpoints, _, err := reviewedGitEndpoints(ctx, git, root, remote, key)
	if err != nil {
		return gitBranchComparison{}, err
	}
	tip, err := gitPushRemoteHead(ctx, git, root, target, endpoints)
	if err != nil {
		return gitBranchComparison{}, err
	}
	if tip == "" {
		return gitBranchComparison{}, errors.New(uiText("远程分支已不存在"))
	}
	if _, err := gitBranchCommit(ctx, git, root, tip); err != nil {
		if _, err := runGitCommand(ctx, git, root, "fetch", "--no-tags", "--", endpoints[0], target); err != nil {
			detail := err.Error()
			for _, endpoint := range endpoints {
				detail = strings.ReplaceAll(detail, endpoint, remote)
			}
			return gitBranchComparison{}, errors.New(detail)
		}
	}
	branch := gitBranchRef{ref: tip, name: remote + "/" + strings.TrimPrefix(target, "refs/heads/")}
	if len(values) >= 3 && values[2] != "" {
		until := values[2]
		if _, err := runGitCommand(ctx, git, root, "merge-base", "--is-ancestor", until, source); err != nil {
			return gitBranchComparison{}, errors.New(uiText("截止提交不在当前分支中，请从提交记录重新选择推送范围。"))
		}
		title, err := runGitCommand(ctx, git, root, "show", "-s", "--format=%h %s", "--no-notes", until, "--")
		if err != nil {
			return gitBranchComparison{}, err
		}
		comparison, err := compareGitBranchFrom(ctx, git, root, until, branch)
		comparison.source = uiText("截止提交") + " · " + strings.TrimSpace(title)
		return comparison, err
	}
	return compareGitBranchFrom(ctx, git, root, source, branch)
}
