package resolve

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Hatchbox fork: versions can come from a mise config file's [tools] table.
// It's checked last in each directory, after .tool-versions and legacy files
// like .ruby-version, so a version that resolves without it still resolves the
// same, and an exact version pinned in .tool-versions wins over a partial one
// here. The first of these files in a directory is read.
var miseFilenames = []string{"mise.toml", ".mise.toml"}

// mise's names for tools whose asdf plugin is named differently
var misePluginNames = map[string]string{"node": "nodejs", "go": "golang"}

type miseConfig struct {
	Tools map[string]any `toml:"tools"`
}

// findVersionsInMiseFile returns the versions the mise config file in
// directory sets for plugin, accepting `ruby = "3.4"`, `node = ["22", "20"]`
// and `node = { version = "22" }`.
func findVersionsInMiseFile(directory, pluginName string) (versions ToolVersions, found bool, err error) {
	filename, tools, err := readMiseTools(directory)
	if err != nil || filename == "" {
		return versions, false, err
	}

	for name, value := range tools {
		if asdfPluginName(name) != pluginName {
			continue
		}
		parsed, err := miseVersions(value)
		if err != nil {
			return versions, false, fmt.Errorf("%s: %s: %w", filepath.Join(directory, filename), name, err)
		}
		return ToolVersions{Versions: parsed, Source: filename, Directory: directory}, len(parsed) > 0, nil
	}
	return versions, false, nil
}

// MiseToolNames returns the asdf plugin names for the tools in the mise config
// file in directory, and whether there is one. Tools from other mise backends,
// like "npm:prettier", are skipped.
func MiseToolNames(directory string) (names []string, found bool, err error) {
	filename, tools, err := readMiseTools(directory)
	if err != nil || filename == "" {
		return names, false, err
	}

	for name := range tools {
		if !strings.Contains(name, ":") {
			names = append(names, asdfPluginName(name))
		}
	}
	return names, true, nil
}

// asdfPluginName returns the asdf plugin name for a mise tool name
func asdfPluginName(miseName string) string {
	if name, ok := misePluginNames[miseName]; ok {
		return name
	}
	return miseName
}

func readMiseTools(directory string) (filename string, tools map[string]any, err error) {
	for _, filename := range miseFilenames {
		path := filepath.Join(directory, filename)
		if _, statErr := os.Stat(path); statErr != nil {
			continue
		}

		var config miseConfig
		if _, err := toml.DecodeFile(path, &config); err != nil {
			return "", nil, fmt.Errorf("unable to read %s: %w", path, err)
		}
		return filename, config.Tools, nil
	}
	return "", nil, nil
}

func miseVersions(value any) ([]string, error) {
	switch v := value.(type) {
	case string:
		return parseVersion(v), nil
	case []any:
		var versions []string
		for _, item := range v {
			itemVersions, err := miseVersions(item)
			if err != nil {
				return nil, err
			}
			versions = append(versions, itemVersions...)
		}
		return versions, nil
	case map[string]any:
		if version, ok := v["version"].(string); ok {
			return parseVersion(version), nil
		}
		return nil, fmt.Errorf("no version set")
	default:
		return nil, fmt.Errorf("unsupported version %v", value)
	}
}
