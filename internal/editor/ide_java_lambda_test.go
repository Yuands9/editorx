package editor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func javaFixtureIndex(root string, sources map[string]string) *javaSourceIndex {
	index := &javaSourceIndex{root: root, paths: projectPathModeFor(root), files: make(map[string]*javaSourceFile), types: make(map[string][]*javaSourceType)}
	for name, source := range sources {
		file := parseJavaSource(filepath.Join(root, name), source)
		index.files[index.paths.key(file.path)] = file
		for _, typ := range file.types {
			index.types[typ.fullName] = append(index.types[typ.fullName], typ)
		}
	}
	return index
}

func TestJavaSourceSuperBuilderAndSingular(t *testing.T) {
	root := t.TempDir()
	sources := map[string]string{
		"User.java":       "package demo; import lombok.Data; @Data class User { String name; }",
		"Parent.java":     "package demo; import lombok.Getter; import lombok.Singular; import lombok.experimental.SuperBuilder; import java.util.List; @Getter @SuperBuilder(toBuilder=true) abstract class Parent<T> { T owner; @Singular List<T> items; }",
		"Child.java":      "package demo; import lombok.*; import lombok.experimental.SuperBuilder; import java.util.*; @Getter @SuperBuilder(toBuilder=true,setterPrefix=\"with\") class Child extends Parent<User> { @Singular Set<String> labels; @Singular Map<String,User> users; @Singular(\"axis\") List<User> axes; @Singular List<String> series; String title; }",
		"Grandchild.java": "package demo; import lombok.Getter; import lombok.experimental.SuperBuilder; @Getter @SuperBuilder(toBuilder=true) class Grandchild extends Child { String detail; }",
		"Simple.java":     "package demo; import lombok.*; import java.util.*; @Getter @Builder class Simple { @Singular List<User> users; @Singular SortedMap<String,User> entries; }",
	}
	probes := []struct{ expression, token, file, text string }{
		{"Child.builder().owner(user)", "owner", "Parent.java", "owner;"},
		{"Child.builder().item(user)", "item", "Parent.java", "items;"},
		{"Child.builder().owner(user).withTitle(\"t\")", "withTitle", "Child.java", "title;"},
		{"Child.builder().withLabel(\"x\")", "withLabel", "Child.java", "labels;"},
		{"Child.builder().withLabels(null)", "withLabels", "Child.java", "labels;"},
		{"Child.builder().clearLabels()", "clearLabels", "Child.java", "labels;"},
		{"Child.builder().withUser(\"key\",user)", "withUser", "Child.java", "users;"},
		{"Child.builder().withUsers(null)", "withUsers", "Child.java", "users;"},
		{"Child.builder().withAxis(user)", "withAxis", "Child.java", "axes;"},
		{"Child.builder().withAxis(user).clearAxes().build().getAxes()", "getAxes", "Child.java", "axes;"},
		{"Child.builder().withLabel(\"x\").owner(user).build().getOwner().getName()", "getName", "User.java", "name;"},
		{"child.toBuilder().item(user).withLabel(\"x\")", "withLabel", "Child.java", "labels;"},
		{"Grandchild.builder().owner(user).withLabel(\"x\").detail(\"d\")", "detail", "Grandchild.java", "detail;"},
		{"Grandchild.builder().item(user).withTitle(\"x\").build().getOwner().getName()", "getName", "User.java", "name;"},
		{"Simple.builder().user(user)", "user", "Simple.java", "users;"},
		{"Simple.builder().entry(\"x\",user)", "entry", "Simple.java", "entries;"},
		{"Simple.builder().users(null).clearUsers()", "clearUsers", "Simple.java", "users;"},
		{"Child.builder().withClearLabels()", "withClearLabels", "", ""},
		{"Child.builder().withSeries(null)", "withSeries", "", ""},
		{"Child.builder().withUser(user)", "withUser", "", ""},
		{"Parent.builder()", "builder", "", ""},
	}
	for _, probe := range probes {
		t.Run(probe.expression, func(t *testing.T) {
			prefix := "package demo; class Calls { void run(User user,Child child) { "
			source := prefix + probe.expression + "; } }"
			sources["Calls.java"] = source
			index := javaFixtureIndex(root, sources)
			at := len(prefix) + strings.Index(probe.expression, probe.token) + 1
			for _, action := range []string{"definition", "implementation"} {
				got, err := index.navigate(context.Background(), filepath.Join(root, "Calls.java"), source, at, action, nil)
				if err != nil {
					t.Fatal(err)
				}
				if probe.file == "" {
					if len(got) != 0 {
						t.Fatalf("%s unexpected %+v", action, got)
					}
					continue
				}
				want := lspPositionAt(sources[probe.file], strings.Index(sources[probe.file], probe.text))
				if len(got) != 1 || filepath.Base(lspURIPath(got[0].URI)) != probe.file || got[0].Range.Start != want {
					t.Fatalf("%s want %s:%+v got %+v", action, probe.file, want, got)
				}
			}
		})
	}
}

func TestJavaSourceLambdaNavigation(t *testing.T) {
	root := t.TempDir()
	sources := map[string]string{
		"User.java":    "package demo; import lombok.Data; import java.util.List; @Data class User { String name; List<User> children; Address address; }",
		"Address.java": "package demo; import lombok.Data; @Data class Address { String city; }",
		"Handler.java": "package demo; interface Handler<T> { void accept(T item); }",
		"Runner.java":  "package demo; import java.util.List; import java.util.function.Consumer; class Runner { void run(Handler<User> callback) {} <T> void each(List<T> list,Consumer<T> action){} }",
	}
	tests := []struct{ body, token, file, text string }{
		{"users.forEach(u -> u.getName());", "getName", "User.java", "name;"},
		{"users.forEach((u) -> { u.getName(); });", "getName", "User.java", "name;"},
		{"users.forEach((User u) -> u.getName());", "getName", "User.java", "name;"},
		{"users.stream().filter(u -> u.getName()!=null);", "getName", "User.java", "name;"},
		{"users.stream().filter(u -> true).forEach(u -> u.getName());", "getName", "User.java", "name;"},
		{"users.stream().map(u -> u.getAddress()).forEach(a -> a.getCity());", "getCity", "Address.java", "city;"},
		{"users.stream().map(u -> { return u.getAddress(); }).forEach(a -> a.getCity());", "getCity", "Address.java", "city;"},
		{"users.stream().map(User::getAddress).forEach(a -> a.getCity());", "getCity", "Address.java", "city;"},
		{"users.stream().flatMap(u -> u.getChildren().stream()).forEach(u -> u.getName());", "getName", "User.java", "name;"},
		{"users.stream().map(u -> u.getAddress()).toList().get(0).getCity();", "getCity", "Address.java", "city;"},
		{"users.stream().map(u -> u.getAddress()).collect(Collectors.toList()).get(0).getCity();", "getCity", "Address.java", "city;"},
		{"users.stream().collect(Collectors.toMap(u -> u.getName(), u -> u));", "getName", "User.java", "name;"},
		{"users.stream().collect(Collectors.groupingBy(u -> u.getName()));", "getName", "User.java", "name;"},
		{"optional.ifPresent(u -> u.getName());", "getName", "User.java", "name;"},
		{"optional.map(u -> u.getAddress()).ifPresent(a -> a.getCity());", "getCity", "Address.java", "city;"},
		{"map.forEach((k,u) -> u.getName());", "getName", "User.java", "name;"},
		{"map.computeIfPresent(\"x\",(k,u) -> { u.getName(); return u; });", "getName", "User.java", "name;"},
		{"map.merge(\"x\",user,(old,newUser) -> { old.getName(); return newUser; });", "getName", "User.java", "name;"},
		{"map.entrySet().stream().forEach(e -> e.getValue().getName());", "getName", "User.java", "name;"},
		{"users.forEach(u -> u.getChildren().forEach(c -> c.getName()));", "getName", "User.java", "name;"},
		{"runner.run(u -> u.getName());", "getName", "User.java", "name;"},
		{"runner.each(users,u -> u.getName());", "getName", "User.java", "name;"},
		{"Consumer<User> action = u -> u.getName();", "getName", "User.java", "name;"},
		{"Function<User,Address> fn = u -> u.getAddress(); users.stream().map(fn).forEach(a -> a.getCity());", "getCity", "Address.java", "city;"},
		{"unknown.accept(user -> user.getName());", "getName", "", ""},
		{"users.forEach(u -> u.getName()); u.getName();", "last:getName", "", ""},
		{"users.forEach((User u) -> u.getName()); u.getName();", "last:getName", "", ""},
		{"users.stream().map(u -> { if (flag) { return u; } return u.getAddress(); }).forEach(a -> a.getCity());", "getCity", "", ""},
		{"users.stream().map(u -> unknown(u)).forEach(a -> a.getCity());", "getCity", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.body, func(t *testing.T) {
			prefix := "package demo; import java.util.*; import java.util.function.*; import java.util.stream.*; class Calls { User user; void test(List<User> users,Optional<User> optional,Map<String,User> map, Runner runner) { "
			source := prefix + tt.body + " } }"
			sources["Calls.java"] = source
			index := javaFixtureIndex(root, sources)
			word := strings.TrimPrefix(tt.token, "last:")
			where := strings.Index(tt.body, word)
			if strings.HasPrefix(tt.token, "last:") {
				where = strings.LastIndex(tt.body, word)
			}
			at := len(prefix) + where + 1
			for _, action := range []string{"definition", "implementation"} {
				got, err := index.navigate(context.Background(), filepath.Join(root, "Calls.java"), source, at, action, nil)
				if err != nil {
					t.Fatal(err)
				}
				if tt.file == "" {
					if len(got) != 0 {
						t.Fatalf("%s unexpected %+v", action, got)
					}
					continue
				}
				want := lspPositionAt(sources[tt.file], strings.Index(sources[tt.file], tt.text))
				if len(got) != 1 || filepath.Base(lspURIPath(got[0].URI)) != tt.file || got[0].Range.Start != want {
					t.Fatalf("%s want %s:%+v got %+v", action, tt.file, want, got)
				}
			}
			if tt.file != "" {
				found := false
				for _, item := range index.completions(filepath.Join(root, "Calls.java"), source, at+2) {
					if item.Label == word {
						found = true
					}
				}
				if !found {
					t.Fatal("lambda completion missing", word)
				}
			}
		})
	}
}

func TestJavaSourceSuperBuilderIncrementalParent(t *testing.T) {
	root := t.TempDir()
	parent := "package sample; import lombok.experimental.SuperBuilder; @SuperBuilder class Parent { String owner; }"
	child := "package sample; import lombok.experimental.SuperBuilder; @SuperBuilder class Child extends Parent { String name; }"
	calls := "package sample; class Calls { void run() { Child.builder().owner(\"x\").name(\"n\"); } }"
	for name, source := range map[string]string{"Parent.java": parent, "Child.java": child, "Calls.java": calls} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	first, err := buildJavaSourceIndex(context.Background(), root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	buffers := map[string]string{
		first.paths.key(filepath.Join(root, "Parent.java")): strings.ReplaceAll(parent, "owner", "principal"),
		first.paths.key(filepath.Join(root, "Calls.java")):  strings.ReplaceAll(calls, "owner", "principal"),
	}
	second, err := buildJavaSourceIndex(context.Background(), root, first, buffers)
	if err != nil {
		t.Fatal(err)
	}
	if first.files[first.paths.key(filepath.Join(root, "Child.java"))] != second.files[first.paths.key(filepath.Join(root, "Child.java"))] {
		t.Fatal("unchanged subclass reparsed")
	}
	path := filepath.Join(root, "Calls.java")
	for _, probe := range []struct {
		index        *javaSourceIndex
		source, word string
	}{
		{first, calls, "owner"}, {second, buffers[first.paths.key(path)], "principal"},
	} {
		locations, err := probe.index.navigate(context.Background(), path, probe.source, strings.Index(probe.source, probe.word)+1, "definition", nil)
		if err != nil || len(locations) != 1 || filepath.Base(lspURIPath(locations[0].URI)) != "Parent.java" {
			t.Fatalf("cached parent %s: %+v %v", probe.word, locations, err)
		}
	}
	locations, err := second.navigate(context.Background(), path, calls, strings.Index(calls, "owner")+1, "definition", nil)
	if err != nil || len(locations) != 0 {
		t.Fatal("stale inherited builder field", locations, err)
	}
}

func TestJavaSourceCompactUnicodeLocation(t *testing.T) {
	root := t.TempDir()
	source := "package sample;\nimport lombok.Data;\n@Data class 用户 {\n String 名称;\n}\nclass 调用 { void run(用户 user) { user.get名称(); } }"
	index := javaFixtureIndex(root, map[string]string{"用户.java": source})
	locations, err := index.navigate(context.Background(), filepath.Join(root, "用户.java"), source, strings.Index(source, "get名称")+3, "definition", nil)
	want := lspPositionAt(source, strings.Index(source, "名称;"))
	if err != nil || len(locations) != 1 || locations[0].Range.Start != want || locations[0].Range.End.Character != want.Character+2 {
		t.Fatalf("compressed UTF-16 span: %+v %v", locations, err)
	}
}
