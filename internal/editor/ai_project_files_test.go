package editor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestAIProjectFilesPublishVerifiedTree(t *testing.T) {
	parent := t.TempDir()
	files := []aiProjectFile{
		{Path: "pom.xml", Content: "<project/>\r\n"},
		{Path: `src\main\java\example\App.java`, Content: "package example;\nclass App {}\n"},
		{Path: ".gitignore", Content: "target/\n"},
		{Path: "docs/说明.md", Content: "本地项目"},
		{Path: "src/test/.gitkeep"},
	}
	dir, err := publishAIProject(context.Background(), parent, "spring-demo", files)
	if err != nil || dir != filepath.Join(parent, "spring-demo") {
		t.Fatalf("published %q: %v", dir, err)
	}
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(aiProjectRelative(file.Path))))
		if err != nil || string(data) != file.Content {
			t.Fatalf("%s = %q, %v", file.Path, data, err)
		}
	}
	if _, err := publishAIProject(context.Background(), parent, "SPRING-DEMO", []aiProjectFile{{"pom.xml", "replacement"}}); err == nil {
		t.Fatal("replaced an existing project")
	}
	if data, err := os.ReadFile(filepath.Join(dir, "pom.xml")); err != nil || string(data) != files[0].Content {
		t.Fatalf("existing project changed: %s, %v", data, err)
	}
}

func TestAIProjectFilesRejectInvalidTrees(t *testing.T) {
	parent := t.TempDir()
	for _, path := range []string{
		"", ".", "..", "../escape", "a/../../escape", `a\..\escape`, "/absolute", `C:\elsewhere`,
		`\\server\share\file`, "file:ads", "sub/CON", "LPT1.txt", "lpt¹.txt", "aux .txt", "COM2",
		"src//test", "a/", "bad.", "bad ", "bad\x01name", "bad<name",
	} {
		if err := validateAIProjectPath(path); err == nil {
			t.Errorf("accepted invalid relative path %q", path)
		}
	}
	for _, name := range []string{"hello/demo", `C:\outside`, ".", "..", "con", "lpt².md", ""} {
		if err := validateAIProjectName(name); err == nil {
			t.Errorf("accepted invalid project name %q", name)
		}
	}
	for _, files := range [][]aiProjectFile{
		nil,
		{{"a/b", "ok"}, {`A\B`, "duplicate"}},
		{{"src/main/App.java", "ok"}, {"src", "file and directory"}},
		{{"already-written", "ok"}, {"nested/../../escape", ""}},
		{{"nul", "contents"}}, {{"text.txt", "\x00"}}, {{"invalid.txt", "\xff"}},
		{{"large.txt", strings.Repeat("x", aiProjectMaxFileBytes+1)}},
	} {
		if _, err := publishAIProject(context.Background(), parent, "bad-project", files); err == nil {
			t.Errorf("accepted invalid tree starting with %d files", len(files))
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := publishAIProject(ctx, parent, "stopped", []aiProjectFile{{"main.txt", "ok"}}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled task returned %v", err)
	}
	items, err := os.ReadDir(parent)
	if err != nil || len(items) != 0 {
		t.Fatalf("failed task left partial files: %v, %v", items, err)
	}
}

func TestAIProjectFilesRejectLinkedParent(t *testing.T) {
	parent := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(parent, "linked")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("local account cannot create symlinks: %v", err)
	}
	if err := os.Mkdir(filepath.Join(outside, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := publishAIProject(context.Background(), filepath.Join(link, "nested"), "project", []aiProjectFile{{"main.txt", "x"}}); err == nil {
		t.Fatal("published through a linked ancestor")
	}
	if _, err := os.Stat(filepath.Join(outside, "nested", "project")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected destination state: %v", err)
	}
}

func TestAIProjectFilesCreateMissingParentsTogether(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "missing", "nested")
	files := []aiProjectFile{{"pom.xml", "project"}, {"src/main/App.java", "class App {}"}}
	path, err := publishAIProject(context.Background(), parent, "demo", files)
	if err != nil || path != filepath.Join(parent, "demo") {
		t.Fatalf("published %q: %v", path, err)
	}
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(path, file.Path))
		if err != nil || string(data) != file.Content {
			t.Fatalf("%s = %q, %v", file.Path, data, err)
		}
	}
	rejected := filepath.Join(root, "never-created", "nested")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := aiProjectStopAfterFile{ctx, cancel, filepath.Join(root, ".editorx-project-*", "nested", "bad", "pom.xml")}
	if _, err := publishAIProject(stop, rejected, "bad", files); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation after the first staged file, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "never-created")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging failure exposed an intermediate directory: %v", err)
	}
	if siblings, err := os.ReadDir(root); err != nil || len(siblings) != 1 {
		t.Fatalf("canceled task left staging directories: %v, %v", siblings, err)
	}
}

type aiProjectStopAfterFile struct {
	context.Context
	cancel      context.CancelFunc
	filePattern string
}

func (c aiProjectStopAfterFile) Err() error {
	if files, _ := filepath.Glob(c.filePattern); len(files) != 0 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestAIProjectFilesConcurrentPublication(t *testing.T) {
	parent := t.TempDir()
	var group sync.WaitGroup
	results := make(chan error, 2)
	for _, value := range []string{"first", "second"} {
		group.Go(func() {
			_, err := publishAIProject(context.Background(), parent, "project", []aiProjectFile{{"one", value}, {"two", value}})
			results <- err
		})
	}
	group.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		}
	}
	first, err1 := os.ReadFile(filepath.Join(parent, "project", "one"))
	second, err2 := os.ReadFile(filepath.Join(parent, "project", "two"))
	if success != 1 || err1 != nil || err2 != nil || string(first) != string(second) {
		t.Fatalf("%d tasks published, contents %q/%q, errors %v/%v", success, first, second, err1, err2)
	}
}
