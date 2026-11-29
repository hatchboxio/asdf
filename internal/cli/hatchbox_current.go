package cli

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"github.com/asdf-vm/asdf/internal/config"
	"github.com/asdf-vm/asdf/internal/installs"
	"github.com/asdf-vm/asdf/internal/plugins"
	"github.com/asdf-vm/asdf/internal/resolve"
	"github.com/asdf-vm/asdf/internal/toolversions"
	"github.com/asdf-vm/asdf/internal/versions"
)

type currentJSONTool struct {
	Versions  []string `json:"versions"`
	Source    string   `json:"source"`
	Installed bool     `json:"installed"`
}

// currentJSONCommand is the Hatchbox fork's `asdf current --json`. It prints
// each installed plugin that has a version set in the current directory, keyed
// by plugin name:
//
//	{"ruby":{"versions":["3.4.7"],"source":"/app/.ruby-version","installed":true}}
//
// Plugins with no version set are left out. Given a tool, only that plugin is
// printed. A partial version like "24" is reported as the newest installed
// release it matches, which is what `asdf install` resolved it to.
func currentJSONCommand(logger *log.Logger, tool string) error {
	conf, err := config.LoadConfig()
	if err != nil {
		logger.Printf("error loading config: %s", err)
		return err
	}

	currentDir, err := os.Getwd()
	if err != nil {
		logger.Printf("unable to get current directory: %s", err)
		return err
	}

	allPlugins, err := plugins.List(conf, false, false)
	if err != nil {
		return err
	}

	tools := map[string]currentJSONTool{}
	for _, plugin := range allPlugins {
		if tool != "" && plugin.Name != tool {
			continue
		}

		toolversion, found, _ := resolve.Version(conf, plugin, currentDir)
		if !found {
			continue
		}

		resolved := []string{}
		for _, version := range toolversion.Versions {
			resolved = append(resolved, versions.InstalledMatch(conf, plugin, version, os.Stderr))
		}
		tools[plugin.Name] = currentJSONTool{
			Versions:  resolved,
			Source:    filepath.Join(toolversion.Directory, toolversion.Source),
			Installed: installs.IsInstalled(conf, plugin, toolversions.Parse(resolved[0])),
		}
	}

	return json.NewEncoder(os.Stdout).Encode(tools)
}
