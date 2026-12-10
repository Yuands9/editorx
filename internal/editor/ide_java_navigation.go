package editor

import (
	"context"
	"slices"
	"strings"
)

func (index *javaSourceIndex) resolveTypes(file *javaSourceFile, name string) []*javaSourceType {
	name, _ = javaTypeParts(name)
	if found := index.types[name]; len(found) > 0 {
		return found
	}
	if file == nil {
		return nil
	}
	first, _, _ := strings.Cut(name, ".")
	for _, imported := range file.imports {
		if strings.HasSuffix(imported, "."+first) {
			if found := index.types[imported+strings.TrimPrefix(name, first)]; len(found) > 0 {
				return found
			}
		}
	}
	if found := index.types[strings.TrimPrefix(file.packageName+"."+name, ".")]; len(found) > 0 {
		return found
	}
	var result []*javaSourceType
	for _, typ := range file.types {
		if strings.HasSuffix(typ.fullName, "."+name) {
			result = append(result, typ)
		}
	}
	if len(result) > 0 {
		return result
	}
	for _, imported := range file.imports {
		if strings.HasSuffix(imported, ".*") {
			result = append(result, index.types[strings.TrimSuffix(imported, "*")+name]...)
		}
	}
	return result
}

func (index *javaSourceIndex) sourceTypeAt(file *javaSourceFile, offset int) *javaSourceType {
	var result *javaSourceType
	for _, typ := range file.types {
		if offset >= typ.start && offset <= typ.end && (result == nil || typ.end-typ.start < result.end-result.start) {
			result = typ
		}
	}
	return result
}

func (index *javaSourceIndex) inherits(child, parent *javaSourceType, visited map[*javaSourceType]bool) bool {
	if child == parent {
		return true
	}
	if visited[child] {
		return false
	}
	visited[child] = true
	for _, name := range child.parents {
		for _, base := range index.resolveTypes(child.file, name) {
			if index.inherits(base, parent, visited) {
				return true
			}
		}
	}
	return false
}

type javaSourceTarget struct {
	returnType string
	bindings   map[string]string
	direct     bool
	owner      *javaSourceType
	method     *javaSourceMethod
	location   lspLocation
}

func javaTokenAt(tokens []javaSourceToken, offset int) int {
	for i, token := range tokens {
		if offset >= token.start && offset < token.end || offset == token.end && token.identifier {
			return i
		}
	}
	return -1
}

func (index *javaSourceIndex) queryTargets(file *javaSourceFile, tokens []javaSourceToken, at int) []javaSourceTarget {
	if at < 0 || at >= len(tokens) || !tokens[at].identifier {
		return nil
	}
	token := tokens[at]
	query := index.sourceQuery(file, tokens, token.start)
	if query.owner != nil {
		for i := range query.owner.methods {
			method := &query.owner.methods[i]
			if method.offset == token.start {
				return []javaSourceTarget{{owner: query.owner, method: method, location: method.location.in(file), bindings: index.typeBindings(query.owner, query.self())}}
			}
		}
	}
	if start := javaConstructorStart(tokens, at); start >= 0 {
		name, _ := javaSourceTypeName(tokens[:at+1], start)
		callType, open := javaSourceTypeName(tokens, start)
		base, _ := javaTypeParts(callType)
		completeCall := name == base && open < len(tokens) && tokens[open].value == "(" && query.pairs[open] > open
		var targets []javaSourceTarget
		for _, typ := range index.resolveTypes(file, name) {
			if completeCall && slices.ContainsFunc(typ.methods, func(method javaSourceMethod) bool {
				return method.constructor && method.generated
			}) {
				if matches := query.constructorOverloads(typ, callType, open); len(matches) > 0 {
					targets = append(targets, matches...)
					continue
				}
			}
			targets = append(targets, javaSourceTarget{owner: typ, location: typ.location.in(typ.file), direct: true})
		}
		return targets
	}
	if at+1 < len(tokens) && tokens[at+1].value == "(" || at >= 2 && tokens[at-1].value == ":" && tokens[at-2].value == ":" {
		return query.call(at)
	}
	var result []javaSourceTarget
	for _, value := range query.expression(at) {
		for _, typ := range index.resolveTypes(file, value) {
			result = append(result, javaSourceTarget{owner: typ, location: typ.location.in(typ.file), bindings: index.typeBindings(typ, value)})
		}
	}
	return result
}

// Resolve the child's view of an ancestor, carrying type arguments across
// every level (UserService -> Base<User> -> Service<User>).
func (index *javaSourceIndex) ancestorBindings(receiver string, ancestor *javaSourceType, visited map[string]bool) map[string]string {
	if visited[receiver] || len(visited) >= 64 {
		return nil
	}
	visited[receiver] = true
	for _, typ := range index.resolveTypes(nil, receiver) {
		bindings := index.typeBindings(typ, receiver)
		if typ == ancestor {
			return bindings
		}
		for _, parent := range typ.parents {
			if found := index.ancestorBindings(index.canonicalType(typ.file, parent, bindings), ancestor, visited); found != nil {
				return found
			}
		}
	}
	return nil
}

func (index *javaSourceIndex) implementations(targets []javaSourceTarget) []javaSourceTarget {
	var result []javaSourceTarget
	for _, target := range targets {
		if target.direct || target.method != nil && (target.method.generated || target.method.static || target.method.private) {
			result = append(result, target)
			continue
		}
		start := len(result)
		for _, types := range index.types {
			for _, typ := range types {
				if typ.abstract {
					continue
				}
				bindings := index.ancestorBindings(typ.fullName, target.owner, make(map[string]bool))
				if bindings == nil {
					continue
				}
				compatible := true
				for _, parameter := range target.owner.typeParameters {
					expected, actual := target.bindings[parameter.name], bindings[parameter.name]
					if expected != "" && expected != "java.lang.Object" && actual != "java.lang.Object" && actual != expected {
						compatible = false
					}
				}
				if !compatible {
					continue
				}
				if target.method == nil {
					result = append(result, javaSourceTarget{owner: typ, location: typ.location.in(typ.file)})
					continue
				}
				for _, candidate := range index.sourceMethods(typ.fullName, target.method.name, len(target.method.parameters), make(map[string]bool)) {
					if !candidate.method.concrete || len(candidate.method.parameters) != len(target.method.parameters) {
						continue
					}
					matches := true
					for i, parameter := range target.method.parameters {
						left := index.canonicalType(target.owner.file, parameter, bindings)
						right := index.canonicalType(candidate.owner.file, candidate.method.parameters[i], candidate.bindings)
						if left != right {
							matches = false
							break
						}
					}
					if matches {
						result = append(result, candidate)
					}
				}
			}
		}
		if len(result) == start {
			result = append(result, target)
		}
	}
	return result
}

func javaPrimitive(name string) bool {
	switch name {
	case "byte", "char", "short", "int", "long", "float", "double", "boolean":
		return true
	}
	return false
}

func javaUniqueLocations(targets []javaSourceTarget) []lspLocation {
	var result []lspLocation
	seen := make(map[lspLocation]bool)
	for _, target := range targets {
		if !seen[target.location] {
			result = append(result, target.location)
			seen[target.location] = true
		}
	}
	slices.SortFunc(result, func(a, b lspLocation) int {
		if a.URI != b.URI {
			return strings.Compare(a.URI, b.URI)
		}
		if a.Range.Start.Line != b.Range.Start.Line {
			return a.Range.Start.Line - b.Range.Start.Line
		}
		return a.Range.Start.Character - b.Range.Start.Character
	})
	return result
}

func (index *javaSourceIndex) sameReferenceTarget(a, b javaSourceTarget) bool {
	if a.method == nil || b.method == nil {
		return a.method == nil && b.method == nil &&
			(index.inherits(a.owner, b.owner, make(map[*javaSourceType]bool)) || index.inherits(b.owner, a.owner, make(map[*javaSourceType]bool)))
	}
	if a.method == b.method {
		return true
	}
	if a.owner == b.owner || a.method.name != b.method.name || len(a.method.parameters) != len(b.method.parameters) ||
		a.method.static || b.method.static || a.method.private || b.method.private ||
		a.method.name == a.owner.name || b.method.name == b.owner.name {
		return false
	}

	// Compare an override against the ancestor as seen by the descendant.
	// Declaration bindings keep runtime argument inference from conflating two overloads.
	parentBindings := index.ancestorBindings(a.owner.fullName, b.owner, make(map[string]bool))
	if parentBindings == nil {
		a, b = b, a
		parentBindings = index.ancestorBindings(a.owner.fullName, b.owner, make(map[string]bool))
	}
	if parentBindings == nil {
		return false
	}
	childBindings := index.typeBindings(a.owner, a.owner.fullName)
	for _, target := range []struct {
		method   *javaSourceMethod
		file     *javaSourceFile
		bindings map[string]string
	}{{a.method, a.owner.file, childBindings}, {b.method, b.owner.file, parentBindings}} {
		for _, parameter := range target.method.typeParameters {
			target.bindings[parameter.name] = index.canonicalType(target.file, parameter.bound, target.bindings)
		}
	}
	for i, parameter := range a.method.parameters {
		left := index.canonicalType(a.owner.file, parameter, childBindings)
		right := index.canonicalType(b.owner.file, b.method.parameters[i], parentBindings)
		if left != right {
			return false
		}
	}
	return true
}

func (query *javaSourceQuery) variableDefinitions(at int, source string) []lspLocation {
	index, file, tokens := query.index, query.file, query.tokens
	if at+1 < len(tokens) && tokens[at+1].value == "(" ||
		at >= 2 && tokens[at-1].value == ":" && tokens[at-2].value == ":" ||
		javaConstructorStart(tokens, at) >= 0 {
		return nil
	}
	token := tokens[at]
	query.owner, query.offset, query.remaining = index.sourceTypeAt(file, token.start), token.start, 256
	if query.owner == nil {
		return nil
	}
	if at >= 2 && tokens[at-1].value == "." {
		var targets []javaSourceTarget
		for _, receiver := range query.expression(at - 2) {
			if _, variable, declaration := index.sourceVariable(receiver, token.value, token.start, true, make(map[string]bool)); variable != nil {
				targets = append(targets, javaSourceTarget{location: variable.location.in(declaration)})
			}
		}
		return javaUniqueLocations(targets)
	}
	query.scanLambdas()
	for i := len(query.lambdas) - 1; i >= 0; i-- {
		lambda := query.lambdas[i]
		if at < lambda.first || at > lambda.end {
			continue
		}
		for _, parameter := range lambda.parameters {
			if parameter.name == token.value && (at >= lambda.body || at == parameter.token) {
				return []lspLocation{javaSourceSpanAt(source, tokens[parameter.token]).in(file)}
			}
		}
	}
	_, variable, declaration := index.sourceVariable(query.self(), token.value, token.start, false, make(map[string]bool))
	// Inner classes can refer to fields from the surrounding instance.
	for enclosing := query.owner; variable == nil; {
		var outer *javaSourceType
		for _, candidate := range file.types {
			if candidate.start < enclosing.start && enclosing.end <= candidate.end &&
				(outer == nil || candidate.start > outer.start) {
				outer = candidate
			}
		}
		if outer == nil {
			break
		}
		_, variable, declaration = index.sourceVariable(outer.fullName, token.value, token.start, false, make(map[string]bool))
		enclosing = outer
	}
	if variable == nil {
		var targets []javaSourceTarget
		for i := 0; i+3 < len(tokens) && tokens[i].value != "{"; i++ {
			if tokens[i].value != "import" || tokens[i+1].value != "static" {
				continue
			}
			start := i + 2
			for i = start; i < len(tokens) && tokens[i].value != ";" && tokens[i].value != "{"; i++ {
			}
			if i < start+3 || i == len(tokens) || tokens[i].value != ";" {
				break
			}
			if name := tokens[i-1].value; name != "*" && name != token.value {
				continue
			}
			owner := javaTypeTokenText(tokens[start : i-2])
			if _, field, declared := index.sourceVariable(owner, token.value, token.start, true, make(map[string]bool)); field != nil {
				targets = append(targets, javaSourceTarget{location: field.location.in(declared)})
			}
		}
		return javaUniqueLocations(targets)
	}
	// The index keeps byte offsets for locals and parameters. Only fields
	// store a compressed source span because they can be in another file.
	if variable.offset >= 0 {
		span := javaSourceSpanAt(source, javaSourceToken{start: variable.offset, value: variable.name})
		return []lspLocation{span.in(file)}
	}
	return []lspLocation{variable.location.in(declaration)}
}

func (index *javaSourceIndex) controlClickAction(path, source string, caret int) string {
	if file := index.files[index.paths.key(path)]; file != nil {
		if owner := index.sourceTypeAt(file, caret); owner != nil {
			for _, method := range owner.methods {
				if !method.generated && method.offset <= caret && caret < method.offset+len(method.name) {
					return "callers"
				}
			}
			position := lspPositionAt(source, caret)
			for _, field := range owner.variables {
				if field.offset < 0 && field.location.line == uint32(position.Line) &&
					field.location.column <= uint32(position.Character) && uint32(position.Character) < field.location.column+field.location.length {
					return "references"
				}
			}
		}
	}
	return "definition"
}

func (index *javaSourceIndex) navigate(ctx context.Context, path, source string, caret int, action string, buffers map[string]string) ([]lspLocation, error) {
	file := index.files[index.paths.key(path)]
	if file == nil {
		return nil, nil
	}
	tokens := javaSourceTokens(source)
	at := javaTokenAt(tokens, caret)
	var variables []lspLocation
	if (action == "definition" || action == "references") && at >= 0 && tokens[at].identifier {
		variables = index.sourceQuery(file, tokens, caret).variableDefinitions(at, source)
		if action == "definition" && len(variables) != 0 {
			return variables, nil
		}
	}
	var targets []javaSourceTarget
	if len(variables) == 0 {
		targets = index.queryTargets(file, tokens, at)
	}
	if action == "implementation" {
		return javaUniqueLocations(index.implementations(targets)), nil
	}
	if action != "references" && action != "callers" {
		var destinations []javaSourceTarget
		for _, target := range targets {
			if target.method != nil && !target.method.concrete {
				destinations = append(destinations, index.implementations([]javaSourceTarget{target})...)
			} else {
				destinations = append(destinations, target)
			}
		}
		return javaUniqueLocations(destinations), nil
	}
	if len(targets) == 0 && len(variables) == 0 {
		return nil, nil
	}
	names := make(map[string]bool)
	if len(variables) != 0 {
		names[tokens[at].value] = true
	}
	for _, target := range targets {
		name := target.owner.name
		if target.method != nil {
			name = target.method.name
		}
		names[name] = true
	}
	var references []javaSourceTarget
	for key, other := range index.files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		value, ok := buffers[key]
		if !ok {
			doc, err := readDocument(other.path)
			if err != nil {
				continue
			}
			value = doc.saved
		}
		maybeReference := false
		for name := range names {
			if strings.Contains(value, name) {
				maybeReference = true
				break
			}
		}
		if !maybeReference {
			continue
		}
		otherTokens := javaSourceTokens(value)
		var variableQuery *javaSourceQuery
		if len(variables) != 0 {
			variableQuery = index.sourceQuery(other, otherTokens, 0)
		}
		for j, token := range otherTokens {
			if j%256 == 0 && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if !token.identifier || !names[token.value] {
				continue
			}
			if variableQuery != nil {
				definitions := variableQuery.variableDefinitions(j, value)
				if len(definitions) == 0 || slices.ContainsFunc(definitions, func(definition lspLocation) bool {
					return !slices.Contains(variables, definition)
				}) {
					continue
				}
				location := javaSourceLocation(other.path, value, token)
				if !slices.Contains(variables, location) {
					references = append(references, javaSourceTarget{location: location})
				}
			} else {
				candidates := index.queryTargets(other, otherTokens, j)
				matches := len(candidates) != 0 && !slices.ContainsFunc(candidates, func(candidate javaSourceTarget) bool {
					return !slices.ContainsFunc(targets, func(target javaSourceTarget) bool {
						return index.sameReferenceTarget(candidate, target)
					})
				})
				if matches {
					location := javaSourceLocation(other.path, value, token)
					if !slices.ContainsFunc(candidates, func(candidate javaSourceTarget) bool { return candidate.location == location }) {
						references = append(references, javaSourceTarget{location: location})
					}
				}
			}
			if len(references) >= directorySearchLimit {
				return javaUniqueLocations(references), nil
			}
		}
	}
	return javaUniqueLocations(references), nil
}

func (index *javaSourceIndex) completions(path, source string, caret int) []lspCompletionItem {
	file := index.files[index.paths.key(path)]
	if file == nil {
		return nil
	}
	tokens := javaSourceTokens(source[:min(caret, len(source))])
	prefix := ""
	at := len(tokens) - 1
	if at >= 0 && tokens[at].identifier && tokens[at].end == caret {
		prefix = tokens[at].value
		at--
	}
	query := index.sourceQuery(file, tokens, caret)
	var receivers []string
	member := at >= 1 && tokens[at].value == "."
	if member {
		receivers = query.expression(at - 1)
	} else if query.owner != nil {
		receivers = []string{query.self()}
	}
	names := make(map[string]bool)
	for _, receiver := range receivers {
		for _, target := range index.sourceMethods(receiver, "", -1, make(map[string]bool)) {
			if query.canAccessMethod(target) {
				names[target.method.name] = true
			}
		}
		types := index.resolveTypes(file, receiver)
		if member && len(types) == 0 {
			for _, method := range javaLoggerCompletions(receiver) {
				names[method] = true
			}
		}
		for _, typ := range types {
			for _, variable := range typ.variables {
				if variable.offset == -1 || !member && variable.start <= caret && variable.end >= caret {
					names[variable.name] = true
				}
			}
		}
	}
	if !member {
		for _, types := range index.types {
			for _, typ := range types {
				if typ.file.packageName == file.packageName || slices.Contains(file.imports, typ.fullName) || slices.Contains(file.imports, typ.file.packageName+".*") {
					names[typ.name] = true
				}
			}
		}
	}
	var selected []string
	for name := range names {
		if strings.HasPrefix(name, prefix) {
			selected = append(selected, name)
		}
	}
	slices.Sort(selected)
	var result []lspCompletionItem
	for _, name := range selected[:min(len(selected), completionItemLimit)] {
		result = append(result, lspCompletionItem{Label: name, InsertText: name})
	}
	return result
}
