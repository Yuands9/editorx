package editor

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const ideJavaSettingsFile = "ide-java.json"

type ideJavaSettings struct {
	runtimeTools      ideRuntimeToolPaths
	mavenProfiles     string
	skipMavenTests    bool
	LanguageServer    string                       `json:"languageServer,omitempty"`
	LanguageJDK       string                       `json:"languageJdk,omitempty"`
	ProjectJDK        string                       `json:"projectJdk,omitempty"`
	DebugBundle       string                       `json:"debugBundle,omitempty"`
	Maven             string                       `json:"maven,omitempty"`
	MavenSettings     string                       `json:"mavenSettings,omitempty"`
	MavenRepo         string                       `json:"mavenRepository,omitempty"`
	MavenSkippedGoals map[string][]string          `json:"mavenSkippedGoals,omitempty"`
	SpringRuns        map[string][]springRunConfig `json:"springRuns,omitempty"`
	SpringGroups      map[string][]springRunGroup  `json:"springGroups,omitempty"`
}

func readIDEJavaSettings(directory string) (ideJavaSettings, error) {
	var preferences ideJavaSettings
	if directory == "" {
		return preferences, nil
	}
	application, err := readApplicationPreferences(directory)
	if err != nil {
		return preferences, err
	}
	if tools := application.ideTools(); tools != nil && tools.Java != nil {
		return *tools.Java, nil
	}
	data, err := readTextAsset(filepath.Join(directory, ideJavaSettingsFile), 64<<10)
	if errors.Is(err, os.ErrNotExist) {
		return preferences, nil
	}
	if err != nil {
		return preferences, err
	}
	err = json.Unmarshal(data, &preferences)
	return preferences, err
}

func (p ideJavaSettings) save(directory string) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	return writeFile(filepath.Join(directory, ideJavaSettingsFile), data)
}

func javaExecutable(home string) (string, error) {
	if home != "" {
		path := filepath.Join(home, "bin", toolName("java.exe"))
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
		return "", fmt.Errorf("%s: %w", path, os.ErrNotExist)
	}
	return exec.LookPath(toolName("java.exe"))
}

func (p ideJavaSettings) toolPaths(directory string) (ideJavaSettings, string, error) {
	if p.LanguageServer == "" {
		p.LanguageServer = os.Getenv("JDTLS_HOME")
		if p.LanguageServer == "" {
			p.LanguageServer = filepath.Join(directory, "java-tools", "jdtls")
		}
	}
	if p.LanguageJDK == "" {
		p.LanguageJDK = os.Getenv("EDITORX_JAVA_HOME")
		if p.LanguageJDK == "" {
			p.LanguageJDK = os.Getenv("JAVA_HOME")
		}
	}
	if p.DebugBundle == "" {
		matches, _ := filepath.Glob(filepath.Join(directory, "java-tools", "com.microsoft.java.debug.plugin-*.jar"))
		if len(matches) > 0 {
			p.DebugBundle = matches[len(matches)-1]
		}
	}
	p.LanguageServer = strings.TrimSpace(p.LanguageServer)
	java, err := javaExecutable(p.LanguageJDK)
	return p, java, err
}

func mavenInstallPath(program string) string {
	bin := filepath.Dir(program)
	if strings.EqualFold(filepath.Base(program), toolName("mvn.cmd")) && strings.EqualFold(filepath.Base(bin), "bin") {
		return filepath.Dir(bin)
	}
	return program
}

func (p ideJavaSettings) mavenArguments() []string {
	var args []string
	if p.MavenSettings != "" {
		args = append(args, "-s", p.MavenSettings)
	}
	if p.MavenRepo != "" {
		args = append(args, "-Dmaven.repo.local="+p.MavenRepo)
	}
	if p.mavenProfiles != "" {
		args = append(args, "-P", p.mavenProfiles)
	}
	if p.skipMavenTests {
		args = append(args, "-DskipTests=true", "-DskipITs=true")
	}
	return args
}
