package editor

import (
	"net/url"
	"path"
	"slices"
	"strings"
)

func javaParseMapping(tokens []javaSourceToken) (javaSourceMapping, bool) {
	mapping := javaSourceMapping{}
	if len(tokens) < 2 {
		return mapping, false
	}
	at := 1
	for at+2 < len(tokens) && tokens[at+1].value == "." {
		at += 2
	}
	name := tokens[at].value
	verbs := map[string]string{"GetMapping": "GET", "PostMapping": "POST", "PutMapping": "PUT", "DeleteMapping": "DELETE", "PatchMapping": "PATCH", "RequestMapping": "ANY"}
	verb, ok := verbs[name]
	if !ok {
		return mapping, false
	}
	mapping.verbs = []string{verb}
	key := "value"
	pathSpecified := false
	for i := at + 1; i < len(tokens); i++ {
		if i+1 < len(tokens) && tokens[i].identifier && tokens[i+1].value == "=" {
			key = tokens[i].value
			i++
			continue
		}
		if key == "value" || key == "path" {
			if tokens[i].literal || tokens[i].identifier {
				pathSpecified = true
			}
			if value, ok := javaLiteral(tokens[i]); ok {
				// Expressions are not evaluated as literal routes.
				if i+1 < len(tokens) && tokens[i+1].value == "+" || i > 0 && tokens[i-1].value == "+" {
					continue
				}
				mapping.paths = append(mapping.paths, value)
			}
		}
		if key == "method" && tokens[i].value == "RequestMethod" && i+2 < len(tokens) && tokens[i+1].value == "." {
			if len(mapping.verbs) == 1 && mapping.verbs[0] == "ANY" {
				mapping.verbs = nil
			}
			mapping.verbs = append(mapping.verbs, strings.Clone(tokens[i+2].value))
		}
	}
	if len(mapping.paths) == 0 && !pathSpecified {
		mapping.paths = []string{""}
	}
	return mapping, true
}

func (index *javaSourceIndex) sourceRoutes() []javaSourceRoute {
	var routes []javaSourceRoute
	for _, types := range index.types {
		for _, typ := range types {
			baseMappings := typ.mappings
			if len(baseMappings) == 0 {
				baseMappings = []javaSourceMapping{{paths: []string{""}, verbs: []string{"ANY"}}}
			}
			for _, method := range typ.methods {
				for _, mapping := range method.mappings {
					for _, base := range baseMappings {
						for _, prefix := range base.paths {
							for _, suffix := range mapping.paths {
								verbs := mapping.verbs
								if len(verbs) == 1 && verbs[0] == "ANY" {
									verbs = base.verbs
								}
								for _, verb := range verbs {
									routes = append(routes, javaSourceRoute{verb, path.Join("/", prefix, suffix), typ.fullName + "." + method.name, method.location.in(typ.file)})
								}
							}
						}
					}
				}
			}
		}
	}
	slices.SortFunc(routes, func(a, b javaSourceRoute) int {
		if a.path != b.path {
			return strings.Compare(a.path, b.path)
		}
		if a.verb != b.verb {
			return strings.Compare(a.verb, b.verb)
		}
		return strings.Compare(a.owner, b.owner)
	})
	return routes
}

var javaRouteMethods = []string{"", "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "TRACE", "ANY"}

type javaRouteQuery struct {
	method, keyword string
	segments        []string
}

func parseJavaRouteQuery(query string) javaRouteQuery {
	query = strings.TrimSpace(query)
	verb, rest, _ := strings.Cut(query, " ")
	verb = strings.ToUpper(verb)
	match := javaRouteQuery{}
	if verb != "" && slices.Contains(javaRouteMethods, verb) {
		match.method = verb
		query = strings.TrimSpace(rest)
	}
	if parsed, err := url.Parse(query); err == nil && parsed.Host != "" {
		query = parsed.Path
	}
	query, _, _ = strings.Cut(query, "?")
	match.keyword = strings.ToLower(query)
	match.segments = strings.Split(strings.Trim(query, "/"), "/")
	return match
}

func javaRouteHasMethod(route javaSourceRoute, method string) bool {
	return method == "" || route.verb == method || route.verb == "ANY"
}

func javaRouteMatches(route javaSourceRoute, query string) bool {
	return parseJavaRouteQuery(query).matches(route)
}

func (query javaRouteQuery) matches(route javaSourceRoute) bool {
	if !javaRouteHasMethod(route, query.method) {
		return false
	}
	if query.keyword == "" || strings.Contains(strings.ToLower(route.path), query.keyword) ||
		strings.Contains(strings.ToLower(route.owner), query.keyword) {
		return true
	}
	parts, pattern := query.segments, strings.Split(strings.Trim(route.path, "/"), "/")
	if len(parts) != len(pattern) {
		return false
	}
	for i, segment := range pattern {
		if segment == "*" || strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
			continue
		}
		if segment != parts[i] {
			return false
		}
	}
	return true
}
