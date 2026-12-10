package editor

import (
	"slices"
	"strings"
)

func (index *javaSourceIndex) sourceMethods(receiver, name string, arity int, visited map[string]bool) []javaSourceTarget {
	if visited[receiver] || len(visited) >= 64 {
		return nil
	}
	visited[receiver] = true
	defer delete(visited, receiver)
	var result []javaSourceTarget
	for _, typ := range index.resolveTypes(nil, receiver) {
		bindings := index.typeBindings(typ, receiver)
		seen := make(map[string]bool)
		signature := func(target javaSourceTarget) string {
			var parameters []string
			for _, parameter := range target.method.parameters {
				value := index.canonicalType(target.owner.file, parameter, target.bindings)
				base, _ := javaTypeParts(value)
				if strings.HasSuffix(value, "[]") {
					base += "[]"
				}
				parameters = append(parameters, base)
			}
			return target.method.name + "(" + strings.Join(parameters, ",") + ")"
		}
		for i := range typ.methods {
			method := &typ.methods[i]
			if method.constructor || name != "" && method.name != name ||
				arity >= 0 && !javaMethodAcceptsArity(method, arity) {
				continue
			}
			target := javaSourceTarget{owner: typ, method: method, location: method.location.in(typ.file), bindings: bindings}
			seen[signature(target)] = true
			result = append(result, target)
		}
		if typ.superBuilder && typ.builderOwner != nil {
			for _, parent := range typ.builderOwner.parents {
				value := index.canonicalType(typ.file, parent, bindings)
				_, arguments := javaTypeParts(value)
				for _, base := range index.resolveTypes(typ.file, value) {
					if base.builder == nil || !base.builder.superBuilder {
						continue
					}
					parentReceiver := javaTypeSpelling(base.builder.fullName, arguments)
					for _, inherited := range index.sourceMethods(parentReceiver, name, arity, visited) {
						key := signature(inherited)
						if seen[key] || inherited.method.static || inherited.method.private {
							continue
						}
						// Inherited setters return the current concrete builder, while
						// navigation retains the original parent field's source span.
						if inherited.returnType == "" && inherited.method.returnType != javaSelfType(inherited.owner) {
							continue
						}
						inherited.returnType = receiver
						seen[key] = true
						result = append(result, inherited)
					}
				}
			}
		}
		for _, parent := range typ.parents {
			for _, inherited := range index.sourceMethods(index.canonicalType(typ.file, parent, bindings), name, arity, visited) {
				key := signature(inherited)
				if inherited.method.private || seen[key] {
					continue
				}
				seen[key] = true
				result = append(result, inherited)
			}
		}
	}
	return result
}

func javaMethodAcceptsArity(method *javaSourceMethod, arity int) bool {
	return len(method.parameters) == arity || method.varargs && arity >= len(method.parameters)-1
}

func (index *javaSourceIndex) sourceVariable(receiver, name string, offset int, fieldsOnly bool, visited map[string]bool) (string, *javaSourceVariable, *javaSourceFile) {
	if visited[receiver] || len(visited) >= 64 {
		return "", nil, nil
	}
	visited[receiver] = true
	for _, typ := range index.resolveTypes(nil, receiver) {
		bindings := index.typeBindings(typ, receiver)
		var selected *javaSourceVariable
		for i := range typ.variables {
			variable := &typ.variables[i]
			if variable.name != name || fieldsOnly && variable.offset >= 0 {
				continue
			}
			if variable.offset >= 0 && (variable.start > offset || variable.end < offset || variable.offset > offset) {
				continue
			}
			if selected == nil || variable.offset > selected.offset {
				selected = variable
			}
		}
		if selected != nil {
			// Generic method parameters have their own bounds, independent of class T.
			for _, method := range typ.methods {
				if offset >= method.offset && offset <= method.end && method.offset >= 0 {
					for _, parameter := range method.typeParameters {
						bindings[parameter.name] = index.canonicalType(typ.file, parameter.bound, bindings)
					}
				}
			}
			return index.canonicalType(typ.file, selected.typeName, bindings), selected, typ.file
		}
		for _, parent := range typ.parents {
			if value, variable, file := index.sourceVariable(index.canonicalType(typ.file, parent, bindings), name, offset, true, visited); variable != nil {
				return value, variable, file
			}
		}
	}
	return "", nil, nil
}

type javaSourceQuery struct {
	lambdas           []*javaSourceLambda
	lambdasReady      bool
	index             *javaSourceIndex
	file              *javaSourceFile
	tokens            []javaSourceToken
	pairs             map[int]int
	owner             *javaSourceType
	offset, remaining int
}

func (index *javaSourceIndex) sourceQuery(file *javaSourceFile, tokens []javaSourceToken, offset int) *javaSourceQuery {
	return &javaSourceQuery{index: index, file: file, tokens: tokens, pairs: javaTokenPairs(tokens), owner: index.sourceTypeAt(file, offset), offset: offset, remaining: 256}
}

func (query *javaSourceQuery) self() string {
	if query.owner == nil {
		return ""
	}
	return query.index.canonicalType(query.file, javaSelfType(query.owner), query.index.typeBindings(query.owner, query.owner.fullName))
}

func (query *javaSourceQuery) canAccessMethod(target javaSourceTarget) bool {
	if !target.method.private || target.owner == query.owner {
		return true
	}
	if query.owner == nil || target.owner.file != query.owner.file {
		return false
	}
	// In Java, nested classes in the same top-level class share private access.
	packagePrefix := query.owner.file.packageName + "."
	declaringClass, _, _ := strings.Cut(strings.TrimPrefix(target.owner.fullName, packagePrefix), ".")
	callingClass, _, _ := strings.Cut(strings.TrimPrefix(query.owner.fullName, packagePrefix), ".")
	return declaringClass == callingClass
}

func (query *javaSourceQuery) arguments(open int) []int {
	close, complete := query.pairs[open]
	if !complete {
		close = len(query.tokens)
	}
	if close <= open+1 {
		return nil
	}
	var ends []int
	for i := open + 1; i < close; i++ {
		if query.tokens[i].value == "," {
			ends = append(ends, i-1)
		}
		if query.tokens[i].value == "new" {
			_, next := javaSourceTypeName(query.tokens, i+1)
			if next > i+1 {
				i = next - 1
			}
		}
		if end := query.pairs[i]; end > i {
			i = end
		}
	}
	return append(ends, close-1)
}

func (query *javaSourceQuery) typeArguments(at int) (int, []string) {
	if at < 1 || query.tokens[at-1].value != ">" {
		return at, nil
	}
	depth := 0
	for open := at - 1; open >= 0; open-- {
		switch query.tokens[open].value {
		case ">":
			depth++
		case "<":
			depth--
			if depth == 0 {
				_, arguments := javaTypeParts("Call" + javaTypeTokenText(query.tokens[open:at]))
				return open, arguments
			}
		}
	}
	return at, nil
}

func (query *javaSourceQuery) receivers(at int) []string {
	at, _ = query.typeArguments(at)
	if at >= 2 && query.tokens[at-1].value == "." {
		return query.expression(at - 2)
	}
	if at >= 3 && query.tokens[at-1].value == ":" && query.tokens[at-2].value == ":" {
		return query.expression(at - 3)
	}
	if query.owner != nil {
		return []string{query.self()}
	}
	return nil
}

func (query *javaSourceQuery) call(at int) []javaSourceTarget {
	if query.remaining <= 0 || at < 0 || at+1 >= len(query.tokens) {
		return nil
	}
	query.remaining--
	name := query.tokens[at].value
	receiverAt, explicitTypes := query.typeArguments(at)
	arity := -1
	var arguments []string
	if query.tokens[at+1].value == "(" {
		arguments = query.argumentTypes(at + 1)
		arity = len(arguments)
	}
	var result []javaSourceTarget
	direct := receiverAt >= 2 && query.tokens[receiverAt-2].value == "super"
	for _, receiver := range query.receivers(at) {
		candidates := query.index.sourceMethods(receiver, name, arity, make(map[string]bool))
		for _, candidate := range query.matchOverloads(candidates, arguments, explicitTypes) {
			candidate.direct = direct
			result = append(result, candidate)
		}
	}
	return result
}

func (query *javaSourceQuery) argumentTypes(open int) []string {
	ends := query.arguments(open)
	arguments := make([]string, len(ends))
	for argument, end := range ends {
		if query.lambdaArgument(open, argument) == nil {
			if values := query.expression(end); len(values) == 1 {
				arguments[argument] = values[0]
			}
		}
	}
	return arguments
}

func (query *javaSourceQuery) constructorOverloads(typ *javaSourceType, receiver string, open int) []javaSourceTarget {
	arguments := query.argumentTypes(open)
	bindings := query.index.typeBindings(typ, query.index.canonicalType(query.file, receiver, nil))
	var candidates []javaSourceTarget
	for i := range typ.methods {
		method := &typ.methods[i]
		if method.constructor && javaMethodAcceptsArity(method, len(arguments)) {
			candidates = append(candidates, javaSourceTarget{owner: typ, method: method, location: method.location.in(typ.file), bindings: bindings, direct: true})
		}
	}
	return query.matchOverloads(candidates, arguments, nil)
}

func (query *javaSourceQuery) matchOverloads(candidates []javaSourceTarget, arguments, explicitTypes []string) []javaSourceTarget {
	best := int(^uint(0) >> 1)
	var selected []javaSourceTarget
	for _, candidate := range candidates {
		if !query.canAccessMethod(candidate) {
			continue
		}
		bindings := make(map[string]string, len(candidate.bindings)+len(candidate.method.typeParameters))
		for key, value := range candidate.bindings {
			bindings[key] = value
		}
		inferred := make(map[string]string)
		for i, actual := range arguments {
			if i < len(candidate.method.parameters) {
				javaInferTypeArguments(candidate.method.parameters[i], actual, candidate.method.typeParameters, inferred)
			}
		}
		for i, parameter := range candidate.method.typeParameters {
			bindings[parameter.name] = query.index.canonicalType(candidate.owner.file, parameter.bound, bindings)
			if inferred[parameter.name] != "" {
				bindings[parameter.name] = inferred[parameter.name]
			}
			if i < len(explicitTypes) {
				bindings[parameter.name] = query.index.canonicalType(query.file, explicitTypes[i], nil)
			}
		}
		candidate.bindings = bindings
		score, valid := 0, true
		for i, actual := range arguments {
			parameter := candidate.method.parameters[min(i, len(candidate.method.parameters)-1)]
			parameter = query.index.canonicalType(candidate.owner.file, parameter, bindings)
			if candidate.method.varargs && i >= len(candidate.method.parameters)-1 && !strings.HasSuffix(actual, "[]") {
				parameter = strings.TrimSuffix(parameter, "[]")
				score++
			}
			difference := query.index.argumentDistance(actual, parameter)
			if difference < 0 {
				valid = false
				break
			}
			score += difference
		}
		if !valid {
			continue
		}
		if score < best {
			best, selected = score, nil
		}
		if score == best {
			selected = append(selected, candidate)
		}
	}
	return selected
}

func javaInferTypeArguments(parameter, actual string, parameters []javaSourceParameter, inferred map[string]string) {
	if actual == "" || actual == "<null>" {
		return
	}
	if slices.ContainsFunc(parameters, func(p javaSourceParameter) bool { return p.name == parameter }) {
		if prior := inferred[parameter]; prior == "" || prior == actual {
			inferred[parameter] = actual
		} else {
			inferred[parameter] = "java.lang.Object"
		}
		return
	}
	pName, pArgs := javaTypeParts(parameter)
	aName, aArgs := javaTypeParts(actual)
	if pName[strings.LastIndex(pName, ".")+1:] != aName[strings.LastIndex(aName, ".")+1:] || len(pArgs) != len(aArgs) {
		return
	}
	for i := range pArgs {
		javaInferTypeArguments(pArgs[i], aArgs[i], parameters, inferred)
	}
}

func (index *javaSourceIndex) argumentDistance(actual, parameter string) int {
	if actual == "" || parameter == "" {
		return 10
	}
	if actual == parameter {
		return 0
	}
	if actual == "<null>" {
		if javaPrimitive(parameter) {
			return -1
		}
		return 5
	}
	boxes := map[string]string{"int": "java.lang.Integer", "long": "java.lang.Long", "boolean": "java.lang.Boolean", "double": "java.lang.Double", "float": "java.lang.Float", "char": "java.lang.Character", "short": "java.lang.Short", "byte": "java.lang.Byte"}
	if boxes[actual] == parameter || boxes[parameter] == actual {
		return 2
	}
	if javaPrimitive(actual) || javaPrimitive(parameter) {
		widen := map[string][]string{"byte": {"short", "int", "long", "float", "double"}, "short": {"int", "long", "float", "double"}, "char": {"int", "long", "float", "double"}, "int": {"long", "float", "double"}, "long": {"float", "double"}, "float": {"double"}}
		if slices.Contains(widen[actual], parameter) {
			return 1
		}
		if parameter == "java.lang.Object" && boxes[actual] != "" {
			return 4
		}
		return -1
	}
	if parameter == "java.lang.Object" {
		return 4
	}
	aName, _ := javaTypeParts(actual)
	pName, _ := javaTypeParts(parameter)
	if aName == pName {
		return 0
	}
	aTypes, pTypes := index.resolveTypes(nil, aName), index.resolveTypes(nil, pName)
	for _, a := range aTypes {
		for _, p := range pTypes {
			if index.inherits(a, p, make(map[*javaSourceType]bool)) {
				return 1
			}
		}
	}
	if len(aTypes) > 0 && len(pTypes) > 0 || strings.HasPrefix(actual, "java.lang.") && strings.HasPrefix(parameter, "java.lang.") {
		return -1
	}
	return 10 // Unknown dependency inheritance stays a candidate.
}

func (query *javaSourceQuery) expression(end int) []string {
	if end < 0 || end >= len(query.tokens) || query.remaining <= 0 {
		return nil
	}
	query.remaining--
	token := query.tokens[end]
	if token.literal {
		if strings.HasPrefix(token.value, "\"") {
			return []string{"java.lang.String"}
		}
		return []string{"char"}
	}
	switch token.value {
	case "true", "false":
		return []string{"boolean"}
	case "null":
		return []string{"<null>"}
	case "this":
		if end >= 2 && query.tokens[end-1].value == "." {
			return query.expression(end - 2)
		}
		if query.owner != nil {
			return []string{query.self()}
		}
	case "super":
		var values []string
		if query.owner != nil {
			bindings := query.index.typeBindings(query.owner, query.self())
			for _, parent := range query.owner.parents {
				values = append(values, query.index.canonicalType(query.file, parent, bindings))
			}
		}
		return values
	case "]":
		open := query.pairs[end]
		var result []string
		for _, value := range query.expression(open - 1) {
			if strings.HasSuffix(value, "[]") {
				result = append(result, strings.TrimSuffix(value, "[]"))
			}
		}
		return result
	case ")":
		open, ok := query.pairs[end]
		if !ok {
			return nil
		}
		if open > 0 && (query.tokens[open-1].identifier || query.tokens[open-1].value == ">") {
			start := open - 1
			if query.tokens[start].value == ">" {
				depth := 1
				for start--; start >= 0; start-- {
					if query.tokens[start].value == ">" {
						depth++
					}
					if query.tokens[start].value == "<" {
						depth--
					}
					if depth == 0 {
						start--
						break
					}
				}
			}
			if start >= 0 {
				constructor := start
				for constructor >= 2 && query.tokens[constructor-1].value == "." {
					constructor -= 2
				}
				if constructor > 0 && query.tokens[constructor-1].value == "new" {
					name, _ := javaSourceTypeName(query.tokens, constructor)
					return []string{query.index.canonicalType(query.file, name, nil)}
				}
				if query.tokens[start].identifier {
					var result []string
					for _, candidate := range query.call(start) {
						returns := candidate.returnType
						if returns == "" {
							returns = query.index.canonicalType(candidate.owner.file, candidate.method.returnType, candidate.bindings)
						}
						result = append(result, returns)
					}
					if len(result) == 0 {
						for _, receiver := range query.receivers(start) {
							if value := query.libraryCallReturn(receiver, start, open); value != "" {
								result = append(result, value)
							}
						}
					}
					return javaUniqueTypes(result)
				}
			}
		}
		// Grouping and an explicit cast: ((User) value).
		if open+1 < end && query.tokens[open+1].value == "(" {
			if close := query.pairs[open+1]; close > open+1 && close < end {
				name, next := javaSourceTypeName(query.tokens, open+2)
				if next == close {
					return []string{query.index.canonicalType(query.file, name, nil)}
				}
			}
		}
		return query.expression(end - 1)
	}
	if token.value != "" && token.value[0] >= '0' && token.value[0] <= '9' {
		number := strings.ToLower(token.value)
		if strings.HasSuffix(number, "l") {
			return []string{"long"}
		}
		hexInteger := strings.HasPrefix(number, "0x") && !strings.ContainsAny(number, ".p")
		if !hexInteger && strings.HasSuffix(number, "f") {
			return []string{"float"}
		}
		if !hexInteger && (strings.ContainsAny(number, ".ep") || strings.HasSuffix(number, "d")) {
			return []string{"double"}
		}
		return []string{"int"}
	}
	if !token.identifier {
		return nil
	}
	if end >= 2 && query.tokens[end-1].value == "." {
		var result []string
		for _, receiver := range query.expression(end - 2) {
			if value, variable, _ := query.index.sourceVariable(receiver, token.value, query.offset, true, make(map[string]bool)); variable != nil {
				result = append(result, value)
			}
		}
		if len(result) > 0 {
			return javaUniqueTypes(result)
		}
	}
	if value, found := query.lambdaVariable(token.value, end); found {
		if value != "" {
			return []string{value}
		}
		return nil
	}
	if query.owner != nil {
		value, variable, _ := query.index.sourceVariable(query.self(), token.value, token.start, false, make(map[string]bool))
		if variable != nil {
			if value == "var" {
				for i, token := range query.tokens {
					if token.start != variable.offset || i+1 >= len(query.tokens) || query.tokens[i+1].value != "=" {
						continue
					}
					j := i + 2
					for j < len(query.tokens) && query.tokens[j].value != ";" {
						if close := query.pairs[j]; close > j {
							j = close
						}
						j++
					}
					return query.expression(j - 1)
				}
			}
			return []string{value}
		}
	}
	start := end
	for start >= 2 && query.tokens[start-1].value == "." && query.tokens[start-2].identifier {
		start -= 2
	}
	name := javaTypeTokenText(query.tokens[start : end+1])
	canonical := query.index.canonicalType(query.file, name, nil)
	if len(query.index.resolveTypes(query.file, name)) > 0 || canonical != name || strings.Contains(canonical, ".") {
		return []string{canonical}
	}
	return nil
}

func javaUniqueTypes(values []string) []string {
	var result []string
	for _, value := range values {
		if value != "" && value != "void" && !slices.Contains(result, value) {
			result = append(result, value)
		}
	}
	return result
}

func javaLibraryReturn(receiver, method string, arity int) string {
	name, args := javaTypeParts(receiver)
	if len(args) == 0 {
		return ""
	}
	switch name {
	case "java.util.List", "java.util.ArrayList", "java.util.LinkedList":
		if method == "get" && arity == 1 {
			return javaSubstitute(args[0], nil)
		}
		fallthrough
	case "java.util.Collection", "java.util.Set", "java.util.HashSet", "java.lang.Iterable":
		if method == "iterator" && arity == 0 {
			return "java.util.Iterator<" + args[0] + ">"
		}
		if (method == "stream" || method == "parallelStream") && arity == 0 {
			return "java.util.stream.Stream<" + args[0] + ">"
		}
	case "java.util.Map", "java.util.HashMap", "java.util.LinkedHashMap", "java.util.SortedMap", "java.util.NavigableMap":
		if len(args) == 2 {
			if method == "get" && arity == 1 {
				return javaSubstitute(args[1], nil)
			}
			if method == "values" && arity == 0 {
				return javaTypeSpelling("java.util.Collection", args[1:])
			}
			if method == "keySet" && arity == 0 {
				return javaTypeSpelling("java.util.Set", args[:1])
			}
			if method == "entrySet" && arity == 0 {
				return javaTypeSpelling("java.util.Set", []string{javaTypeSpelling("java.util.Map.Entry", args)})
			}
		}
	case "java.util.Map.Entry":
		if len(args) == 2 && arity == 0 {
			if method == "getKey" {
				return javaSubstitute(args[0], nil)
			}
			if method == "getValue" {
				return javaSubstitute(args[1], nil)
			}
		}
	case "java.util.Optional":
		if method == "get" && arity == 0 || method == "orElse" && arity == 1 || method == "orElseThrow" {
			return javaSubstitute(args[0], nil)
		}
	case "java.util.Iterator":
		if method == "next" && arity == 0 {
			return javaSubstitute(args[0], nil)
		}
	case "java.util.stream.Stream":
		if method == "findFirst" || method == "findAny" {
			return "java.util.Optional<" + args[0] + ">"
		}
	}
	return ""
}
