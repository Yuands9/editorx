package editor

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestJavaSourceGenericsInheritanceAndLombok(t *testing.T) {
	root := t.TempDir()
	sources := map[string]string{
		"User.java":         "package sample; import lombok.*; @Data @Builder(toBuilder=true) public class User { private String name; private boolean isActive; private Boolean enabled; private final String id; private static String shared; public String getId() { return id; } }",
		"Other.java":        "package sample; import lombok.Data; @Data class Other { private String name; }",
		"Box.java":          "package sample; class Box<T> { T value; public T getValue() { return value; } }",
		"Service.java":      "package sample; interface Service<T> { T save(T value); }",
		"Base.java":         "package sample; abstract class Base<T> implements Service<T> { public T get() { return null; } public abstract T save(T value); }",
		"Middle.java":       "package sample; abstract class Middle<U> extends Base<U> {}",
		"Child.java":        "package sample; class Child extends Middle<User> { public User save(User value) { return value; } public User get() { return super.get(); } }",
		"OtherService.java": "package sample; class OtherService implements Service<Other> { public Other save(Other value) { return value; } }",
		"Inherited.java":    "package sample; class Inherited extends Middle<User> { public User save(User value) { return value; } }",
		"Fluent.java":       "package sample; import lombok.Data; import lombok.experimental.Accessors; @Data @Accessors(fluent=true, prefix=\"m\") class Fluent { private User mUser; }",
		"Disabled.java":     "package sample; import lombok.*; @Data class Disabled { @Getter(AccessLevel.NONE) @Setter(AccessLevel.NONE) private String secret; @Getter(AccessLevel.PRIVATE) private String hidden; private String name; public String getName() { return name; } }",
		"Immutable.java":    "package sample; import lombok.Value; @Value class Immutable { User user; }",
		"Custom.java":       "package sample; import lombok.*; @Data @Builder(builderClassName=\"Maker\", builderMethodName=\"newBuilder\", buildMethodName=\"create\", setterPrefix=\"with\") class Custom { User user; public static class Maker { public Maker withUser(User user) { return this; } } }",
		"Foreign.java":      "package sample; import org.springframework.beans.factory.annotation.Value; @Value class Foreign { User user; }",
	}
	index := &javaSourceIndex{root: root, paths: projectPathModeFor(root), files: make(map[string]*javaSourceFile), types: make(map[string][]*javaSourceType)}
	for name, source := range sources {
		file := parseJavaSource(filepath.Join(root, name), source)
		index.files[index.paths.key(file.path)] = file
		for _, typ := range file.types {
			index.types[typ.fullName] = append(index.types[typ.fullName], typ)
		}
	}
	tests := []struct{ expression, token, targetFile, targetText string }{
		{"box.getValue().getName()", "getName", "User.java", "name;"},
		{"users.get(0).getName()", "getName", "User.java", "name;"},
		{"map.get(\"x\").getName()", "getName", "User.java", "name;"},
		{"optional.get().getName()", "getName", "User.java", "name;"},
		{"users.iterator().next().getName()", "getName", "User.java", "name;"},
		{"users.stream().findFirst().get().getName()", "getName", "User.java", "name;"},
		{"array[0].getName()", "getName", "User.java", "name;"},
		{"bounded.getName()", "getName", "User.java", "name;"},
		{"identity(user).getName()", "getName", "User.java", "name;"},
		{"Calls.<User>identity(null).getName()", "getName", "User.java", "name;"},
		{"Calls.<User>first(users).getName()", "getName", "User.java", "name;"},
		{"first(users).getName()", "getName", "User.java", "name;"},
		{"wild.get(0).getName()", "getName", "User.java", "name;"},
		{"inherited.get().getName()", "getName", "User.java", "name;"},
		{"child.save(user).getName()", "getName", "User.java", "name;"},
		{"service.save(user)", "save", "Child.java", "save(User"},
		{"child.get()", "get", "Child.java", "get()"},
		{"inherited.get()", "get", "Base.java", "get()"},
		{"user.getName()", "getName", "User.java", "name;"},
		{"user.setName(\"n\")", "setName", "User.java", "name;"},
		{"user.isActive()", "isActive", "User.java", "isActive;"},
		{"user.setActive(true)", "setActive", "User.java", "isActive;"},
		{"user.getEnabled()", "getEnabled", "User.java", "enabled;"},
		{"user.getId()", "getId", "User.java", "getId()"},
		{"User.builder().name(\"n\")", "name", "User.java", "name;"},
		{"User.builder().name(\"n\").build().getName()", "getName", "User.java", "name;"},
		{"user.toBuilder().name(\"n\")", "name", "User.java", "name;"},
		{"fluent.user(user).user().getName()", "getName", "User.java", "name;"},
		{"fluent.user(user)", "user", "Fluent.java", "mUser;"},
		{"immutable.getUser().getName()", "getName", "User.java", "name;"},
		{"custom.getUser().getName()", "getName", "User.java", "name;"},
		{"Custom.newBuilder().withUser(user)", "withUser", "Custom.java", "withUser(User"},
		{"Custom.newBuilder().withUser(user).create().getUser()", "getUser", "Custom.java", "user;"},
		{"disabled.getName()", "getName", "Disabled.java", "getName()"},
		{"disabled.getSecret()", "getSecret", "", ""},
		{"disabled.getHidden()", "getHidden", "", ""},
		{"disabled.setSecret(\"s\")", "setSecret", "", ""},
		{"immutable.setUser(user)", "setUser", "", ""},
		{"user.setId(\"x\")", "setId", "", ""},
		{"user.getShared()", "getShared", "", ""},
		{"user.getActive()", "getActive", "", ""},
		{"user.isEnabled()", "isEnabled", "", ""},
		{"foreign.getUser()", "getUser", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.expression, func(t *testing.T) {
			prefix := "package sample; import java.util.*; class Calls { static <V> V identity(V value) {return value;} static <V> V first(List<V> values) {return null;} <T extends User> void test(Box<User> box, List<User> users, Map<String,User> map, Optional<User> optional, User[] array, T bounded, List<? extends User> wild, User user, Service<User> service, Child child, Inherited inherited, Fluent fluent, Immutable immutable, Custom custom, Disabled disabled, Foreign foreign) { return "
			source := prefix + tt.expression + "; } }"
			path := filepath.Join(root, "Calls.java")
			file := parseJavaSource(path, source)
			index.files[index.paths.key(path)] = file
			index.types["sample.Calls"] = file.types
			at := len(prefix) + strings.Index(tt.expression, tt.token) + 1
			if strings.Contains(tt.expression, ".getName()") && tt.targetFile == "User.java" {
				completionAt := len(prefix) + strings.LastIndex(tt.expression, "getName") + 3
				found := false
				for _, item := range index.completions(path, source, completionAt) {
					if item.Label == "getName" {
						found = true
					}
				}
				if !found {
					t.Fatal("chain completion omitted generated getName")
				}
			}
			for _, action := range []string{"definition", "implementation"} {
				locations, err := index.navigate(context.Background(), path, source, at, action, nil)
				if err != nil {
					t.Fatal(err)
				}
				if tt.targetFile == "" {
					if len(locations) != 0 {
						t.Fatalf("%s unexpected target: %+v", action, locations)
					}
					continue
				}
				want := lspPositionAt(sources[tt.targetFile], strings.Index(sources[tt.targetFile], tt.targetText))
				found := false
				for _, location := range locations {
					if filepath.Base(lspURIPath(location.URI)) == tt.targetFile && location.Range.Start == want {
						found = true
					}
					if strings.HasSuffix(location.URI, "OtherService.java") {
						t.Fatalf("wrong generic implementation: %+v", locations)
					}
				}
				if !found {
					t.Fatalf("%s want %s:%+v, got %+v", action, tt.targetFile, want, locations)
				}
			}
		})
	}
	child := sources["Child.java"]
	locations, err := index.navigate(context.Background(), filepath.Join(root, "Child.java"), child, strings.Index(child, "super.get")+len("super.g"), "implementation", nil)
	if err != nil || len(locations) != 1 || filepath.Base(lspURIPath(locations[0].URI)) != "Base.java" {
		t.Fatalf("super must not dispatch back to overrides: %+v %v", locations, err)
	}
}

func TestJavaSourceOverloadsAndUnknownArguments(t *testing.T) {
	root, files := javaSourceFixture(t)
	index, err := buildJavaSourceIndex(context.Background(), root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "web", "Controller.java")
	for _, tt := range []struct {
		value     string
		count     int
		parameter string
	}{
		{"id", 1, "String input"}, {"42", 1, "int input"}, {"unknown()", 2, ""},
	} {
		source := strings.Replace(files["web/Controller.java"], "service.fetch(id)", "service.fetch("+tt.value+")", 1)
		locations, err := index.navigate(context.Background(), path, source, strings.Index(source, "service.fetch")+len("service.f"), "implementation", nil)
		if err != nil || len(locations) != tt.count {
			t.Fatalf("%s: %+v %v", tt.value, locations, err)
		}
		if tt.count == 1 {
			impl := files["impl/ServiceImpl.java"]
			want := lspPositionAt(impl, strings.Index(impl, "fetch("+tt.parameter))
			if locations[0].Range.Start != want {
				t.Fatalf("%s wrong overload: %+v", tt.value, locations)
			}
		}
	}
}
