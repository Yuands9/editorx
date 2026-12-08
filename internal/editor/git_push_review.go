package editor

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"
)

const gitPushPageSize = 100

var errGitPushBehind = errors.New("本地分支尚未包含远程提交，请先拉取并处理差异。")

type gitPushDestination struct {
	ref, remote, target string
}

type gitPushPlan struct {
	root, ref, head, remote, target, remoteHead string
	endpoints                                   []string
	commits                                     []gitCommitRecord
	more                                        bool
}

func gitPushTarget(branch gitBranchRef, remote string) string {
	if target, ok := strings.CutPrefix(branch.upstream, "refs/remotes/"+remote+"/"); ok && target != "" {
		return target
	}
	return branch.name
}

func gitPushEndpoints(ctx context.Context, git, root, remote string) ([]string, error) {
	output, err := runGitCommand(ctx, git, root, "remote", "get-url", "--push", "--all", "--", remote)
	if err != nil || strings.TrimSpace(output) == "" {
		return nil, errors.New(uiText("找不到所选远程的推送地址"))
	}
	return strings.Split(strings.ReplaceAll(strings.TrimSpace(output), "\r\n", "\n"), "\n"), nil
}

func gitPushRemoteHead(ctx context.Context, git, root, target string, endpoints []string) (string, error) {
	var head string
	for i, endpoint := range endpoints {
		output, err := runGitCommand(ctx, git, root, "ls-remote", "--refs", "--", endpoint, target)
		if err != nil {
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
	plan := gitPushPlan{root: root, ref: ref, remote: remote, target: "refs/heads/" + strings.TrimSpace(branch)}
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
	plan.endpoints, err = gitPushEndpoints(ctx, git, root, remote)
	if err != nil {
		return plan, err
	}
	plan.remoteHead, err = gitPushRemoteHead(ctx, git, root, plan.target, plan.endpoints)
	if err != nil {
		return plan, err
	}
	if plan.remoteHead != "" && plan.remoteHead != plan.head {
		if _, err := runGitCommand(ctx, git, root, "merge-base", "--is-ancestor", plan.remoteHead, plan.head); err != nil {
			return plan, errGitPushBehind
		}
	}
	plan.commits, plan.more, err = readGitPushCommits(ctx, git, root, plan, 0)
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

func runReviewedGitPush(ctx context.Context, plan gitPushPlan) gitResult {
	result := gitResult{action: gitPushBranch, status: gitStatus{root: plan.root},
		pushTarget: gitPushDestination{ref: plan.ref, remote: plan.remote, target: plan.target}}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		result.fail = err.Error()
		return result
	}
	reviewAgain := uiText("分支或推送目标已变化，请重新预览后确认")
	head, err := gitBranchCommit(ctx, git, plan.root, plan.ref)
	if err != nil || head != plan.head {
		result.fail = reviewAgain
		return result
	}
	endpoints, err := gitPushEndpoints(ctx, git, plan.root, plan.remote)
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
	if _, err := runGitCommand(ctx, git, plan.root, "push", "--no-follow-tags", "--recurse-submodules=no", "--", plan.remote, plan.head+":"+plan.target); err != nil {
		result.fail = err.Error()
		for _, endpoint := range plan.endpoints {
			result.fail = strings.ReplaceAll(result.fail, endpoint, plan.remote)
		}
		return result
	}
	upstream := "refs/remotes/" + plan.remote + "/" + strings.TrimPrefix(plan.target, "refs/heads/")
	local := strings.TrimPrefix(plan.ref, "refs/heads/")
	_, trackingErr := runGitCommand(ctx, git, plan.root, "branch", "--set-upstream-to="+upstream, "--", local)
	result.status, err = readGitStatus(ctx, git, plan.root)
	result.statusValid = err == nil
	if trackingErr != nil {
		result.fail = uiText("已推送，但未能设置本地分支的上游")
	}
	return result
}

func compareGitPushTarget(ctx context.Context, git, root, source string, values []string) (gitBranchComparison, error) {
	if len(values) != 2 || !strings.HasPrefix(source, "refs/heads/") || !strings.HasPrefix(values[1], "refs/heads/") {
		return gitBranchComparison{}, errors.New(uiText("请选择要比对的远程分支"))
	}
	remote, target := values[0], values[1]
	if _, err := runGitCommand(ctx, git, root, "check-ref-format", target); err != nil {
		return gitBranchComparison{}, errors.New(uiText("请选择要比对的远程分支"))
	}
	endpoints, err := gitPushEndpoints(ctx, git, root, remote)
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
	return compareGitBranchFrom(ctx, git, root, source, branch)
}
