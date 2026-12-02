package editor

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type javaSpringMetadata struct {
	beans      []javaSpringBean
	injections []javaSpringInjection
}

type javaSpringBean struct {
	Names               []string
	Qualifier, TypeName string
	Primary             bool
	Location            javaDiskSpan
}

type javaSpringInjection struct {
	name, typeName, qualifier string
	start, end                int
	resource, implicit        bool
}

type javaSpringAnnotations struct {
	component, bean, primary, injected, resource bool
	names                                        []string
	qualifier                                    string
}

func (a *javaSpringAnnotations) add(file *javaSourceFile, tokens []javaSourceToken) {
	name, next := javaSourceTypeName(tokens, 1)
	dot := strings.LastIndexByte(name, '.')
	pkg, short := name[:dot+1], name[dot+1:]
	var packages []string
	switch short {
	case "Component", "Service", "Repository", "Controller":
		packages = []string{"org.springframework.stereotype"}
	case "RestController":
		packages = []string{"org.springframework.web.bind.annotation"}
	case "Configuration", "Bean", "Primary":
		packages = []string{"org.springframework.context.annotation"}
	case "Autowired", "Qualifier":
		packages = []string{"org.springframework.beans.factory.annotation"}
	case "Resource":
		packages = []string{"jakarta.annotation", "javax.annotation"}
	case "Inject", "Named":
		packages = []string{"jakarta.inject", "javax.inject"}
	default:
		return
	}
	if pkg != "" {
		if !slices.Contains(packages, strings.TrimSuffix(pkg, ".")) {
			return
		}
	} else if !slices.ContainsFunc(file.imports, func(imported string) bool {
		for _, candidate := range packages {
			if imported == candidate+"."+short || imported == candidate+".*" {
				return true
			}
		}
		return false
	}) {
		return
	}
	var names []string
	if next+1 < len(tokens) && tokens[next].value == "(" {
		argument := next + 1
		if argument+1 < len(tokens) && tokens[argument+1].value == "=" {
			key := tokens[argument].value
			if key == "value" || key == "name" {
				argument += 2
			}
		}
		if argument < len(tokens) && tokens[argument].value == "{" {
			for argument++; argument < len(tokens) && tokens[argument].value != "}"; argument++ {
				token := tokens[argument]
				if token.literal && strings.HasPrefix(token.value, "\"") {
					if value, err := strconv.Unquote(token.value); err == nil && value != "" {
						names = append(names, value)
					}
				}
			}
		} else if argument < len(tokens) && tokens[argument].literal && strings.HasPrefix(tokens[argument].value, "\"") {
			if value, err := strconv.Unquote(tokens[argument].value); err == nil && value != "" {
				names = append(names, value)
			}
		}
	}
	switch short {
	case "Bean":
		a.bean, a.names = true, names
	case "Primary":
		a.primary = true
	case "Qualifier":
		if len(names) != 0 {
			a.qualifier = names[0]
		}
	case "Resource":
		a.injected, a.resource = true, true
		if len(names) != 0 {
			a.qualifier = names[0]
		}
	case "Autowired", "Inject":
		a.injected = true
	default:
		a.component, a.names = true, names
	}
}

func (typ *javaSourceType) addSpringBean(annotations javaSpringAnnotations, fallback, typeName string, location javaSourceSpan) {
	if typ.spring == nil {
		typ.spring = &javaSpringMetadata{}
	}
	names := annotations.names
	if len(names) == 0 {
		names = []string{fallback}
	}
	typ.spring.beans = append(typ.spring.beans, javaSpringBean{
		Names: names, Qualifier: annotations.qualifier, TypeName: typeName,
		Primary: annotations.primary, Location: location.disk(),
	})
}

func springComponentName(name string) string {
	value := []rune(name)
	if len(value) > 1 && unicode.IsUpper(value[1]) {
		return name
	}
	value[0] = unicode.ToLower(value[0])
	return string(value)
}

func (typ *javaSourceType) addSpringInjection(options javaSpringAnnotations, name, typeName string, start, end int, implicit bool) {
	if typ.spring == nil {
		typ.spring = &javaSpringMetadata{}
	}
	typ.spring.injections = append(typ.spring.injections, javaSpringInjection{
		name: name, typeName: typeName, qualifier: options.qualifier,
		start: start, end: end, resource: options.resource, implicit: implicit,
	})
}

func springTypeName(file *javaSourceFile, name string) string {
	name, _ = javaTypeParts(name)
	first, _, _ := strings.Cut(name, ".")
	for _, imported := range file.imports {
		if strings.HasSuffix(imported, "."+first) {
			return imported + strings.TrimPrefix(name, first)
		}
	}
	firstRune, _ := utf8.DecodeRuneInString(first)
	if strings.Contains(name, ".") && unicode.IsLower(firstRune) {
		return name
	}
	return strings.TrimPrefix(file.packageName+"."+name, ".")
}

func (index *javaSourceIndex) springInjectionLocations(ctx context.Context, path, source string, caret int) []lspLocation {
	current := parseJavaSource(path, source)
	owner := index.sourceTypeAt(current, caret)
	if owner == nil || owner.spring == nil {
		return nil
	}
	constructors := 0
	for _, method := range owner.methods {
		if method.name == owner.name && !method.generated {
			constructors++
		}
	}
	component := slices.ContainsFunc(owner.spring.beans, func(bean javaSpringBean) bool { return bean.TypeName == owner.fullName })
	var injection javaSpringInjection
	for _, candidate := range owner.spring.injections {
		if candidate.start <= caret && caret <= candidate.end && (!candidate.implicit || constructors == 1 && component) {
			injection = candidate
			break
		}
	}
	if injection.typeName == "" {
		return nil
	}
	wanted := index.resolveTypes(current, injection.typeName)
	fullName := springTypeName(current, injection.typeName)
	var matches, named, primary []lspLocation
	for _, file := range index.files {
		if ctx.Err() != nil {
			return nil
		}
		for _, typ := range file.types {
			if typ.spring == nil {
				continue
			}
			for _, bean := range typ.spring.beans {
				if injection.qualifier != "" && !slices.Contains(bean.Names, injection.qualifier) &&
					(injection.resource || injection.qualifier != bean.Qualifier) {
					continue
				}
				assignable := springTypeName(file, bean.TypeName) == fullName
				if !assignable {
					for _, actual := range index.resolveTypes(file, bean.TypeName) {
						if slices.ContainsFunc(wanted, func(target *javaSourceType) bool {
							return index.inherits(actual, target, make(map[*javaSourceType]bool))
						}) {
							assignable = true
							break
						}
					}
				}
				if !assignable {
					continue
				}
				location := bean.Location.source().in(file)
				matches = append(matches, location)
				if bean.Primary {
					primary = append(primary, location)
				}
				if slices.Contains(bean.Names, injection.name) {
					named = append(named, location)
				}
			}
		}
	}
	switch {
	case injection.qualifier == "" && injection.resource && len(named) == 1:
		return named
	case len(primary) == 1:
		return primary
	case injection.qualifier == "" && len(primary) == 0 && len(named) == 1:
		return named
	}
	slices.SortFunc(matches, func(a, b lspLocation) int {
		if a.URI != b.URI {
			return strings.Compare(a.URI, b.URI)
		}
		if a.Range.Start.Line != b.Range.Start.Line {
			return a.Range.Start.Line - b.Range.Start.Line
		}
		return a.Range.Start.Character - b.Range.Start.Character
	})
	return slices.Compact(matches)
}
