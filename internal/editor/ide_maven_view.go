package editor

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var mavenToolIcon = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(3, 18), gfx.LineTo(6, 7), gfx.MoveTo(5.5, 9), gfx.CubicTo(8, 5, 13, 5, 12, 10), gfx.LineTo(10, 18),
	gfx.MoveTo(12, 10), gfx.CubicTo(15, 5, 21, 5, 20, 10), gfx.LineTo(18, 18),
}}

var mavenLifecyclePhases = [...]string{"clean", "validate", "compile", "test", "package", "verify", "install", "site", "deploy"}

type mavenTask struct {
	target ideBuildTarget
	goals  string
}

type mavenModuleView struct {
	target   ideBuildTarget
	name     string
	profiles map[string]bool
	children []string
}

type mavenProjectView struct {
	modules  []ideBuildTarget
	details  map[string]*mavenModuleView
	roots    []string
	profiles map[string]bool
}

type mavenProfileSource struct {
	target            ideBuildTarget
	program, settings string
}

type mavenToolState struct {
	profileSource   mavenProfileSource
	profileRequest  *ui.EffectState[mavenProfileEnvironment, int]
	runtimeProfiles mavenProfileEnvironment
	project         string
	selected        ideBuildTarget
	goal            mavenTask
	multi           []mavenTask
	goalInput       *ui.Field
	batch           *mavenBatchDialog
	tree            mavenProjectView
	discovery       *ui.EffectState[mavenProjectView, int]
	dependency      *ui.EffectState[[]mavenLocalLibrary, int]
	libraries       []mavenLocalLibrary
	pluginLoad      *ui.EffectState[[]mavenToolPlugin, int]
	plugins         []mavenToolPlugin
	list            ui.ListState
	expanded        map[string]bool
}

func scanMavenModules(ctx context.Context, project string, paths []string) ([]ideBuildTarget, error) {
	targets, err := scanIDEBuildTargets(ctx, project, paths)
	if err != nil {
		return nil, err
	}
	return mavenModuleTargets(targets), nil
}

func mavenModuleTargets(targets []ideBuildTarget) []ideBuildTarget {
	var modules []ideBuildTarget
	for _, target := range targets {
		if target.tool == "Maven" {
			modules = append(modules, target)
		}
	}
	slices.SortFunc(modules, func(a, b ideBuildTarget) int {
		return strings.Compare(strings.ToLower(a.directory), strings.ToLower(b.directory))
	})
	return modules
}

func expandMavenModules(ctx context.Context, project string, targets []ideBuildTarget) []ideBuildTarget {
	var modules []ideBuildTarget
	seen := make(map[string]bool)
	appendModule := func(target ideBuildTarget) {
		key := strings.ToLower(target.directory)
		if !seen[key] && gitPathWithin(project, target.directory) {
			seen[key] = true
			modules = append(modules, target)
		}
	}
	for _, target := range targets {
		if target.tool == "Maven" {
			appendModule(target)
		}
	}
	for i := 0; i < len(modules) && len(modules) < 512 && ctx.Err() == nil; i++ {
		pom, err := readMavenPom(mavenPomPath(modules[i].directory))
		if err != nil {
			continue
		}
		for _, module := range pom.Modules {
			directory := filepath.Join(modules[i].directory, filepath.FromSlash(strings.TrimSpace(module)))
			if len(modules) >= 512 {
				break
			}
			appendModule(ideBuildTarget{directory, "Maven"})
		}
	}
	return modules
}

func readMavenProjectView(ctx context.Context, project string, paths []string) (mavenProjectView, error) {
	modules, err := scanMavenModules(ctx, project, paths)
	view := mavenProjectView{modules: modules, details: make(map[string]*mavenModuleView), profiles: make(map[string]bool)}
	if err != nil {
		return view, err
	}
	declaredChildren := make(map[string][]string, len(modules))
	for _, target := range modules {
		pom, _ := readMavenPom(mavenPomPath(target.directory))
		name := strings.TrimSpace(pom.Title)
		if name == "" {
			name = strings.TrimSpace(pom.Name)
		}
		if name == "" {
			name = filepath.Base(target.directory)
		}
		module := &mavenModuleView{target: target, name: name}
		declaredChildren[target.directory] = pom.Modules
		view.details[target.directory] = module
		for _, profile := range pom.Profiles {
			if id := strings.TrimSpace(profile.ID); id != "" {
				if module.profiles == nil {
					module.profiles = make(map[string]bool)
				}
				module.profiles[id] = profile.Default
				view.profiles[id] = view.profiles[id] || profile.Default
			}
		}
	}
	parented := make(map[string]bool)
	for _, target := range modules {
		module := view.details[target.directory]
		for _, child := range declaredChildren[target.directory] {
			path := filepath.Join(target.directory, filepath.FromSlash(strings.TrimSpace(child)))
			if other := view.details[path]; other != nil && !parented[path] && path != project &&
				!strings.EqualFold(path, target.directory) && gitPathWithin(target.directory, path) {
				module.children = append(module.children, path)
				parented[path] = true
			}
		}
	}
	for _, target := range modules {
		if !parented[target.directory] {
			view.roots = append(view.roots, target.directory)
		}
	}
	return view, ctx.Err()
}

func (m *editorApp) updateMavenTools(c ui.C) {
	state := &m.ide.maven
	project := m.currentToolbarProject()
	if project != state.project {
		*state = mavenToolState{}
		if project != "" && m.ideToolVisible(ideMaven) {
			state.project, state.expanded = project, make(map[string]bool)
			m.discoverMavenTools()
		}
	}
	if state.discovery != nil {
		ui.Effect(c.Part("modules"), state.discovery, 0)
		if tree, _, done := state.discovery.Take(); done {
			state.tree, state.discovery = tree, nil
			state.multi = slices.DeleteFunc(state.multi, func(task mavenTask) bool {
				return !slices.Contains(tree.modules, task.target)
			})
			if !slices.Contains(tree.modules, state.selected) {
				state.selected = m.runtimeContext().target(tree.modules, "Maven")
				state.goal = mavenTask{}
			}
			for directory := range tree.details {
				if state.selected.directory != "" && gitPathWithin(directory, state.selected.directory) {
					state.expanded[directory] = true
				}
			}
			state.expanded[state.selected.directory+"|lifecycle"] = true
			if state.expanded[state.selected.directory+"|plugins"] {
				m.loadMavenPlugins()
			}
			if state.expanded[state.selected.directory+"|dependencies"] {
				m.loadMavenToolDependencies()
			}
		}
	}
	m.updateMavenProfileSettings(c.Part("profile-settings"))
	if state.pluginLoad != nil {
		ui.Effect(c.Part("plugins"), state.pluginLoad, 0)
		if plugins, _, done := state.pluginLoad.Take(); done {
			state.plugins, state.pluginLoad = plugins, nil
		}
	}
	if state.dependency != nil {
		ui.Effect(c.Part("libraries"), state.dependency, 0)
		if libraries, _, done := state.dependency.Take(); done {
			state.libraries, state.dependency = libraries, nil
		}
	}
}

func (m *editorApp) updateMavenProfileSettings(c ui.C) {
	state := &m.ide.maven
	if state.selected.directory == "" || !m.ideToolVisible(ideMaven) {
		return
	}
	prefs, _ := m.javaSettings()
	source := mavenProfileSource{state.selected, prefs.Maven, prefs.MavenSettings}
	if source != state.profileSource {
		state.profileSource = source
		state.runtimeProfiles = mavenProfileEnvironment{}
		state.profileRequest = ui.NewEffect[mavenProfileEnvironment, int](func(ctx context.Context) (mavenProfileEnvironment, error) {
			defaults := resolveIDEJavaDefaults(source.target, source.program, source.settings)
			return defaults.profiles, ctx.Err()
		})
	}
	if state.profileRequest != nil {
		ui.Effect(c, state.profileRequest, 0)
		if profiles, _, done := state.profileRequest.Take(); done {
			state.runtimeProfiles, state.profileRequest = profiles, nil
		}
	}
}

func (m *editorApp) refreshMavenSettings() {
	state := &m.ide.maven
	state.profileSource = mavenProfileSource{}
	if state.selected.directory == "" {
		return
	}
	if state.expanded[state.selected.directory+"|plugins"] {
		m.loadMavenPlugins()
	}
	if state.expanded[state.selected.directory+"|dependencies"] {
		m.loadMavenToolDependencies()
	}
}

func (m *editorApp) discoverMavenTools() {
	state := &m.ide.maven
	project := state.project
	if project == "" {
		return
	}
	state.profileSource = mavenProfileSource{}
	paths := append([]string{project}, m.tools.repositories.byProject[project]...)
	state.discovery = ui.NewEffect[mavenProjectView, int](func(ctx context.Context) (mavenProjectView, error) {
		return readMavenProjectView(ctx, project, paths)
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) loadMavenToolDependencies() {
	state := &m.ide.maven
	target := state.selected
	prefs, _ := m.javaSettings()
	prefs = m.mavenBuildPreferences(target, prefs)
	state.dependency, state.libraries = nil, nil
	if _, ok := state.tree.details[target.directory]; !ok {
		return
	}
	state.dependency = ui.NewEffect[[]mavenLocalLibrary, int](func(ctx context.Context) ([]mavenLocalLibrary, error) {
		return mavenLocalLibraries(ctx, target, prefs), ctx.Err()
	})
}

func (m *editorApp) selectMavenModule(target ideBuildTarget) {
	state := &m.ide.maven
	if state.selected != target {
		delete(state.expanded, state.selected.directory+"|dependencies")
		delete(state.expanded, state.selected.directory+"|plugins")
		state.pluginLoad, state.plugins = nil, nil
		state.dependency, state.libraries = nil, nil
		state.selected, state.goal = target, mavenTask{}
	}
}
