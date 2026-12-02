package editor

import (
	"slices"
	"strings"
)

type javaLambdaParameter struct {
	name, explicit string
	token          int
}
type javaSourceLambda struct {
	first, body, end    int
	parameters          []javaLambdaParameter
	types               []string
	resolving, resolved bool
}

// Lambda bodies/types belong to one query, never to the project cache.
func (query *javaSourceQuery) scanLambdas() {
	if query.lambdasReady {
		return
	}
	query.lambdasReady = true
	for arrow := 1; arrow+1 < len(query.tokens); arrow++ {
		if query.tokens[arrow].value != "-" || query.tokens[arrow+1].value != ">" {
			continue
		}
		lambda := &javaSourceLambda{first: arrow - 1, body: arrow + 2, end: len(query.tokens) - 1}
		if query.tokens[arrow-1].value == ")" {
			open, ok := query.pairs[arrow-1]
			if !ok {
				continue
			}
			lambda.first = open
			for start := open + 1; start < arrow-1; {
				end, depth := start, 0
				for end < arrow-1 {
					if query.tokens[end].value == "<" {
						depth++
					}
					if query.tokens[end].value == ">" {
						depth--
					}
					if query.tokens[end].value == "," && depth == 0 {
						break
					}
					end++
				}
				if end > start && query.tokens[end-1].identifier {
					parameter := javaLambdaParameter{name: query.tokens[end-1].value, token: end - 1}
					for start < end-1 && (query.tokens[start].value == "@" || javaModifier(query.tokens[start].value)) {
						if query.tokens[start].value == "@" {
							start = javaSkipAnnotation(query.tokens, query.pairs, start)
						} else {
							start++
						}
					}
					if start < end-1 {
						parameter.explicit, _ = javaSourceTypeName(query.tokens, start)
						if parameter.explicit == "var" {
							parameter.explicit = ""
						}
					}
					lambda.parameters = append(lambda.parameters, parameter)
				}
				start = end + 1
			}
		} else if query.tokens[arrow-1].identifier {
			lambda.parameters = []javaLambdaParameter{{name: query.tokens[arrow-1].value, token: arrow - 1}}
		} else {
			continue
		}
		if lambda.body < len(query.tokens) && query.tokens[lambda.body].value == "{" {
			if end := query.pairs[lambda.body]; end > lambda.body {
				lambda.end = end
			}
		} else {
			for end := lambda.body; end < len(query.tokens); end++ {
				if len(query.tokens[end].value) == 1 && strings.Contains(",;)}]", query.tokens[end].value) {
					lambda.end = end - 1
					break
				}
				if close := query.pairs[end]; close > end {
					end = close
				}
			}
		}
		query.lambdas = append(query.lambdas, lambda)
	}
}

func (query *javaSourceQuery) lambdaVariable(name string, at int) (string, bool) {
	query.scanLambdas()
	for i := len(query.lambdas) - 1; i >= 0; i-- {
		lambda := query.lambdas[i]
		if at < lambda.body || at > lambda.end {
			continue
		}
		for p, parameter := range lambda.parameters {
			if parameter.name != name {
				continue
			}
			if parameter.explicit != "" {
				return query.index.canonicalType(query.file, parameter.explicit, nil), true
			}
			types := query.lambdaInputs(lambda)
			if p < len(types) {
				return types[p], true
			}
			return "", true // Unknown inner parameter still shadows the outer name.
		}
	}
	return "", false
}

func (query *javaSourceQuery) enclosingCall(before int) (int, int) {
	for open := before - 1; open > 0; open-- {
		if query.tokens[open].value != "(" || !query.tokens[open-1].identifier {
			continue
		}
		close, complete := query.pairs[open]
		if complete && close < before {
			continue
		}
		argument := 0
		for i := open + 1; i < before; i++ {
			if query.tokens[i].value == "," {
				argument++
			}
			if end := query.pairs[i]; end > i && end < before {
				i = end
			}
		}
		return open, argument
	}
	return -1, -1
}

func (query *javaSourceQuery) callbackTypes(receiver, method string, argument int) []string {
	name, args := javaTypeParts(receiver)
	if len(args) == 0 {
		return nil
	}
	element := javaSubstitute(args[0], nil)
	switch name {
	case "java.util.stream.Stream", "java.util.Optional", "java.util.List", "java.util.ArrayList", "java.util.LinkedList", "java.util.Set", "java.util.Collection", "java.lang.Iterable":
		switch method {
		case "forEach", "forEachOrdered", "peek", "filter", "removeIf", "map", "flatMap", "mapToInt", "mapToLong", "mapToDouble", "ifPresent", "ifPresentOrElse", "anyMatch", "allMatch", "noneMatch", "takeWhile", "dropWhile":
			if argument == 0 {
				return []string{element}
			}
		case "sorted", "sort", "min", "max":
			if argument == 0 {
				return []string{element, element}
			}
		}
	case "java.util.Map", "java.util.HashMap", "java.util.LinkedHashMap", "java.util.SortedMap", "java.util.NavigableMap":
		if len(args) < 2 {
			return nil
		}
		value := javaSubstitute(args[1], nil)
		switch method {
		case "forEach", "replaceAll":
			if argument == 0 {
				return []string{element, value}
			}
		case "computeIfAbsent":
			if argument == 1 {
				return []string{element}
			}
		case "compute", "computeIfPresent":
			if argument == 1 {
				return []string{element, value}
			}
		case "merge":
			if argument == 2 {
				return []string{value, value}
			}
		}
	}
	return nil
}

func (query *javaSourceQuery) functionalInputs(value string) []string {
	name, args := javaTypeParts(value)
	switch name {
	case "java.util.function.Consumer", "java.util.function.Function", "java.util.function.Predicate", "java.util.function.UnaryOperator":
		if len(args) > 0 {
			return []string{javaSubstitute(args[0], nil)}
		}
	case "java.util.function.BiConsumer", "java.util.function.BiFunction", "java.util.function.BiPredicate":
		if len(args) > 1 {
			return []string{javaSubstitute(args[0], nil), javaSubstitute(args[1], nil)}
		}
	case "java.util.Comparator", "java.util.function.BinaryOperator":
		if len(args) > 0 {
			return []string{javaSubstitute(args[0], nil), javaSubstitute(args[0], nil)}
		}
	}
	var abstract []javaSourceTarget
	for _, method := range query.index.sourceMethods(value, "", -1, make(map[string]bool)) {
		if !method.method.concrete && !method.method.static && method.method.name != "equals" && method.method.name != "hashCode" && method.method.name != "toString" {
			abstract = append(abstract, method)
		}
	}
	if len(abstract) != 1 {
		return nil
	}
	method := abstract[0]
	var inputs []string
	for _, parameter := range method.method.parameters {
		inputs = append(inputs, query.index.canonicalType(method.owner.file, parameter, method.bindings))
	}
	return inputs
}

func (query *javaSourceQuery) lambdaInputs(lambda *javaSourceLambda) []string {
	if lambda.resolved || lambda.resolving {
		return lambda.types
	}
	lambda.resolving = true
	defer func() { lambda.resolving = false; lambda.resolved = true }()
	open, argument := query.enclosingCall(lambda.first)
	if open > 0 {
		method := query.tokens[open-1].value
		for _, receiver := range query.receivers(open - 1) {
			if types := query.callbackTypes(receiver, method, argument); len(types) > 0 && len(types) == len(lambda.parameters) {
				lambda.types = types
				return types
			}
			if receiver == "java.util.stream.Collectors" && (argument == 0 || (method == "toMap" || method == "toConcurrentMap") && argument == 1) && slices.Contains([]string{"toMap", "toConcurrentMap", "groupingBy", "partitioningBy", "mapping", "flatMapping"}, method) {
				outer, _ := query.enclosingCall(open - 1)
				if outer > 0 && query.tokens[outer-1].value == "collect" {
					for _, stream := range query.receivers(outer - 1) {
						name, args := javaTypeParts(stream)
						if name == "java.util.stream.Stream" && len(args) == 1 {
							lambda.types = []string{args[0]}
							return lambda.types
						}
					}
				}
			}
			var agreed []string
			for _, candidate := range query.index.sourceMethods(receiver, method, -1, make(map[string]bool)) {
				if argument >= len(candidate.method.parameters) {
					continue
				}
				bindings := make(map[string]string)
				for key, value := range candidate.bindings {
					bindings[key] = value
				}
				for i, end := range query.arguments(open) {
					if i == argument || i >= len(candidate.method.parameters) {
						continue
					}
					values := query.expression(end)
					if len(values) == 1 {
						javaInferTypeArguments(candidate.method.parameters[i], values[0], candidate.method.typeParameters, bindings)
					}
				}
				types := query.functionalInputs(query.index.canonicalType(candidate.owner.file, candidate.method.parameters[argument], bindings))
				if len(types) == 0 {
					continue
				}
				if agreed != nil && !slices.Equal(agreed, types) {
					return nil
				}
				agreed = types
			}
			if agreed != nil {
				lambda.types = agreed
				return agreed
			}
		}
	}
	for i := lambda.first - 1; i > 0; i-- {
		if slices.Contains([]string{";", "{", "}"}, query.tokens[i].value) {
			break
		}
		if query.tokens[i].value == "=" && query.tokens[i-1].identifier {
			value, _, _ := query.index.sourceVariable(query.self(), query.tokens[i-1].value, query.tokens[lambda.first].start, false, make(map[string]bool))
			lambda.types = query.functionalInputs(value)
			return lambda.types
		}
	}
	return nil
}

func (query *javaSourceQuery) lambdaArgument(open, argument int) *javaSourceLambda {
	query.scanLambdas()
	for _, lambda := range query.lambdas {
		enclosing, position := query.enclosingCall(lambda.first)
		if enclosing == open && position == argument {
			return lambda
		}
	}
	return nil
}

func (query *javaSourceQuery) callbackResult(open, argument int) string {
	if lambda := query.lambdaArgument(open, argument); lambda != nil {
		var returns []string
		if lambda.body < len(query.tokens) && query.tokens[lambda.body].value == "{" {
			for i := lambda.body + 1; i < lambda.end; i++ {
				nested := false
				for _, other := range query.lambdas {
					if other != lambda && i >= other.first && i <= other.end {
						i = other.end
						nested = true
						break
					}
				}
				if nested || query.tokens[i].value != "return" {
					continue
				}
				end := i + 1
				for end < lambda.end && query.tokens[end].value != ";" {
					if close := query.pairs[end]; close > end {
						end = close
					}
					end++
				}
				returns = append(returns, query.expression(end-1)...)
			}
		} else {
			returns = query.expression(lambda.end)
		}
		returns = javaUniqueTypes(returns)
		if len(returns) == 1 {
			return returns[0]
		}
		return ""
	}
	ends := query.arguments(open)
	if argument >= len(ends) {
		return ""
	}
	end := ends[argument]
	if end >= 2 && query.tokens[end-1].value == ":" && query.tokens[end-2].value == ":" {
		var returns []string
		for _, target := range query.call(end) {
			returns = append(returns, query.index.canonicalType(target.owner.file, target.method.returnType, target.bindings))
		}
		returns = javaUniqueTypes(returns)
		if len(returns) == 1 {
			return returns[0]
		}
	}
	for _, value := range query.expression(end) {
		name, args := javaTypeParts(value)
		if (name == "java.util.function.Function" || name == "java.util.function.BiFunction" || name == "java.util.function.UnaryOperator") && len(args) > 0 {
			return javaSubstitute(args[len(args)-1], nil)
		}
	}
	return ""
}

func (query *javaSourceQuery) libraryCallReturn(receiver string, at, open int) string {
	method := query.tokens[at].value
	name, args := javaTypeParts(receiver)
	arity := len(query.arguments(open))
	if len(args) > 0 && (name == "java.util.stream.Stream" || name == "java.util.Optional") {
		switch method {
		case "map", "flatMap":
			if arity == 1 {
				value := query.callbackResult(open, 0)
				if value == "" {
					return ""
				}
				if method == "flatMap" {
					base, _ := javaTypeParts(value)
					if base == name {
						return value
					}
					return ""
				}
				return javaTypeSpelling(name, []string{value})
			}
		case "filter", "peek", "distinct", "sorted", "limit", "skip", "takeWhile", "dropWhile", "sequential", "parallel", "unordered":
			return receiver
		case "toList":
			if name == "java.util.stream.Stream" && arity == 0 {
				return javaTypeSpelling("java.util.List", args)
			}
		case "collect":
			ends := query.arguments(open)
			if len(ends) == 1 {
				if begin := query.pairs[ends[0]]; begin > 0 {
					switch query.tokens[begin-1].value {
					case "toList":
						return javaTypeSpelling("java.util.List", args)
					case "toSet":
						return javaTypeSpelling("java.util.Set", args)
					}
				}
			}
		}
	}
	return javaLibraryReturn(receiver, method, arity)
}
