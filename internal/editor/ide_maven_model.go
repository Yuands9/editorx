package editor

import (
	"context"
	"encoding/xml"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

type mavenCoordinates struct {
	Group   string `xml:"groupId"`
	Name    string `xml:"artifactId"`
	Version string `xml:"version"`
}

type mavenDependency struct {
	mavenCoordinates
	Kind       string `xml:"type"`
	Classifier string `xml:"classifier"`
	Scope      string `xml:"scope"`
	Optional   bool   `xml:"optional"`
}

type mavenPlugin struct {
	mavenCoordinates
	Executions []struct {
		Goals []string `xml:"goals>goal"`
	} `xml:"executions>execution"`
}

type mavenPomSection struct {
	Properties struct {
		Items []struct {
			XMLName xml.Name
			Text    string `xml:",chardata"`
		} `xml:",any"`
	} `xml:"properties"`
	Dependencies     []mavenDependency `xml:"dependencies>dependency"`
	Managed          []mavenDependency `xml:"dependencyManagement>dependencies>dependency"`
	Plugins          []mavenPlugin     `xml:"build>plugins>plugin"`
	PluginManagement []mavenPlugin     `xml:"build>pluginManagement>plugins>plugin"`
}

type mavenPom struct {
	mavenCoordinates
	mavenPomSection
	Parent struct {
		mavenCoordinates
		Relative *string `xml:"relativePath"`
	} `xml:"parent"`
	Modules  []string `xml:"modules>module"`
	Title    string   `xml:"name"`
	Profiles []struct {
		ID      string `xml:"id"`
		Default bool   `xml:"activation>activeByDefault"`
		mavenPomSection
	} `xml:"profiles>profile"`
}

func readMavenPom(path string) (mavenPom, error) {
	var pom mavenPom
	file, err := os.Open(path)
	if err != nil {
		return pom, err
	}
	defer file.Close()
	err = xml.NewDecoder(io.LimitReader(file, 2<<20)).Decode(&pom)
	return pom, err
}

func mavenPomPath(directory string) string {
	return filepath.Join(directory, "pom.xml")
}

func (id mavenCoordinates) repositoryBase(repository string) string {
	if repository == "" {
		return ""
	}
	pieces := append(strings.Split(id.Group, "."), id.Name, id.Version)
	for _, part := range pieces {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "\\/:${}[](),\x00") {
			return ""
		}
	}
	return filepath.Join(repository, filepath.Join(pieces...), id.Name+"-"+id.Version)
}

type mavenLocalModel struct {
	mavenCoordinates
	properties       map[string]string
	managed          map[string]mavenDependency
	direct           []mavenDependency
	plugins          map[string]mavenPlugin
	pluginManagement map[string]mavenPlugin
}

type mavenLocalReader struct {
	repository string
	profiles   map[string]bool
	plugins    bool
	models     map[string]*mavenLocalModel
}

func newMavenLocalReader(target ideBuildTarget, prefs ideJavaSettings) *mavenLocalReader {
	defaults := resolveIDEJavaDefaults(target, prefs.Maven, prefs.MavenSettings)
	profiles := defaults.profiles.active
	maps.Copy(profiles, configuredMavenProfiles(prefs.mavenProfiles))
	return &mavenLocalReader{
		repository: firstRuntimePath(prefs.MavenRepo, defaults.repository),
		profiles:   profiles, models: make(map[string]*mavenLocalModel),
	}
}

func configuredMavenProfiles(value string) map[string]bool {
	profiles := make(map[string]bool)
	for _, profile := range strings.Split(value, ",") {
		profile = strings.TrimSpace(profile)
		if profile != "" {
			active := profile[0] != '!' && profile[0] != '-'
			if id := strings.TrimLeft(profile, "!-?+"); id != "" {
				profiles[id] = active
			}
		}
	}
	return profiles
}

func interpolateMaven(value string, properties map[string]string) string {
	value = strings.TrimSpace(value)
	for i := 0; i < 16; i++ {
		start := strings.Index(value, "${")
		if start < 0 {
			break
		}
		key, after, ok := strings.Cut(value[start+2:], "}")
		replacement := properties[key]
		if !ok || replacement == "" {
			break
		}
		value = value[:start] + replacement + after
	}
	return value
}

func (d mavenDependency) key() string {
	kind := d.Kind
	if kind == "" {
		kind = "jar"
	}
	return d.Group + ":" + d.Name + ":" + kind + ":" + d.Classifier
}

func (r *mavenLocalReader) model(ctx context.Context, path string, depth int) *mavenLocalModel {
	if depth >= 24 || ctx.Err() != nil {
		return nil
	}
	path = filepath.Clean(path)
	if existing, ok := r.models[path]; ok {
		return existing
	}
	if len(r.models) >= 1000 {
		return nil
	}
	r.models[path] = nil
	pom, err := readMavenPom(path)
	if err != nil || pom.Name == "" {
		return nil
	}
	model := &mavenLocalModel{mavenCoordinates: pom.mavenCoordinates, properties: make(map[string]string), managed: make(map[string]mavenDependency)}
	if pom.Parent.Name != "" {
		relative := "../pom.xml"
		if pom.Parent.Relative != nil {
			relative = strings.TrimSpace(*pom.Parent.Relative)
		}
		var parent *mavenLocalModel
		if relative != "" {
			candidate := filepath.Join(filepath.Dir(path), filepath.FromSlash(relative))
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				candidate = mavenPomPath(candidate)
			}
			if nearest := r.model(ctx, candidate, depth+1); nearest != nil && nearest.mavenCoordinates == pom.Parent.mavenCoordinates {
				parent = nearest
			}
		}
		if parent == nil {
			if base := pom.Parent.repositoryBase(r.repository); base != "" {
				parent = r.model(ctx, base+".pom", depth+1)
			}
		}
		if parent != nil {
			for name, value := range parent.properties {
				model.properties[name] = value
			}
			for key, dep := range parent.managed {
				model.managed[key] = dep
			}
			model.direct = append(model.direct, parent.direct...)
			if r.plugins {
				model.plugins = maps.Clone(parent.plugins)
				model.pluginManagement = maps.Clone(parent.pluginManagement)
			}
		}
		if model.Group == "" {
			model.Group = pom.Parent.Group
		}
		if model.Version == "" {
			model.Version = pom.Parent.Version
		}
	}
	sections := []mavenPomSection{pom.mavenPomSection}
	explicit := false
	for _, profile := range pom.Profiles {
		explicit = explicit || r.profiles[profile.ID]
	}
	for _, profile := range pom.Profiles {
		active, configured := r.profiles[profile.ID]
		if active || !configured && !explicit && profile.Default {
			sections = append(sections, profile.mavenPomSection)
		}
	}
	for _, section := range sections {
		for _, property := range section.Properties.Items {
			model.properties[property.XMLName.Local] = strings.TrimSpace(property.Text)
		}
	}
	for prefix, id := range map[string]mavenCoordinates{
		"project.": model.mavenCoordinates, "pom.": model.mavenCoordinates, "project.parent.": pom.Parent.mavenCoordinates,
	} {
		model.properties[prefix+"groupId"] = id.Group
		model.properties[prefix+"artifactId"] = id.Name
		model.properties[prefix+"version"] = id.Version
	}
	model.Version = interpolateMaven(model.Version, model.properties)
	model.Group = interpolateMaven(model.Group, model.properties)
	if r.plugins {
		model.plugins = mergeMavenPlugins(model.plugins, sections, model.properties, false)
		model.pluginManagement = mergeMavenPlugins(model.pluginManagement, sections, model.properties, true)
	}
	resolve := func(dep mavenDependency) mavenDependency {
		dep.Group = interpolateMaven(dep.Group, model.properties)
		dep.Name = interpolateMaven(dep.Name, model.properties)
		dep.Version = interpolateMaven(dep.Version, model.properties)
		dep.Classifier = interpolateMaven(dep.Classifier, model.properties)
		return dep
	}
	var managed []mavenDependency
	imported := make(map[string]bool)
	for _, section := range sections {
		for _, dep := range section.Managed {
			dep = resolve(dep)
			if dep.Kind != "pom" || dep.Scope != "import" {
				managed = append(managed, dep)
				continue
			}
			if base := dep.repositoryBase(r.repository); base != "" {
				if bom := r.model(ctx, base+".pom", depth+1); bom != nil {
					for key, dependency := range bom.managed {
						if !imported[key] {
							model.managed[key], imported[key] = dependency, true
						}
					}
				}
			}
		}
	}
	for _, dep := range managed {
		model.managed[dep.key()] = dep
	}
	for _, section := range sections {
		for _, dep := range section.Dependencies {
			dep = resolve(dep)
			if entry, ok := model.managed[dep.key()]; ok {
				if dep.Version == "" {
					dep.Version = entry.Version
				}
				if dep.Scope == "" {
					dep.Scope = entry.Scope
				}
			}
			replaced := false
			for i := range model.direct {
				if model.direct[i].key() == dep.key() {
					model.direct[i], replaced = dep, true
					break
				}
			}
			if !replaced {
				model.direct = append(model.direct, dep)
			}
		}
	}
	r.models[path] = model
	return model
}

type mavenLocalLibrary struct {
	mavenDependency
	artifact, sources, pom string
}

func mavenLocalLibraries(ctx context.Context, target ideBuildTarget, prefs ideJavaSettings) []mavenLocalLibrary {
	reader := newMavenLocalReader(target, prefs)
	project := reader.model(ctx, mavenPomPath(target.directory), 0)
	if project == nil {
		return nil
	}
	type entry struct {
		dependency mavenDependency
		transitive bool
	}
	queue := make([]entry, 0, len(project.direct))
	for _, dep := range project.direct {
		queue = append(queue, entry{dependency: dep})
	}
	seen := make(map[string]bool)
	var result []mavenLocalLibrary
	for i := 0; i < len(queue) && i < 1600 && ctx.Err() == nil; i++ {
		dep := queue[i].dependency
		if queue[i].transitive {
			if dep.Optional || dep.Scope == "test" || dep.Scope == "provided" || dep.Scope == "system" {
				continue
			}
			if managed, ok := project.managed[dep.key()]; ok && managed.Version != "" {
				dep.Version = managed.Version
			}
		}
		if dep.Name == "" || seen[dep.key()] {
			continue
		}
		seen[dep.key()] = true
		library := mavenLocalLibrary{mavenDependency: dep}
		if base := dep.repositoryBase(reader.repository); base != "" {
			switch dep.Kind {
			case "", "jar", "test-jar", "bundle", "maven-plugin":
				classifier := dep.Classifier
				if classifier == "" && dep.Kind == "test-jar" {
					classifier = "tests"
				}
				archive := base
				if classifier != "" {
					archive += "-" + classifier
				}
				if strings.ContainsAny(classifier, "\\/:") {
					continue
				}
				library.artifact, library.sources = archive+".jar", archive+"-sources.jar"
				if _, err := os.Stat(library.artifact); err != nil {
					library.artifact = ""
				}
			}
			if model := reader.model(ctx, base+".pom", 0); model != nil {
				library.pom = base + ".pom"
				for _, child := range model.direct {
					if len(queue) >= 1600 {
						break
					}
					queue = append(queue, entry{child, true})
				}
			}
		}
		result = append(result, library)
	}
	return result
}
