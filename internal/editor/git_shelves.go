package editor

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const (
	gitShelfSave    gitAction = "搁置变更"
	gitShelfFile    gitAction = "恢复所选文件"
	gitShelfActive            = "refs/editorx/shelves/"
	gitShelfApplied           = "refs/editorx/applied/"
)

// Store the complete stash object (including the index and untracked parent) in
// its own ref before removing the temporary entry from the user's stash stack.
func saveGitShelf(ctx context.Context, git, root, message string) error {
	before, _ := gitBranchCommit(ctx, git, root, "refs/stash")
	if _, err := runGitCommand(ctx, git, root, "stash", "push", "-u", "-m", gitShelfPrefix+message); err != nil {
		return err
	}
	oid, err := gitBranchCommit(ctx, git, root, "refs/stash")
	if err != nil || oid == before {
		return errors.New(uiText("未创建新的搁置记录，请刷新后检查工作区"))
	}
	current, err := runGitCommand(ctx, git, root, "log", "-1", "--format=%H%x00%s", "refs/stash", "--")
	if err != nil || !strings.HasPrefix(current, oid+"\x00") || !strings.Contains(current, ": "+strings.TrimSpace(gitShelfPrefix)) {
		return errors.New(uiText("贮藏列表已变更，请刷新后重试"))
	}
	if _, err = runGitCommand(ctx, git, root, "update-ref", gitShelfActive+oid, oid, ""); err != nil {
		return err
	}
	if top, err := gitBranchCommit(ctx, git, root, "stash@{0}"); err != nil || top != oid {
		return errors.New(uiText("贮藏列表已变更，请刷新后重试"))
	}
	_, err = runGitCommand(ctx, git, root, "stash", "drop", "--", "stash@{0}")
	return err
}

func readGitShelves(ctx context.Context, git, root string) ([]string, error) {
	output, err := runGitCommand(ctx, git, root, "for-each-ref", "--sort=-creatordate", "--format=%(refname)%00%(objectname)%00%(subject)", gitShelfActive, gitShelfApplied)
	if err != nil {
		return nil, err
	}
	var items []string
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Split(line, "\x00")
		if len(fields) == 3 && (fields[0] == gitShelfActive+fields[1] || fields[0] == gitShelfApplied+fields[1]) {
			items = append(items, fields...)
		}
	}
	return items, nil
}

func applyGitShelf(ctx context.Context, git, root, ref, oid string, action gitAction) error {
	if _, err := hex.DecodeString(oid); err != nil || len(oid) != 40 && len(oid) != 64 || ref != gitShelfActive+oid && ref != gitShelfApplied+oid {
		return errors.New(uiText("请选择有效的贮藏记录"))
	}
	head, err := gitBranchCommit(ctx, git, root, ref)
	if err != nil || head != oid {
		return errors.New(uiText("贮藏列表已变更，请刷新后重试"))
	}
	if action == gitStashDrop {
		_, err = runGitCommand(ctx, git, root, "update-ref", "-d", ref, oid)
		return err
	}
	if _, err = runGitCommand(ctx, git, root, "stash", "apply", "--", oid); err != nil {
		return err
	}
	if ref == gitShelfApplied+oid {
		return nil
	}
	tx := fmt.Sprintf("update %s%s %s\ndelete %s %s\n", gitShelfApplied, oid, oid, ref, oid)
	_, err = runGitCommandInput(ctx, git, root, tx, 4<<20, "update-ref", "--stdin")
	return err
}

func restoreGitShelfFile(ctx context.Context, git, root, revision, path string) error {
	parents, err := runGitCommand(ctx, git, root, "rev-list", "--parents", "-1", revision, "--")
	if err != nil {
		return err
	}
	args := []string{"diff-tree", "--root", "-p", "--no-commit-id", "--binary", "--no-ext-diff", "--no-textconv", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/"}
	if fields := strings.Fields(parents); len(fields) > 1 {
		args = append(args, fields[1])
	}
	patch, err := runGitCommand(ctx, git, root, append(args, revision, "--", path)...)
	if err != nil {
		return err
	}
	_, err = runGitCommandInput(ctx, git, root, patch, 4<<20, "apply", "--whitespace=nowarn", "-")
	return err
}
