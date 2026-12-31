package editor

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/ui"
)

func runGitAtPushEndpoint(ctx context.Context, git, root, endpoint string, command []string, refs ...string) (string, error) {
	// A literal push URL can be rewritten again by pushInsteadOf. Give Git
	// a process-local remote with an explicit pushurl, and resolve an opaque
	// token to the reviewed endpoint in one insteadOf pass.
	remote := "editorx-endpoint-" + rand.Text()
	token := remote + ":"
	count := 0
	if value, set := os.LookupEnv("GIT_CONFIG_COUNT"); set && value != "" {
		var err error
		count, err = strconv.Atoi(value)
		if err != nil || count < 0 || count > int(^uint(0)>>1)-3 {
			return "", errors.New(uiText("无法读取当前 Git 配置"))
		}
	}
	environment := []string{"GIT_CONFIG_COUNT=" + strconv.Itoa(count+3)}
	for i, key := range []string{"remote." + remote + ".url", "remote." + remote + ".pushurl", "url." + endpoint + ".insteadOf"} {
		index := strconv.Itoa(count + i)
		environment = append(environment, "GIT_CONFIG_KEY_"+index+"="+key, "GIT_CONFIG_VALUE_"+index+"="+token)
	}
	args := append(slices.Clone(command), "--", remote)
	args = append(args, refs...)
	return runGitCommandEnvironment(ctx, git, root, "", 4<<20, environment, args...)
}

type gitPushCheck struct {
	address  gitFetchSource
	state    string
	complete bool
}

func gitPushCount(commits, tags int) string {
	switch {
	case tags == 0:
		return fmt.Sprintf(uiText("推送 %d 条提交"), commits)
	case commits == 0:
		return fmt.Sprintf(uiText("推送 %d 个标签"), tags)
	case commits < 0:
		return fmt.Sprintf(uiText("推送提交和 %d 个标签"), tags)
	default:
		return fmt.Sprintf(uiText("推送 %d 条提交、%d 个标签"), commits, tags)
	}
}

func reviewedGitEndpoints(ctx context.Context, git, root, remote, key string) ([]string, []gitFetchSource, error) {
	all, err := gitPushEndpoints(ctx, git, root, remote)
	if err != nil {
		return nil, nil, err
	}
	var addresses []gitFetchSource
	var selected string
	for i, endpoint := range all {
		source := gitEndpointLabel(remote, endpoint)
		if len(all) > 1 {
			source.label = fmt.Sprintf("%d · %s", i+1, source.label)
		}
		addresses = append(addresses, source)
		if source.key == key {
			selected = endpoint
		}
	}
	if key == "" {
		return all, addresses, nil
	}
	if selected == "" {
		return nil, addresses, errors.New(uiText("所选推送地址已变化，请重新选择。"))
	}
	return []string{selected}, addresses, nil
}

func gitPushFailureReason(err error) string {
	detail := strings.ToLower(err.Error())
	switch {
	case strings.Contains(detail, "checked out branch"), strings.Contains(detail, "branch is currently checked out"):
		return uiText("远端正在使用该分支")
	case strings.Contains(detail, "non-fast-forward"), strings.Contains(detail, "fetch first"), strings.Contains(detail, "stale info"):
		return uiText("远端分支已变化")
	case strings.Contains(detail, "authentication"), strings.Contains(detail, "permission denied"), strings.Contains(detail, "403"):
		return uiText("认证或权限不足")
	case strings.Contains(detail, "atomic") && strings.Contains(detail, "support"):
		return uiText("远端不支持原子推送")
	case strings.Contains(detail, "hook declined"), strings.Contains(detail, "rejected"):
		return uiText("远端拒绝更新")
	default:
		return uiText("推送失败，请检查连接和权限")
	}
}

// A multi-URL push can fail after publishing to one server. Check the
// reviewed refs at each destination, even if Git returned an error.
func (result *gitResult) checkPushResults(ctx context.Context, git string, plan gitPushPlan, problems []string) {
	wanted := make(map[string]string)
	if plan.head != plan.remoteHead {
		wanted[plan.target] = plan.head
	}
	for _, tag := range plan.tags {
		wanted["refs/tags/"+tag.name] = tag.object
	}
	var messages []string
	var retry string
	done := 0
	for i, endpoint := range plan.endpoints {
		source := gitEndpointLabel(plan.remote, endpoint)
		for _, address := range plan.addresses {
			if address.key == source.key {
				source = address
				break
			}
		}
		check := gitPushCheck{address: source, state: uiText("未完成")}
		if problems[i] != "" {
			check.state = problems[i]
		}
		var refs []string
		for ref := range wanted {
			refs = append(refs, ref)
		}
		output, err := runGitAtPushEndpoint(ctx, git, plan.root, endpoint, []string{"ls-remote", "--refs"}, refs...)
		if problems[i] == uiText("未执行") {
			check.state = uiText("未执行")
		} else if err != nil {
			check.state = uiText("尚未核实")
			if problems[i] != "" {
				check.state += " · " + problems[i]
			}
		} else {
			matched := 0
			for line := range strings.SplitSeq(output, "\n") {
				oid, ref, found := strings.Cut(strings.TrimSpace(line), "\t")
				if found && oid != "" && wanted[ref] == oid {
					matched++
				}
			}
			if matched == len(wanted) {
				done++
				check.state, check.complete = uiText("已推送"), true
			}
		}
		if !check.complete {
			retry = source.key
		}
		result.pushChecks = append(result.pushChecks, check)
		messages = append(messages, check.state+" · "+source.label)
	}
	result.note = strings.Join(messages, "\n")
	if done != len(plan.endpoints) {
		result.fail = fmt.Sprintf(uiText("已核实 %d/%d 个推送地址。请单独预览未完成的地址。"), done, len(plan.endpoints))
		if len(plan.endpoints)-done == 1 {
			result.pushTarget.addressKey = retry
		}
	}
}

func (m *editorApp) gitPushResults(c ui.C, r *gitPushReview, busy bool) string {
	var retry string
	ui.List(c.Part("results"), &r.addressList, len(r.checks), func(row ui.ListRow) {
		check := r.checks[row.Index]
		label := check.state + " · " + check.address.label
		color := m.theme.Danger
		if check.complete {
			color = m.theme.Success
		} else if strings.HasPrefix(check.state, uiText("尚未核实")) || check.state == uiText("未执行") {
			color = m.theme.MutedForeground
		}
		row.Element.Height(32).Children(func() {
			ui.Row(row.C).Fill().Items(ui.Center).Gap(6).Children(func() {
				ui.Text(row.C, check.state).Color(color).Ellipsis().MaxWidth(240).Hit(ui.ID(row.C.Part("state")), check.state).Tooltip(check.state)
				ui.Text(row.C, check.address.label).Grow(1).MinWidth(0).Ellipsis().Hit(ui.ID(row.C.Part("hint")), label).Tooltip(label)
				if !check.complete && ui.Button(row.C.Part("retry"), uiText("单独预览")).Height(28).Outline().Disabled(busy).Clicked() {
					retry = check.address.key
				}
			})
		})
	}).FillWidth().Height(float32(min(4, len(r.checks)) * 32)).Scrollbars()
	return retry
}

func (m *editorApp) gitPushAddresses(c ui.C, dialog *gitBranchActionDialog, busy bool) {
	r := dialog.push
	if len(r.checks) > 0 {
		if key := m.gitPushResults(c, r, busy); key != "" {
			c.After(func() {
				r.options.addressKey = key
				r.options.force = false
				m.tools.git.issue = ""
				dialog.previewPush()
			})
		}
		return
	}
	if len(r.addresses) <= 1 && r.options.addressKey == "" {
		return
	}
	keys := []string{""}
	for _, a := range r.addresses {
		keys = append(keys, a.key)
	}
	ui.Row(c.Part("address")).FillWidth().Items(ui.Center).Gap(8).Children(func() {
		ui.Text(c, uiText("推送地址")).Muted()
		if ui.Select(c.Part("which"), &r.options.addressKey, keys, func(key string) string {
			if key == "" {
				return fmt.Sprintf(uiText("全部 %d 个地址"), len(r.addresses))
			}
			for _, a := range r.addresses {
				if key == a.key {
					return a.label
				}
			}
			return uiText("请选择推送地址")
		}).Label(uiText("推送地址")).Grow(1).MinWidth(0).Height(28).Disabled(busy || r.options.retry != nil).Changed() {
			r.options.force = false
			m.tools.git.issue = ""
			dialog.previewPush()
		}
		if r.options.addressKey == "" {
			label := uiText("查看地址")
			if r.expanded == "addresses" {
				label = uiText("收起地址")
			}
			if ui.Button(c.Part("show-addresses"), label).Outline().Height(28).Clicked() {
				if r.expanded == "addresses" {
					r.expanded = ""
				} else {
					r.expanded = "addresses"
				}
			}
		}
	})
}
