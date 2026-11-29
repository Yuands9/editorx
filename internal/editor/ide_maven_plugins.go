package editor

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

type mavenToolPlugin struct {
	key   string
	goals []string
}

func mergeMavenPlugins(current map[string]mavenPlugin, sections []mavenPomSection, properties map[string]string, managed bool) map[string]mavenPlugin {
	if current == nil {
		current = make(map[string]mavenPlugin)
	}
	for _, section := range sections {
		plugins := section.Plugins
		if managed {
			plugins = section.PluginManagement
		}
		for _, plugin := range plugins {
			plugin.Group = interpolateMaven(plugin.Group, properties)
			if plugin.Group == "" {
				plugin.Group = "org.apache.maven.plugins"
			}
			plugin.Name = interpolateMaven(plugin.Name, properties)
			plugin.Version = interpolateMaven(plugin.Version, properties)
			key := plugin.Group + ":" + plugin.Name
			if prior, exists := current[key]; exists {
				plugin.Version = firstRuntimePath(plugin.Version, prior.Version)
				plugin.Executions = append(slices.Clone(prior.Executions), plugin.Executions...)
			}
			if plugin.Name != "" {
				current[key] = plugin
			}
		}
	}
	return current
}

func mavenPluginDescriptor(path string) (string, []string) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return "", nil
	}
	defer archive.Close()
	data, err := archive.Open("META-INF/maven/plugin.xml")
	if err != nil {
		return "", nil
	}
	defer data.Close()
	var descriptor struct {
		Prefix string   `xml:"goalPrefix"`
		Goals  []string `xml:"mojos>mojo>goal"`
	}
	if xml.NewDecoder(io.LimitReader(data, 2<<20)).Decode(&descriptor) != nil {
		return "", nil
	}
	return descriptor.Prefix, descriptor.Goals
}

func (m *editorApp) loadMavenPlugins() {
	state := &m.ide.maven
	target := state.selected
	prefs, _ := m.javaSettings()
	prefs = m.mavenBuildPreferences(target, prefs)
	state.plugins = nil
	state.pluginLoad = ui.NewEffect[[]mavenToolPlugin, int](func(ctx context.Context) ([]mavenToolPlugin, error) {
		reader := newMavenLocalReader(target, prefs)
		reader.plugins = true
		model := reader.model(ctx, mavenPomPath(target.directory), 0)
		if model == nil {
			return nil, ctx.Err()
		}
		var result []mavenToolPlugin
		for _, key := range slices.Sorted(maps.Keys(model.plugins)) {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			plugin := model.plugins[key]
			managed := model.pluginManagement[key]
			plugin.Version = firstRuntimePath(plugin.Version, managed.Version)
			prefix := strings.TrimSuffix(strings.TrimPrefix(plugin.Name, "maven-"), "-plugin")
			prefix = strings.TrimSuffix(prefix, "-maven")
			var goals []string
			if base := plugin.repositoryBase(reader.repository); base != "" {
				descriptorPrefix, known := mavenPluginDescriptor(base + ".jar")
				prefix = firstRuntimePath(descriptorPrefix, prefix)
				goals = known
			}
			for _, execution := range plugin.Executions {
				goals = append(goals, execution.Goals...)
			}
			for i, goal := range goals {
				goals[i] = prefix + ":" + strings.TrimSpace(goal)
			}
			slices.Sort(goals)
			goals = slices.DeleteFunc(slices.Compact(goals), func(goal string) bool { return !validMavenGoals(goal) })
			result = append(result, mavenToolPlugin{plugin.Name, goals})
		}
		return result, nil
	})
}
