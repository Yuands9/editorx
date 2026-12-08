package editor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func stashGitTask(ctx context.Context, git, root, name string, paths []string) error {
	status, err := readGitStatus(ctx, git, root)
	if err != nil {
		return err
	}
	if status.operation != "" || status.hasConflicts() || !status.hasCommit {
		return errors.New(uiText("请先完成当前操作并保留至少一个提交"))
	}
	location, err := readGitCommitLocation(ctx, git, root)
	if err != nil {
		return err
	}
	worktreePaths := make(map[string]bool)
	for _, change := range status.changes {
		for _, path := range change.paths() {
			worktreePaths[path] = true
		}
	}
	names := make(map[string]bool, len(paths))
	var literal, scoped []string
	for _, path := range paths {
		if worktreePaths[path] && !names[path] {
			names[path] = true
			literal = append(literal, path)
			scoped = append(scoped, ":(top,literal)"+path)
		}
	}
	if len(literal) == 0 {
		return errors.New(uiText("此任务列表没有可贮藏的变更"))
	}
	head, err := gitBranchCommit(ctx, git, root, "HEAD")
	if err != nil {
		return err
	}
	index := location.index
	lockPath := index + ".lock"
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("%s: %w", uiText("无法锁定 Git 暂存区，请等待其他 Git 操作完成"), err)
	}
	lockOwned := true
	defer func() {
		_ = lock.Close()
		if lockOwned {
			_ = os.Remove(lockPath)
		}
	}()
	current, err := gitBranchCommit(ctx, git, root, "HEAD")
	if err != nil {
		return err
	}
	if current != head {
		return errors.New(uiText("当前分支或提交已变化，请重新审阅"))
	}
	original, err := os.Open(index)
	if err != nil {
		return err
	}
	defer original.Close()
	temporary, err := os.CreateTemp(filepath.Dir(index), "editorx-task-index-*")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	defer temporary.Close()
	if _, err := io.Copy(io.MultiWriter(lock, temporary), original); err != nil {
		return err
	}
	if err := original.Close(); err != nil {
		return err
	}
	if err := errors.Join(lock.Close(), temporary.Close()); err != nil {
		return err
	}
	// Stash captures the complete staged tree even with explicit paths. Build
	// its snapshot from a separate index containing only the selected changes.
	staged, err := runGitCommand(ctx, git, root, "diff", "--cached", "--no-renames", "--name-only", "-z", head, "--")
	if err != nil {
		return err
	}
	var unselected []string
	for path := range strings.SplitSeq(staged, "\x00") {
		if path != "" && !names[path] {
			unselected = append(unselected, path)
		}
	}
	reset := []string{"reset", "-q", "--no-refresh", head, "--pathspec-from-file=-", "--pathspec-file-nul"}
	stashIndex := []string{"GIT_INDEX_FILE=" + temporaryPath}
	if len(unselected) != 0 {
		if _, err := runGitCommandEnvironment(ctx, git, root, strings.Join(unselected, "\x00")+"\x00", 4<<20, stashIndex, reset...); err != nil {
			return err
		}
	}
	// Prepare the real replacement before Git removes the selected working files.
	if _, err := runGitCommandEnvironment(ctx, git, root, strings.Join(literal, "\x00")+"\x00", 4<<20,
		[]string{"GIT_INDEX_FILE=" + lockPath}, reset...); err != nil {
		return err
	}
	if _, err := runGitCommandEnvironment(ctx, git, root, strings.Join(scoped, "\x00")+"\x00", 4<<20, stashIndex,
		"stash", "push", "--include-untracked", "-m", "[EditorX Task] "+name, "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
		return err
	}
	if err := os.Rename(lockPath, index); err != nil {
		return fmt.Errorf(uiText("贮藏已创建，但暂存区同步失败，请刷新后检查：%w"), err)
	}
	lockOwned = false
	return nil
}
