package editor

import "strings"

// Type spelling is retained in declarations; substitutions are allocated only
// for a navigation request, not for every token/body in the workspace.
func javaTypeTokenText(tokens []javaSourceToken) string {
	var value strings.Builder
	for _, token := range tokens {
		switch token.value {
		case "extends", "super":
			value.WriteByte(' ')
			value.WriteString(token.value)
			value.WriteByte(' ')
		default:
			value.WriteString(token.value)
		}
	}
	return value.String()
}

func javaSourceTypeParameters(tokens []javaSourceToken, at int) ([]javaSourceParameter, int) {
	if at >= len(tokens) || tokens[at].value != "<" {
		return nil, at
	}
	start, depth := at+1, 1
	var parameters []javaSourceParameter
	for at++; at < len(tokens); at++ {
		value := tokens[at].value
		if value == "<" {
			depth++
		}
		if value == ">" {
			depth--
		}
		if depth == 0 || depth == 1 && value == "," {
			if start < at && tokens[start].identifier {
				parameter := javaSourceParameter{name: strings.Clone(tokens[start].value), bound: "java.lang.Object"}
				if start+2 < at && tokens[start+1].value == "extends" {
					parameter.bound, _ = javaSourceTypeName(tokens, start+2)
					parameter.bound = strings.Clone(parameter.bound)
				}
				parameters = append(parameters, parameter)
			}
			start = at + 1
		}
		if depth == 0 {
			return parameters, at + 1
		}
	}
	return parameters, at
}

func javaTypeParts(value string) (string, []string) {
	value = strings.TrimSpace(value)
	open := strings.IndexByte(value, '<')
	if open < 0 {
		return strings.TrimSuffix(value, "[]"), nil
	}
	name := value[:open]
	var arguments []string
	depth, start := 1, open+1
	for i := start; i < len(value); i++ {
		switch value[i] {
		case '<':
			depth++
		case '>':
			depth--
		}
		if depth == 0 || depth == 1 && value[i] == ',' {
			if argument := strings.TrimSpace(value[start:i]); argument != "" {
				arguments = append(arguments, argument)
			}
			start = i + 1
		}
		if depth == 0 {
			break
		}
	}
	return name, arguments
}

func javaTypeSpelling(name string, arguments []string) string {
	if len(arguments) == 0 {
		return name
	}
	return name + "<" + strings.Join(arguments, ",") + ">"
}

func javaSubstitute(value string, bindings map[string]string) string {
	if replacement := bindings[value]; replacement != "" && replacement != value {
		return replacement
	}
	if strings.HasSuffix(value, "[]") {
		return javaSubstitute(strings.TrimSuffix(value, "[]"), bindings) + "[]"
	}
	if strings.HasPrefix(value, "? extends ") {
		return javaSubstitute(strings.TrimPrefix(value, "? extends "), bindings)
	}
	if value == "?" || strings.HasPrefix(value, "? super ") {
		return "java.lang.Object"
	}
	name, arguments := javaTypeParts(value)
	for i := range arguments {
		arguments[i] = javaSubstitute(arguments[i], bindings)
	}
	return javaTypeSpelling(name, arguments)
}

var javaLibraryTypes = map[string]string{
	"String": "java.lang.String", "Object": "java.lang.Object", "Boolean": "java.lang.Boolean", "Integer": "java.lang.Integer",
	"Long": "java.lang.Long", "Double": "java.lang.Double", "Float": "java.lang.Float", "Character": "java.lang.Character", "Byte": "java.lang.Byte", "Short": "java.lang.Short",
	"Iterable": "java.lang.Iterable", "List": "java.util.List", "ArrayList": "java.util.ArrayList", "LinkedList": "java.util.LinkedList",
	"Collection": "java.util.Collection", "Set": "java.util.Set", "HashSet": "java.util.HashSet", "Map": "java.util.Map", "HashMap": "java.util.HashMap",
	"Optional": "java.util.Optional", "Iterator": "java.util.Iterator", "Stream": "java.util.stream.Stream",
	"SortedMap": "java.util.SortedMap", "NavigableMap": "java.util.NavigableMap", "LinkedHashMap": "java.util.LinkedHashMap",
	"Collectors": "java.util.stream.Collectors", "Comparator": "java.util.Comparator",
	"Function": "java.util.function.Function", "Consumer": "java.util.function.Consumer", "Predicate": "java.util.function.Predicate",
	"BiFunction": "java.util.function.BiFunction", "BiConsumer": "java.util.function.BiConsumer", "BiPredicate": "java.util.function.BiPredicate",
	"UnaryOperator": "java.util.function.UnaryOperator", "BinaryOperator": "java.util.function.BinaryOperator", "Supplier": "java.util.function.Supplier",
}

func (index *javaSourceIndex) canonicalType(file *javaSourceFile, value string, bindings map[string]string) string {
	if value == "" {
		return ""
	}
	if replaced := javaSubstitute(value, bindings); replaced != value {
		return index.canonicalType(file, replaced, nil)
	}
	if strings.HasSuffix(value, "[]") {
		return index.canonicalType(file, strings.TrimSuffix(value, "[]"), bindings) + "[]"
	}
	name, arguments := javaTypeParts(value)
	for i := range arguments {
		arguments[i] = index.canonicalType(file, arguments[i], bindings)
	}
	if types := index.resolveTypes(file, name); len(types) > 0 {
		name = types[0].fullName
	} else if !strings.Contains(name, ".") {
		resolved := ""
		if file != nil {
			for _, imported := range file.imports {
				if strings.HasSuffix(imported, "."+name) {
					resolved = imported
					break
				}
			}
		}
		if resolved == "" {
			if library := javaLibraryTypes[name]; library != "" {
				if strings.HasPrefix(library, "java.lang.") {
					resolved = library
				} else if file != nil {
					for _, imported := range file.imports {
						if strings.TrimSuffix(imported, "*")+name == library {
							resolved = library
							break
						}
					}
				}
			}
		}
		if resolved != "" {
			name = resolved
		}
	}
	return javaTypeSpelling(name, arguments)
}

func (index *javaSourceIndex) typeBindings(typ *javaSourceType, value string) map[string]string {
	_, arguments := javaTypeParts(value)
	bindings := make(map[string]string, len(typ.typeParameters))
	for i, parameter := range typ.typeParameters {
		bindings[parameter.name] = index.canonicalType(typ.file, parameter.bound, bindings)
		if i < len(arguments) {
			bindings[parameter.name] = arguments[i]
		}
	}
	return bindings
}
