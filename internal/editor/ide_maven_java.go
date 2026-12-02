package editor

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func nearestMavenModule(path, project string) ideBuildTarget {
	if path == "" {
		return ideBuildTarget{}
	}
	for directory := filepath.Dir(path); project == "" || gitPathWithin(project, directory); {
		if info, err := os.Stat(mavenPomPath(directory)); err == nil && !info.IsDir() {
			return ideBuildTarget{directory, "Maven"}
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			break
		}
		directory = parent
	}
	return ideBuildTarget{}
}

func (index *javaSourceIndex) mavenJavaDefinition(ctx context.Context, target ideBuildTarget, prefs ideJavaSettings, path, source string, caret int) javaDependency {
	file := index.files[index.paths.key(path)]
	if file == nil {
		return javaDependency{}
	}
	tokens := javaSourceTokens(source)
	at := javaTokenAt(tokens, caret)
	if at < 0 || !tokens[at].identifier {
		return javaDependency{}
	}
	name := tokens[at].value
	var qualified []string
	var method string
	arity := -1
	if start := javaConstructorStart(tokens, at); start >= 0 {
		typeName, _ := javaSourceTypeName(tokens[:at+1], start)
		qualified = mavenJavaTypeNames(file, typeName)
	} else if at > 0 && (tokens[at-1].value == "." || tokens[at-1].value == ":") &&
		(at+1 < len(tokens) && tokens[at+1].value == "(" || tokens[at-1].value == ":") {
		query := index.sourceQuery(file, tokens, tokens[at].start)
		method = name
		if at+1 < len(tokens) && tokens[at+1].value == "(" {
			arity = len(query.arguments(at + 1))
		}
		for _, receiver := range query.receivers(at) {
			qualified = append(qualified, mavenJavaTypeNames(file, receiver)...)
		}
		if len(qualified) == 0 && at >= 2 && tokens[at-1].value == "." {
			qualified = mavenJavaTypeNames(file, tokens[at-2].value)
		}
	} else {
		qualified = mavenJavaTypeNames(file, name)
	}
	if len(qualified) == 0 {
		return javaDependency{}
	}
	read, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	libraries := mavenLocalLibraries(read, target, prefs)
	for _, library := range libraries {
		if read.Err() != nil {
			break
		}
		if library.artifact == "" {
			continue
		}
		if dependency, ok := mavenJavaLibrarySource(library, qualified, method, arity); ok {
			return dependency
		}
	}
	return javaDependency{}
}

func mavenJavaTypeNames(file *javaSourceFile, spelling string) []string {
	name, _ := javaTypeParts(spelling)
	name = strings.TrimSuffix(name, "[]")
	if name == "" || javaPrimitive(name) || strings.HasPrefix(name, "java.") || strings.HasPrefix(name, "jdk.") {
		return nil
	}
	first, _, _ := strings.Cut(name, ".")
	var names []string
	for _, imported := range file.imports {
		if strings.HasSuffix(imported, "."+first) {
			names = append(names, imported+strings.TrimPrefix(name, first))
		} else if strings.HasSuffix(imported, ".*") && !strings.Contains(name, ".") {
			names = append(names, strings.TrimSuffix(imported, "*")+name)
		}
	}
	if strings.Contains(name, ".") && (first[0] >= 'a' && first[0] <= 'z') {
		names = append(names, name)
	}
	return names
}

func mavenJavaClassEntry(name string) string {
	parts := strings.Split(name, ".")
	for i, part := range parts {
		if len(part) > 0 && part[0] >= 'A' && part[0] <= 'Z' {
			return strings.Join(parts[:i+1], "/") + strings.ReplaceAll(strings.TrimPrefix(name, strings.Join(parts[:i+1], ".")), ".", "$")
		}
	}
	return strings.Join(parts, "/")
}

func mavenJavaLibrarySource(library mavenLocalLibrary, names []string, method string, arity int) (javaDependency, bool) {
	binary, err := zip.OpenReader(library.artifact)
	if err != nil {
		return javaDependency{}, false
	}
	var qualified, className string
	for _, name := range names {
		entry := mavenJavaClassEntry(name)
		if slices.ContainsFunc(binary.File, func(file *zip.File) bool { return file.Name == entry+".class" }) {
			qualified, className = name, entry
			break
		}
	}
	binary.Close()
	if qualified == "" {
		return javaDependency{}, false
	}
	top, _, _ := strings.Cut(className, "$")
	sourceName := top + ".java"
	result := javaDependency{name: filepath.Base(sourceName)}
	if library.sources != "" {
		if archive, err := zip.OpenReader(library.sources); err == nil {
			defer archive.Close()
			if file, err := archive.Open(sourceName); err == nil {
				defer file.Close()
				if data, err := io.ReadAll(io.LimitReader(file, (2<<20)+1)); err == nil && len(data) <= 2<<20 {
					result.source = string(data)
					parsed := parseJavaSource(sourceName, result.source)
					for _, typ := range parsed.types {
						if typ.fullName != qualified {
							continue
						}
						result.location = typ.location.in(parsed)
						for _, member := range typ.methods {
							if method != "" && member.name == method && (arity < 0 || arity == len(member.parameters)) {
								result.location = member.location.in(parsed)
								result.method = member.name
								break
							}
						}
						break
					}
					return result, true
				}
			}
		}
	}
	result.name = filepath.Base(top) + ".txt"
	result.source = fmt.Sprintf("%s\n\nMaven: %s:%s:%s\nJAR: %s\n\n%s",
		qualified, library.Group, library.Name, library.Version, library.artifact,
		uiText("本地只有编译后的类。Maven 源码包下载到本地仓库后可查看源码。"))
	return result, true
}
