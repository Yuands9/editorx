package editor

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestJavaSourceLombokGeneratedConstructorsAndLoggers(t *testing.T) {
	const declarations = `package demo;
import java.util.HashMap;
import java.util.Map;
import lombok.*;

@NoArgsConstructor(force = true)
@RequiredArgsConstructor
@AllArgsConstructor
class Config {
    private final String name;
    @NonNull private String path;
    private int count;
    private final Map<String,Integer> fixed = new HashMap<String,Integer>();
    private static int shared;
    Config(long manual) { name = "manual"; }
}

@Data(staticConstructor = "of")
class Box<T> {
    private final T value;
}

@Value
class Immutable {
    String description;
    String category = "constant";
}

@Data(staticConstructor = "unused")
class HandWritten {
    private final int value;
    HandWritten(int value) { this.value = value; }
    public int hashCode() { return value; }
}

@NoArgsConstructor(access = AccessLevel.NONE)
@AllArgsConstructor(access = AccessLevel.PRIVATE)
class Restricted {
    final int value;
}
`
	const callers = `package demo;
import lombok.extern.slf4j.*;
@Slf4j(topic = "fixture")
class Calls {
    void run() {
        new Config();
        new Config("n", "p");
        new Config("n", "p", 1);
        new Config(8L);
        new Immutable("description");
        Box.of("text").getValue();
        Box.of(7).toString();
        HandWritten.unused(1);
        new Restricted(1);
        log.info("hello");
    }
}
@lombok.extern.log4j.Log4j2
class Log4jCalls {
    void run() { log.warn("hello"); }
}
@Slf4j
class CustomCalls {
    private final CustomLog log = new CustomLog();
    void run() { log.custom(); }
}
class CustomLog { void custom() {} }
`
	root := t.TempDir()
	models := filepath.Join(root, "Config.java")
	path := filepath.Join(root, "Calls.java")
	for file, source := range map[string]string{models: declarations, path: callers} {
		if err := os.WriteFile(file, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	index, err := buildJavaSourceIndex(ctx, root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	check := func(index *javaSourceIndex) {
		t.Helper()
		for _, expected := range []struct {
			call, name, target, targetPath string
		}{
			{"new Config()", "Config", "@NoArgsConstructor(force", models},
			{`new Config("n", "p")`, "Config", "@RequiredArgsConstructor", models},
			{`new Config("n", "p", 1)`, "Config", "@AllArgsConstructor\n", models},
			{"new Config(8L)", "Config", "Config(long manual)", models},
			{`new Immutable("description")`, "Immutable", "@Value", models},
			{`Box.of("text")`, "of", `@Data(staticConstructor = "of")`, models},
			{`Box.of("text").getValue()`, "getValue", "value;", models},
			{"Box.of(7).toString()", "toString", `@Data(staticConstructor = "of")`, models},
			{"new Restricted(1)", "Restricted", "Restricted {", models},
			{"log.info", "log", "@Slf4j(topic", path},
			{"log.warn", "log", "@lombok.extern.log4j.Log4j2", path},
			{"log.custom", "log", "log = new CustomLog", path},
		} {
			source := declarations
			if expected.targetPath == path {
				source = callers
			}
			offset := strings.Index(callers, expected.call) + strings.Index(expected.call, expected.name)
			want := lspPositionAt(source, strings.Index(source, expected.target))
			locations, err := index.navigate(ctx, path, callers, offset+1, "definition", nil)
			if err != nil || len(locations) != 1 || locations[0].URI != lspFileURI(expected.targetPath) || locations[0].Range.Start != want {
				t.Errorf("%s: definition %v, error %v, want %s:%v", expected.call, locations, err, expected.targetPath, want)
			}
		}
		for _, expected := range []struct{ call, item string }{
			{"log.info", "info"}, {"log.warn", "warn"}, {"log.custom", "custom"}, {".getValue()", "getValue"},
		} {
			caret := strings.Index(callers, expected.call) + strings.Index(expected.call, expected.item) + 1
			if !slices.ContainsFunc(index.completions(path, callers, caret), func(item lspCompletionItem) bool { return item.Label == expected.item }) {
				t.Errorf("%s missing %s completion", expected.call, expected.item)
			}
		}
		problems := index.unresolvedJavaMethods(ctx, path, callers, nil)
		if len(problems) != 1 || problems[0].method != "unused" {
			t.Errorf("only the suppressed static factory should be reported: %+v", problems)
		}
	}
	check(index)
	for key, file := range index.files {
		restored, err := file.disk(root).source(root)
		if err != nil {
			t.Fatal(err)
		}
		index.files[key] = restored
		for _, typ := range restored.types {
			index.types[typ.fullName] = []*javaSourceType{typ}
		}
	}
	check(index)
}
