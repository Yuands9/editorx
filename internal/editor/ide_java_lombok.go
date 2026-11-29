package editor

import (
	"slices"
	"strings"
	"unicode"
)

type javaLombokAnnotation struct {
	name     string
	options  map[string][]string
	location javaSourceSpan
}

func javaParseLombok(file *javaSourceFile, tokens []javaSourceToken, source string) (javaLombokAnnotation, bool) {
	if len(tokens) < 2 {
		return javaLombokAnnotation{}, false
	}
	name, next := javaSourceTypeName(tokens, 1)
	full := name
	if !strings.HasPrefix(full, "lombok.") {
		base, _, _ := strings.Cut(name, ".")
		imported := ""
		for _, entry := range file.imports {
			if strings.HasSuffix(entry, "."+base) {
				imported = entry
				break
			}
		}
		if imported == "" {
			prefix := "lombok."
			if base == "Accessors" || base == "NonFinal" || base == "SuperBuilder" && !slices.Contains(file.imports, "lombok.*") {
				prefix = "lombok.experimental."
			}
			if slices.Contains(file.imports, prefix+"*") {
				imported = prefix + base
			}
		}
		if !strings.HasPrefix(imported, "lombok.") {
			return javaLombokAnnotation{}, false
		}
		full = imported + strings.TrimPrefix(name, base)
	}
	full = strings.TrimPrefix(strings.TrimPrefix(full, "lombok."), "experimental.")
	switch full {
	case "Data", "Value", "Getter", "Setter", "Accessors", "Builder", "Builder.Default", "With", "NonFinal", "Singular", "SuperBuilder":
	default:
		return javaLombokAnnotation{}, false
	}
	annotation := javaLombokAnnotation{name: strings.Clone(full), options: make(map[string][]string), location: javaSourceSpanAt(source, tokens[0])}
	key := "value"
	for i := next; i < len(tokens); i++ {
		if i+1 < len(tokens) && tokens[i].identifier && tokens[i+1].value == "=" {
			key = strings.Clone(tokens[i].value)
			i++
			continue
		}
		if value, ok := javaLiteral(tokens[i]); ok {
			annotation.options[key] = append(annotation.options[key], value)
		} else if tokens[i].identifier {
			annotation.options[key] = append(annotation.options[key], strings.Clone(tokens[i].value))
		}
	}
	return annotation, true
}

func javaHasLombok(annotations []javaLombokAnnotation, name string) bool {
	return slices.ContainsFunc(annotations, func(a javaLombokAnnotation) bool { return a.name == name })
}

func javaLombokOption(annotations []javaLombokAnnotation, name, key string) ([]string, bool) {
	for _, annotation := range annotations {
		if annotation.name == name {
			value, ok := annotation.options[key]
			return value, ok
		}
	}
	return nil, false
}

func javaLombokEnabled(typeAnnotations, fieldAnnotations []javaLombokAnnotation, name string, defaultValue bool) bool {
	for _, annotations := range [][]javaLombokAnnotation{fieldAnnotations, typeAnnotations} {
		for _, annotation := range annotations {
			if annotation.name == name {
				return !slices.Contains(annotation.options["value"], "NONE")
			}
		}
	}
	return defaultValue
}

func javaLombokAccessorsOptions(typeAnnotations, fieldAnnotations []javaLombokAnnotation) (bool, bool, []string) {
	option := func(key string) ([]string, bool) {
		if value, ok := javaLombokOption(fieldAnnotations, "Accessors", key); ok {
			return value, true
		}
		return javaLombokOption(typeAnnotations, "Accessors", key)
	}
	fluentValues, _ := option("fluent")
	fluent := slices.Contains(fluentValues, "true")
	chainValues, explicit := option("chain")
	chain := slices.Contains(chainValues, "true") || !explicit && fluent
	prefixes, _ := option("prefix")
	return fluent, chain, prefixes
}

func javaLombokProperty(name string, prefixes []string) string {
	if len(prefixes) == 0 {
		return name
	}
	for _, prefix := range prefixes {
		if prefix == "" {
			return name
		}
		if !strings.HasPrefix(name, prefix) || len(name) == len(prefix) {
			continue
		}
		tail := []rune(strings.TrimPrefix(name, prefix))
		runes := []rune(prefix)
		if unicode.IsLetter(runes[len(runes)-1]) && unicode.IsLower(tail[0]) {
			continue
		}
		tail[0] = unicode.ToLower(tail[0])
		return string(tail)
	}
	return ""
}

func javaLombokCapitalized(name string) string {
	letters := []rune(name)
	if len(letters) == 0 {
		return name
	}
	letters[0] = unicode.ToUpper(letters[0])
	return string(letters)
}

func javaSelfType(typ *javaSourceType) string {
	var parameters []string
	for _, parameter := range typ.typeParameters {
		parameters = append(parameters, parameter.name)
	}
	return javaTypeSpelling(typ.fullName, parameters)
}

func javaLombokAccessors(typ *javaSourceType, field javaSourceVariable, typeAnnotations, fieldAnnotations []javaLombokAnnotation, modifiers map[string]bool) []javaSourceMethod {
	data, immutable := javaHasLombok(typeAnnotations, "Data"), javaHasLombok(typeAnnotations, "Value")
	getter := javaLombokEnabled(typeAnnotations, fieldAnnotations, "Getter", data || immutable)
	setter := javaLombokEnabled(typeAnnotations, fieldAnnotations, "Setter", data)
	if modifiers["static"] {
		getter = javaLombokEnabled(nil, fieldAnnotations, "Getter", false)
		setter = javaLombokEnabled(nil, fieldAnnotations, "Setter", false)
	}
	if modifiers["final"] || immutable && !javaHasLombok(fieldAnnotations, "NonFinal") {
		setter = false
	}
	fluent, chain, prefixes := javaLombokAccessorsOptions(typeAnnotations, fieldAnnotations)
	property := javaLombokProperty(field.name, prefixes)
	if property == "" {
		return nil
	}
	getName, setName := "get"+javaLombokCapitalized(property), "set"+javaLombokCapitalized(property)
	if field.typeName == "boolean" {
		getName = "is" + javaLombokCapitalized(property)
		if letters := []rune(property); len(letters) > 2 && strings.HasPrefix(property, "is") && unicode.IsUpper(letters[2]) {
			getName, setName = property, "set"+string(letters[2:])
		}
	}
	if fluent {
		getName, setName = property, property
	}
	method := func(name, returns string, parameters []string) javaSourceMethod {
		return javaSourceMethod{name: name, returnType: returns, parameters: parameters, offset: -1, concrete: true, generated: true,
			static: modifiers["static"], location: field.location}
	}
	var generated []javaSourceMethod
	privateAccess := func(name string) bool {
		for _, annotations := range [][]javaLombokAnnotation{fieldAnnotations, typeAnnotations} {
			for _, annotation := range annotations {
				if annotation.name == name {
					return slices.Contains(annotation.options["value"], "PRIVATE")
				}
			}
		}
		return false
	}
	if getter {
		get := method(getName, field.typeName, nil)
		get.private = privateAccess("Getter")
		generated = append(generated, get)
	}
	if setter {
		returns := "void"
		if chain && !modifiers["static"] {
			returns = javaSelfType(typ)
		}
		set := method(setName, returns, []string{field.typeName})
		set.private = privateAccess("Setter")
		generated = append(generated, set)
	}
	if !modifiers["static"] && javaLombokEnabled(typeAnnotations, fieldAnnotations, "With", false) {
		generated = append(generated, method("with"+javaLombokCapitalized(property), javaSelfType(typ), []string{field.typeName}))
	}
	return generated
}

func javaAddGeneratedMethod(typ *javaSourceType, method javaSourceMethod) {
	for _, existing := range typ.methods {
		if strings.EqualFold(existing.name, method.name) && (len(existing.parameters) == len(method.parameters) || existing.varargs && len(method.parameters) >= len(existing.parameters)-1) {
			return
		}
	}
	typ.methods = append(typ.methods, method)
}

func javaLombokBuilder(typ *javaSourceType, annotations []javaLombokAnnotation) *javaSourceType {
	for _, annotation := range annotations {
		if annotation.name != "Builder" && annotation.name != "SuperBuilder" {
			continue
		}
		name := typ.name + "Builder"
		if values := annotation.options["builderClassName"]; len(values) > 0 {
			name = strings.ReplaceAll(values[0], "*", typ.name)
		}
		return &javaSourceType{name: name, fullName: typ.fullName + "." + name, kind: "class", start: -1, end: -1,
			file: typ.file, location: annotation.location, typeParameters: typ.typeParameters, builderOwner: typ, superBuilder: annotation.name == "SuperBuilder"}
	}
	return nil
}

func javaLombokSingular(name string) string {
	irregular := map[string]string{"children": "child", "people": "person", "men": "man", "women": "woman", "statuses": "status", "indices": "index", "vertices": "vertex", "matrices": "matrix", "analyses": "analysis"}
	lower := strings.ToLower(name)
	for plural, singular := range irregular {
		if strings.HasSuffix(lower, plural) {
			at := len(name) - len(plural)
			if at == 0 || unicode.IsUpper([]rune(name[at:])[0]) {
				if unicode.IsUpper([]rune(name[at:])[0]) {
					singular = javaLombokCapitalized(singular)
				}
				return name[:at] + singular
			}
		}
	}
	for _, ambiguous := range []string{"series", "species", "news", "data", "fish", "sheep", "ss", "us", "is"} {
		if strings.HasSuffix(lower, ambiguous) {
			return ""
		}
	}
	if strings.HasSuffix(lower, "ies") && len(name) > 3 {
		return name[:len(name)-3] + "y"
	}
	for _, suffix := range []string{"sses", "ches", "shes", "xes", "zzes"} {
		if strings.HasSuffix(lower, suffix) {
			return name[:len(name)-2]
		}
	}
	if strings.HasSuffix(lower, "s") && len(name) > 1 {
		return name[:len(name)-1]
	}
	return ""
}

func javaLombokBuilderField(builder, typ *javaSourceType, field javaSourceVariable, annotations []javaLombokAnnotation) {
	method := func(name string, parameters []string) {
		builder.methods = append(builder.methods, javaSourceMethod{name: name, parameters: parameters, returnType: javaSelfType(builder),
			location: field.location, offset: -1, generated: true, concrete: true})
	}
	if !javaHasLombok(annotations, "Singular") {
		method(field.name, []string{field.typeName})
		return
	}
	singular := javaLombokSingular(field.name)
	if values, ok := javaLombokOption(annotations, "Singular", "value"); ok && len(values) > 0 {
		singular = values[0]
	}
	if singular == "" {
		return
	}
	// Resolve only Lombok-supported collections, not unrelated classes named List.
	name, args := javaTypeParts(field.typeName)
	if !strings.Contains(name, ".") {
		for _, imported := range typ.file.imports {
			if strings.HasSuffix(imported, "."+name) {
				name = imported
				break
			}
		}
		if name == "Iterable" {
			name = "java.lang.Iterable"
		}
		if !strings.Contains(name, ".") && slices.Contains(typ.file.imports, "java.util.*") {
			name = "java.util." + name
		}
	}
	collection := "java.util.Collection"
	arity := 1
	switch name {
	case "java.lang.Iterable", "java.util.Collection", "java.util.List", "java.util.Set", "java.util.SortedSet", "java.util.NavigableSet":
	case "java.util.Map", "java.util.SortedMap", "java.util.NavigableMap":
		collection, arity = "java.util.Map", 2
	case "com.google.common.collect.ImmutableList", "com.google.common.collect.ImmutableCollection", "com.google.common.collect.ImmutableSet", "com.google.common.collect.ImmutableSortedSet":
		collection = "java.lang.Iterable"
	case "com.google.common.collect.ImmutableMap", "com.google.common.collect.ImmutableBiMap", "com.google.common.collect.ImmutableSortedMap":
		collection, arity = "java.util.Map", 2
	default:
		return
	}
	if name == "java.lang.Iterable" {
		collection = "java.lang.Iterable"
	}
	parameters := make([]string, arity)
	for i := range parameters {
		parameters[i] = "java.lang.Object"
		if i < len(args) {
			parameters[i] = javaSubstitute(args[i], nil)
		}
	}
	method(singular, parameters)
	method(field.name, []string{javaTypeSpelling(collection, args)})
	method("clear"+javaLombokCapitalized(field.name), nil)
}

func javaFinishLombokBuilder(typ, builder *javaSourceType, annotations []javaLombokAnnotation) {
	for _, annotation := range annotations {
		if annotation.name != "Builder" && annotation.name != "SuperBuilder" {
			continue
		}
		option := func(key, fallback string) string {
			if values := annotation.options[key]; len(values) > 0 {
				return values[0]
			}
			return fallback
		}
		prefix := option("setterPrefix", "")
		for i := range builder.methods {
			if prefix != "" && len(builder.methods[i].parameters) > 0 {
				builder.methods[i].name = prefix + javaLombokCapitalized(builder.methods[i].name)
			}
		}
		builder.methods = append(builder.methods, javaSourceMethod{name: option("buildMethodName", "build"), returnType: javaSelfType(typ),
			location: annotation.location, offset: -1, generated: true, concrete: true})
		if name := option("builderMethodName", "builder"); name != "" && !(builder.superBuilder && typ.abstract) {
			javaAddGeneratedMethod(typ, javaSourceMethod{name: name, returnType: javaSelfType(builder), typeParameters: typ.typeParameters,
				location: annotation.location, offset: -1, generated: true, concrete: true, static: true})
		}
		if option("toBuilder", "false") == "true" && !(builder.superBuilder && typ.abstract) {
			javaAddGeneratedMethod(typ, javaSourceMethod{name: "toBuilder", returnType: javaSelfType(builder),
				location: annotation.location, offset: -1, generated: true, concrete: true})
		}
	}
	typ.builder = builder
	typ.file.types = append(typ.file.types, builder)
}
