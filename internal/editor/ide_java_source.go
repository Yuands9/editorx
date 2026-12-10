package editor

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The source index describes declarations, not Java bytecode or inferred types.
// Tokens and method bodies are transient; the cache retains only declarations.
type javaSourceToken struct {
	value               string
	start, end          int
	identifier, literal bool
}
type javaSourceMapping struct{ paths, verbs []string }
type javaSourceParameter struct{ name, bound string }

// All declaration tokens are on a single line; UTF-16 columns are kept for UI
// navigation without storing a URI and four machine-sized positions per member.
type javaSourceSpan struct{ line, column, length uint32 }

func javaSourceSpanAt(source string, token javaSourceToken) javaSourceSpan {
	position := lspPositionAt(source, token.start)
	length := lspPositionAt(token.value, len(token.value)).Character
	return javaSourceSpan{uint32(position.Line), uint32(position.Character), uint32(length)}
}

func (span javaSourceSpan) in(file *javaSourceFile) lspLocation {
	start := lspPosition{Line: int(span.line), Character: int(span.column)}
	return lspLocation{URI: file.uri, Range: lspRange{Start: start, End: lspPosition{Line: start.Line, Character: start.Character + int(span.length)}}}
}

type javaSourceMethod struct {
	name, returnType                              string
	parameters                                    []string
	typeParameters                                []javaSourceParameter
	mappings                                      []javaSourceMapping
	offset, end                                   int
	location                                      javaSourceSpan
	generated, static, private, varargs, concrete bool
	constructor, junit                            bool
}
type javaSourceVariable struct {
	location           javaSourceSpan
	name, typeName     string
	start, end, offset int
}
type javaSourceType struct {
	builder, builderOwner *javaSourceType
	superBuilder          bool
	typeParameters        []javaSourceParameter
	abstract              bool
	name, fullName, kind  string
	parents               []string
	start, end            int
	location              javaSourceSpan
	methods               []javaSourceMethod
	variables             []javaSourceVariable
	mappings              []javaSourceMapping
	spring                *javaSpringMetadata
	file                  *javaSourceFile
}
type javaSourceFile struct {
	path, packageName, uri string
	imports                []string
	types                  []*javaSourceType
	modified               time.Time
	size                   int64
	draft                  bool
	digest                 [32]byte
	change                 uint64
}
type javaSourceIndex struct {
	paths           projectPathMode
	root            string
	files           map[string]*javaSourceFile
	types           map[string][]*javaSourceType
	skipped         int
	sourceBytes     int64
	catalogSnapshot *projectFileSnapshot
	drafts          map[string]javaIndexDraft
}
type javaIndexDraft struct {
	digest [32]byte
	size   int64
}
type javaSourceRoute struct {
	verb, path, owner string
	location          lspLocation
}

func javaSourceTokens(source string) []javaSourceToken {
	var tokens []javaSourceToken
	for i := 0; i < len(source); {
		r, size := utf8.DecodeRuneInString(source[i:])
		if unicode.IsSpace(r) {
			i += size
			continue
		}
		if strings.HasPrefix(source[i:], "//") {
			if end := strings.IndexByte(source[i:], '\n'); end >= 0 {
				i += end
			} else {
				break
			}
			continue
		}
		if strings.HasPrefix(source[i:], "/*") {
			if end := strings.Index(source[i+2:], "*/"); end >= 0 {
				i += end + 4
			} else {
				break
			}
			continue
		}
		start := i
		if r >= '0' && r <= '9' {
			for i++; i < len(source); i++ {
				c := source[i]
				if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '.') {
					break
				}
			}
			tokens = append(tokens, javaSourceToken{value: source[start:i], start: start, end: i})
			continue
		}
		if r == '"' || r == '\'' {
			if strings.HasPrefix(source[i:], `"""`) {
				i += 3
				for i < len(source) && !strings.HasPrefix(source[i:], `"""`) {
					if source[i] == '\\' && i+1 < len(source) {
						i++
					}
					i++
				}
				i = min(i+3, len(source))
			} else {
				i += size
				for i < len(source) {
					char := source[i]
					i++
					if char == '\\' && i < len(source) {
						i++
						continue
					}
					if char == byte(r) {
						break
					}
				}
			}
			tokens = append(tokens, javaSourceToken{value: source[start:i], start: start, end: i, literal: true})
			continue
		}
		identifier := unicode.IsLetter(r) || r == '_' || r == '$'
		i += size
		if identifier {
			for i < len(source) {
				r, size = utf8.DecodeRuneInString(source[i:])
				if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '$' {
					break
				}
				i += size
			}
		}
		tokens = append(tokens, javaSourceToken{value: source[start:i], start: start, end: i, identifier: identifier})
	}
	return tokens
}

func javaTokenPairs(tokens []javaSourceToken) map[int]int {
	pairs := make(map[int]int)
	var stack []int
	for i, token := range tokens {
		if token.literal {
			continue
		}
		switch token.value {
		case "(", "{", "[":
			stack = append(stack, i)
		case ")", "}", "]":
			if len(stack) == 0 {
				continue
			}
			open := stack[len(stack)-1]
			if tokens[open].value+token.value == "()" || tokens[open].value+token.value == "{}" || tokens[open].value+token.value == "[]" {
				pairs[open], pairs[i] = i, open
				stack = stack[:len(stack)-1]
			}
		}
	}
	return pairs
}

func javaSourceLocation(path, source string, token javaSourceToken) lspLocation {
	return lspLocation{URI: lspFileURI(path), Range: lspRange{Start: lspPositionAt(source, token.start), End: lspPositionAt(source, token.end)}}
}

// Retain the full type spelling and return the first token after it.
func javaSourceTypeName(tokens []javaSourceToken, at int) (string, int) {
	if at >= len(tokens) || !tokens[at].identifier {
		return "", at
	}
	name := tokens[at].value
	at++
	for at+1 < len(tokens) && tokens[at].value == "." && tokens[at+1].identifier {
		name += "." + tokens[at+1].value
		at += 2
	}
	if at < len(tokens) && tokens[at].value == "<" {
		first := at
		depth := 0
		for at < len(tokens) {
			switch tokens[at].value {
			case "<":
				depth++
			case ">":
				depth--
			}
			at++
			if depth == 0 {
				break
			}
		}
		name += javaTypeTokenText(tokens[first:at])
	}
	for at+1 < len(tokens) && tokens[at].value == "[" && tokens[at+1].value == "]" {
		name += "[]"
		at += 2
	}
	if at+2 < len(tokens) && tokens[at].value == "." && tokens[at+1].value == "." && tokens[at+2].value == "." {
		name += "[]"
		at += 3
	}
	return name, at
}

func javaSkipAnnotation(tokens []javaSourceToken, pairs map[int]int, at int) int {
	if at >= len(tokens) || tokens[at].value != "@" {
		return at
	}
	_, next := javaSourceTypeName(tokens, at+1)
	if next < len(tokens) && tokens[next].value == "(" && pairs[next] > next {
		return pairs[next] + 1
	}
	return max(next, at+1)
}

func javaModifier(value string) bool {
	switch value {
	case "public", "private", "protected", "abstract", "static", "final", "default", "synchronized", "native", "strictfp", "transient", "volatile", "sealed":
		return true
	}
	return false
}

func parseJavaSource(path, source string) *javaSourceFile {
	file := &javaSourceFile{path: path, uri: lspFileURI(path), digest: sha256.Sum256([]byte(source))}
	tokens := javaSourceTokens(source)
	pairs := javaTokenPairs(tokens)
	for i := 0; i < len(tokens); i++ {
		if tokens[i].value == "package" || tokens[i].value == "import" {
			imported := tokens[i].value == "import"
			var name strings.Builder
			for i++; i < len(tokens) && tokens[i].value != ";"; i++ {
				if tokens[i].value != "static" {
					name.WriteString(tokens[i].value)
				}
			}
			if imported {
				file.imports = append(file.imports, name.String())
			} else {
				file.packageName = name.String()
			}
		}
	}
	var annotations []javaSourceMapping
	var lombok []javaLombokAnnotation
	var spring javaSpringAnnotations
	abstract := false
	for i := 0; i < len(tokens); i++ {
		if tokens[i].value == "@" {
			next := javaSkipAnnotation(tokens, pairs, i)
			if mapping, ok := javaParseMapping(tokens[i:next]); ok {
				annotations = append(annotations, mapping)
			}
			spring.add(file, tokens[i:next])
			if annotation, ok := javaParseLombok(file, tokens[i:next], source); ok {
				lombok = append(lombok, annotation)
			}
			i = next - 1
			continue
		}
		kind := tokens[i].value
		if kind == "abstract" {
			abstract = true
		}
		if kind != "class" && kind != "interface" && kind != "enum" && kind != "record" {
			if !javaModifier(kind) {
				annotations, lombok, abstract, spring = nil, nil, false, javaSpringAnnotations{}
			}
			continue
		}
		if i+1 >= len(tokens) || !tokens[i+1].identifier {
			continue
		}
		name := tokens[i+1]
		open := i + 2
		for open < len(tokens) && tokens[open].value != "{" && tokens[open].value != ";" {
			open++
		}
		end, ok := pairs[open]
		if !ok || end <= open {
			continue
		}
		typ := &javaSourceType{name: name.value, fullName: strings.TrimPrefix(file.packageName+"."+name.value, "."), kind: kind,
			start: tokens[open].start, end: tokens[end].end, location: javaSourceSpanAt(source, name), file: file, mappings: annotations}
		typ.abstract = abstract || kind == "interface"
		typ.typeParameters, _ = javaSourceTypeParameters(tokens, i+2)
		for _, outer := range file.types {
			if name.start > outer.start && name.start < outer.end {
				typ.fullName = outer.fullName + "." + name.value
			}
		}
		if spring.component && !typ.abstract {
			typ.addSpringBean(spring, springComponentName(typ.name), typ.fullName, typ.location)
		}
		annotations, abstract, spring = nil, false, javaSpringAnnotations{}
		_, header := javaSourceTypeParameters(tokens, i+2)
		for j := header; j < open; j++ {
			if tokens[j].value != "extends" && tokens[j].value != "implements" {
				continue
			}
			for j++; j < open; {
				parent, next := javaSourceTypeName(tokens, j)
				if parent == "" {
					break
				}
				typ.parents = append(typ.parents, parent)
				j = next
				if j >= open || tokens[j].value != "," {
					break
				}
				j++
			}
			j--
		}
		parseJavaMembers(typ, source, tokens, pairs, open+1, end, lombok)
		file.types = append(file.types, typ)
		lombok = nil
		// Top-level and nested declarations are both indexed. A method-local class is
		// not treated as a member by parseJavaMembers.
	}
	// Lombok adds missing methods to a hand-written builder, preserving user code.
	for i := len(file.types) - 1; i >= 0; i-- {
		generated := file.types[i]
		if generated.start >= 0 {
			continue
		}
		for _, declared := range file.types {
			if declared.start >= 0 && declared.fullName == generated.fullName {
				declared.builderOwner, declared.superBuilder = generated.builderOwner, generated.superBuilder
				if generated.builderOwner != nil {
					generated.builderOwner.builder = declared
				}
				for _, method := range generated.methods {
					javaAddGeneratedMethod(declared, method)
				}
				file.types = append(file.types[:i], file.types[i+1:]...)
				break
			}
		}
	}
	file.shareNames(true)
	// Freeze slices at declaration count; append growth slack is substantial in
	// DTO-heavy projects and is not needed by the immutable cache.
	for _, typ := range file.types {
		methods := make([]javaSourceMethod, len(typ.methods))
		copy(methods, typ.methods)
		typ.methods = methods
		variables := make([]javaSourceVariable, len(typ.variables))
		copy(variables, typ.variables)
		typ.variables = variables
	}
	return file
}

func (file *javaSourceFile) shareNames(clone bool) {
	// Tokens slice the temporary source. Clone retained names so the cache does
	// not keep every source body alive through a tiny identifier substring.
	names := make(map[string]string)
	intern := func(value string) string {
		if previous, ok := names[value]; ok {
			return previous
		}
		if clone {
			value = strings.Clone(value)
		}
		names[value] = value
		return value
	}
	for _, typ := range file.types {
		typ.name, typ.kind = intern(typ.name), intern(typ.kind)
		for i := range typ.parents {
			typ.parents[i] = intern(typ.parents[i])
		}
		for i := range typ.methods {
			method := &typ.methods[i]
			method.name, method.returnType = intern(method.name), intern(method.returnType)
			for j := range method.parameters {
				method.parameters[j] = intern(method.parameters[j])
			}
		}
		for i := range typ.variables {
			variable := &typ.variables[i]
			variable.name, variable.typeName = intern(variable.name), intern(variable.typeName)
		}
		if typ.spring != nil {
			for i := range typ.spring.beans {
				bean := &typ.spring.beans[i]
				bean.Qualifier, bean.TypeName = intern(bean.Qualifier), intern(bean.TypeName)
				for j, name := range bean.Names {
					bean.Names[j] = intern(name)
				}
			}
			for i := range typ.spring.injections {
				point := &typ.spring.injections[i]
				point.name, point.typeName = intern(point.name), intern(point.typeName)
			}
		}
	}
}

func parseJavaMembers(typ *javaSourceType, source string, tokens []javaSourceToken, pairs map[int]int, first, last int, typeAnnotations []javaLombokAnnotation) {
	var mappings []javaSourceMapping
	var annotations []javaLombokAnnotation
	var parameters []javaSourceParameter
	var generated []javaSourceMethod
	var spring javaSpringAnnotations
	springStart := -1
	builder := javaLombokBuilder(typ, typeAnnotations)
	constructors := javaLombokConstructorAnnotations(typ, typeAnnotations)
	immutable := javaHasLombok(typeAnnotations, "Value")
	var constructorFields javaLombokConstructorFields
	modifiers := make(map[string]bool)
	junit := false
	reset := func() {
		mappings, annotations, parameters, junit = nil, nil, nil, false
		spring, springStart = javaSpringAnnotations{}, -1
		clear(modifiers)
	}
	for i := first; i < last; {
		switch tokens[i].value {
		case "@":
			next := javaSkipAnnotation(tokens, pairs, i)
			junit = junit || javaJUnitAnnotation(typ.file, tokens[i:next])
			spring.add(typ.file, tokens[i:next])
			if springStart < 0 {
				springStart = tokens[i].start
			}
			if mapping, ok := javaParseMapping(tokens[i:next]); ok {
				mappings = append(mappings, mapping)
			}
			if annotation, ok := javaParseLombok(typ.file, tokens[i:next], source); ok {
				annotations = append(annotations, annotation)
			}
			i = next
			continue
		case "{":
			if end := pairs[i]; end > i {
				i = end + 1
			} else {
				i++
			}
			reset()
			continue
		case ";":
			reset()
			i++
			continue
		}
		if javaModifier(tokens[i].value) {
			modifiers[tokens[i].value] = true
			i++
			continue
		}
		// Skip nested type bodies here; the outer parser indexes their members separately.
		if tokens[i].value == "class" || tokens[i].value == "interface" || tokens[i].value == "enum" || tokens[i].value == "record" {
			for i < last && tokens[i].value != "{" {
				i++
			}
			continue
		}
		if tokens[i].value == "<" {
			parameters, i = javaSourceTypeParameters(tokens, i)
			continue
		}
		typeName, next := javaSourceTypeName(tokens, i)
		name := next
		if next < last && tokens[next].value == "(" {
			name = i
		} // constructor
		if name < last && tokens[name].identifier && name+1 < last && tokens[name+1].value == "(" {
			close := pairs[name+1]
			if close <= name+1 {
				i++
				continue
			}
			body := close + 1
			for body < last && tokens[body].value != "{" && tokens[body].value != ";" {
				body++
			}
			if body >= last {
				break
			}
			end := body
			if tokens[body].value == "{" && pairs[body] > body {
				end = pairs[body]
			}
			method := javaSourceMethod{name: tokens[name].value, offset: tokens[name].start, end: tokens[end].end,
				concrete: tokens[body].value == "{", junit: junit, location: javaSourceSpanAt(source, tokens[name]), mappings: mappings,
				returnType: typeName, typeParameters: parameters, static: modifiers["static"], private: modifiers["private"],
				constructor: name == i && tokens[name].value == typ.name}
			if name == i {
				method.returnType = typ.fullName
			}
			if spring.bean && method.concrete && name != i {
				typ.addSpringBean(spring, method.name, method.returnType, method.location)
			}
			var parameterSpring javaSpringAnnotations
			parameterStart := -1
			for j := name + 2; j < close; {
				if parameterStart < 0 {
					parameterStart = tokens[j].start
				}
				if tokens[j].value == "@" {
					next := javaSkipAnnotation(tokens, pairs, j)
					parameterSpring.add(typ.file, tokens[j:next])
					j = next
					continue
				}
				if javaModifier(tokens[j].value) {
					j++
					continue
				}
				parameterType, variable := javaSourceTypeName(tokens, j)
				if parameterType != "" && variable < close && tokens[variable].identifier {
					method.parameters = append(method.parameters, parameterType)
					if (spring.injected || spring.bean || name == i) && !modifiers["static"] {
						typ.addSpringInjection(parameterSpring, tokens[variable].value, parameterType,
							parameterStart, tokens[variable].end, name == i && !spring.injected)
					}
					parameterSpring, parameterStart = javaSpringAnnotations{}, -1
					if variable >= 3 && tokens[variable-1].value == "." && tokens[variable-2].value == "." {
						method.varargs = true
					}
					typ.variables = append(typ.variables, javaSourceVariable{name: tokens[variable].value, typeName: parameterType, start: tokens[name].start, end: tokens[end].end, offset: tokens[variable].start})
					j = variable + 1
					for j < close && tokens[j].value != "," {
						j++
					}
					if j < close {
						j++
					}
				} else {
					j++
				}
			}
			if method.concrete {
				javaSourceLocals(typ, tokens, pairs, body+1, end)
			}
			typ.methods = append(typ.methods, method)
			reset()
			i = end + 1
			continue
		}
		if typeName != "" && next < last && tokens[next].identifier {
			for j := next; j < last; j++ {
				if j == next || tokens[j-1].value == "," {
					if tokens[j].identifier {
						field := javaSourceVariable{name: tokens[j].value, typeName: typeName, start: typ.start, end: typ.end, offset: -1, location: javaSourceSpanAt(source, tokens[j])}
						typ.variables = append(typ.variables, field)
						if spring.injected && !modifiers["static"] {
							typ.addSpringInjection(spring, field.name, typeName, springStart, tokens[j].end, false)
						}
						generated = append(generated, javaLombokAccessors(typ, field, typeAnnotations, annotations, modifiers)...)
						final := modifiers["final"] || immutable && !javaHasLombok(annotations, "NonFinal")
						initialized := j+1 < last && tokens[j+1].value == "="
						builderDefault := builder != nil && javaHasLombok(annotations, "Builder.Default")
						if len(constructors) != 0 && !modifiers["static"] && !strings.HasPrefix(field.name, "$") {
							if !final || !initialized || builderDefault {
								constructorFields.all = append(constructorFields.all, field.typeName)
							}
							if !initialized && (final || javaHasLombok(annotations, "NonNull")) {
								constructorFields.required = append(constructorFields.required, field.typeName)
								constructorFields.unassignedFinal = constructorFields.unassignedFinal || final
							}
						}
						if builder != nil && !modifiers["static"] && (!final || !initialized || builderDefault) {
							javaLombokBuilderField(builder, typ, field, annotations)
						}
					}
				}
				if tokens[j].value == ";" {
					i = j + 1
					break
				}
				if tokens[j].value == "new" {
					if _, end := javaSourceTypeName(tokens, j+1); end > j+1 {
						j = end - 1
					}
				}
				if end := pairs[j]; end > j {
					j = end
				}
				i = j + 1
			}
		} else {
			i++
		}
		reset()
	}
	for _, method := range generated {
		javaAddGeneratedMethod(typ, method)
	}
	if len(constructors) != 0 {
		javaFinishLombokConstructors(typ, constructors, constructorFields)
	}
	if len(typeAnnotations) != 0 {
		javaAddLombokObjectMethods(typ, typeAnnotations)
		javaAddLombokLogger(typ, typeAnnotations)
	}
	if builder != nil {
		javaFinishLombokBuilder(typ, builder, typeAnnotations)
	}
}

func javaSourceLocals(typ *javaSourceType, tokens []javaSourceToken, pairs map[int]int, first, last int) {
	for i := first; i < last; i++ {
		if tokens[i].value == "@" {
			i = javaSkipAnnotation(tokens, pairs, i) - 1
			continue
		}
		if i > first && tokens[i-1].value == "." {
			continue
		}
		switch tokens[i].value {
		case "return", "throw", "new", "case", "instanceof":
			continue
		}
		name, next := javaSourceTypeName(tokens, i)
		if name == "" || next+1 >= last || !tokens[next].identifier {
			continue
		}
		switch tokens[next+1].value {
		case "=", ";", ",", ":", ")":
			if name == "var" && next+3 < last && tokens[next+2].value == "new" {
				name, _ = javaSourceTypeName(tokens, next+3)
			}
			lambdaParameter := false
			scopeEnd := tokens[last].end
			for open, close := range pairs {
				if tokens[open].value == "(" && open < next && close >= next && close+2 < len(tokens) && tokens[close+1].value == "-" && tokens[close+2].value == ">" {
					lambdaParameter = true
				}
				if tokens[open].value == "{" && open < next && close > next && close < last && tokens[close].end < scopeEnd {
					scopeEnd = tokens[close].end
				}
			}
			if !lambdaParameter {
				typ.variables = append(typ.variables, javaSourceVariable{name: tokens[next].value, typeName: name, start: tokens[next].start, end: scopeEnd, offset: tokens[next].start})
			}
		}
	}
}

func buildJavaSourceIndex(ctx context.Context, root string, previous *javaSourceIndex, buffers map[string]string) (*javaSourceIndex, error) {
	index, _, err := refreshJavaSourceIndex(ctx, root, previous, buffers, nil)
	return index, err
}

func refreshJavaSourceIndex(ctx context.Context, root string, previous *javaSourceIndex, buffers map[string]string, progress func(int, int)) (*javaSourceIndex, bool, error) {
	return refreshJavaSourceIndexFromFiles(ctx, root, previous, buffers, progress, nil)
}

func refreshJavaSourceIndexFromFiles(ctx context.Context, root string, previous *javaSourceIndex, buffers map[string]string, progress func(int, int), files *projectFileSnapshot) (*javaSourceIndex, bool, error) {
	if previous != nil && !editorPathsEqual(previous.root, root) {
		previous = nil
	}
	var drafts map[string]javaIndexDraft
	if len(buffers) != 0 {
		drafts = make(map[string]javaIndexDraft, len(buffers))
		for key, source := range buffers {
			drafts[key] = javaIndexDraft{sha256.Sum256([]byte(source)), int64(len(source))}
		}
	}
	if files != nil && previous != nil && previous.catalogSnapshot == files && progress == nil {
		if maps.Equal(previous.drafts, drafts) {
			return previous, false, ctx.Err()
		}
		if updated := previous.refreshDrafts(ctx, buffers, drafts); updated != nil {
			return updated, true, ctx.Err()
		}
	}
	shared := files
	if files == nil {
		var err error
		files, err = scanJavaSourceFiles(ctx, root)
		if err != nil {
			return nil, false, err
		}
	}
	entries := files.javaFiles
	index := &javaSourceIndex{root: root, paths: projectPathModeFor(root), files: make(map[string]*javaSourceFile, len(entries)),
		types: make(map[string][]*javaSourceType), skipped: files.javaSkipped, catalogSnapshot: shared, drafts: drafts}
	changed := previous == nil
	if progress != nil {
		progress(0, len(entries))
	}
	for i, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		if progress != nil && i > 0 {
			progress(i, len(entries))
		}
		if entry.size > 4<<20 {
			index.skipped++
			continue
		}
		key := index.paths.key(entry.path)
		source, draft := buffers[key]
		size := entry.size
		var digest [32]byte
		if draft {
			size, digest = drafts[key].size, drafts[key].digest
		}
		index.sourceBytes += size
		if index.sourceBytes > 128<<20 || len(index.files) >= 20000 {
			return nil, false, fmt.Errorf("源码索引超过 128 MiB 或 20000 个文件，请单独打开需要的子项目")
		}
		var file *javaSourceFile
		if previous != nil {
			cached := previous.files[key]
			if cached != nil && cached.path == entry.path && cached.modified.Equal(entry.modified) && cached.size == entry.size &&
				(entry.change == 0 || cached.change == entry.change) && cached.draft == draft && (!draft || cached.digest == digest) {
				file = cached
			}
		}
		if file == nil {
			changed = true
			if !draft {
				doc, err := readDocument(entry.path)
				if err != nil {
					index.skipped++
					continue
				}
				source = doc.saved
			}
			file = parseJavaSource(entry.path, source)
			file.modified, file.size, file.change, file.draft = entry.modified, entry.size, entry.change, draft
		}
		index.files[key] = file
	}
	if progress != nil {
		progress(len(entries), len(entries))
	}
	changed = changed || len(index.files) != len(previous.files)
	if !changed && previous.types != nil && previous.skipped == index.skipped {
		if previous.catalogSnapshot == shared && previous.sourceBytes == index.sourceBytes && maps.Equal(previous.drafts, drafts) {
			return previous, false, nil
		}
		reused := *previous
		reused.catalogSnapshot, reused.drafts, reused.sourceBytes = shared, drafts, index.sourceBytes
		return &reused, false, nil
	}
	for _, entry := range entries {
		if file := index.files[index.paths.key(entry.path)]; file != nil {
			for _, typ := range file.types {
				index.types[typ.fullName] = append(index.types[typ.fullName], typ)
			}
		}
	}
	return index, changed, nil
}

// A stable watcher snapshot lets an edit replace only the affected file and its type entries.
func (index *javaSourceIndex) refreshDrafts(ctx context.Context, buffers map[string]string, drafts map[string]javaIndexDraft) *javaSourceIndex {
	var changed []string
	for key, draft := range drafts {
		if prior, found := index.drafts[key]; !found || prior != draft {
			changed = append(changed, key)
		}
	}
	for key := range index.drafts {
		if _, found := drafts[key]; !found {
			changed = append(changed, key)
		}
	}
	updated := *index
	updated.drafts = drafts
	for _, key := range changed {
		file := index.files[key]
		if file == nil || ctx.Err() != nil {
			return nil
		}
		oldSize, newSize := file.size, file.size
		if prior, found := index.drafts[key]; found {
			oldSize = prior.size
		}
		if draft, found := drafts[key]; found {
			newSize = draft.size
		}
		updated.sourceBytes += newSize - oldSize
	}
	if updated.sourceBytes > 128<<20 {
		return nil
	}
	updated.files, updated.types = maps.Clone(index.files), maps.Clone(index.types)
	for _, key := range changed {
		old := index.files[key]
		source, draft := buffers[key]
		if !draft {
			doc, err := readDocument(old.path)
			if err != nil {
				return nil
			}
			source = doc.saved
		}
		file := parseJavaSource(old.path, source)
		file.modified, file.size, file.change, file.draft = old.modified, old.size, old.change, draft
		updated.files[key] = file
		names := make(map[string]bool, len(old.types)+len(file.types))
		for _, typ := range old.types {
			names[typ.fullName] = true
		}
		for _, typ := range file.types {
			names[typ.fullName] = true
		}
		for name := range names {
			var types []*javaSourceType
			for _, typ := range updated.types[name] {
				if typ.file != old {
					types = append(types, typ)
				}
			}
			for _, typ := range file.types {
				if typ.fullName == name {
					types = append(types, typ)
				}
			}
			if len(types) == 0 {
				delete(updated.types, name)
				continue
			}
			slices.SortStableFunc(types, func(a, b *javaSourceType) int { return strings.Compare(a.file.path, b.file.path) })
			updated.types[name] = types
		}
	}
	return &updated
}

func scanJavaSourceFiles(ctx context.Context, root string) (*projectFileSnapshot, error) {
	files := &projectFileSnapshot{}
	visited := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		visited++
		if visited > projectCatalogLimit {
			return fmt.Errorf("源码目录超过扫描上限，请单独打开需要的子项目")
		}
		if walkErr != nil {
			if path == root {
				return walkErr
			}
			files.javaSkipped++
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if entry.IsDir() {
			if path != root && javaSourceDirectoryExcluded(entry.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || !strings.EqualFold(filepath.Ext(path), ".java") {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			files.javaSkipped++
			return nil
		}
		files.javaFiles = append(files.javaFiles, javaSourceEntry{path: path, modified: info.ModTime(), size: info.Size()})
		return nil
	})
	return files, err
}

func javaLiteral(token javaSourceToken) (string, bool) {
	if !token.literal || !strings.HasPrefix(token.value, `"`) {
		return "", false
	}
	value, err := strconv.Unquote(token.value)
	return strings.Clone(value), err == nil
}
