package versions

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/asdf-vm/asdf/internal/config"
	"github.com/asdf-vm/asdf/internal/plugins"
	"github.com/asdf-vm/asdf/internal/toolversions"
)

// addMissingPlugins is the Hatchbox fork's `asdf install` step that adds the
// plugin for each tool named in a .tool-versions file asdf would read for dir
// (dir, its parents and the home directory), so an app's tools install
// without a `plugin add` for each first. Plugins come from the plugin index,
// like `asdf plugin add <name>`.
func addMissingPlugins(conf config.Config, dir string, stdErr io.Writer) (failures []error) {
	for _, name := range toolNames(conf, dir) {
		err := plugins.Add(conf, name, "", "")
		var existsErr plugins.PluginAlreadyExists
		if errors.As(err, &existsErr) {
			continue
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("unable to add plugin %s: %w", name, err))
			continue
		}
		fmt.Fprintf(stdErr, "added plugin %s\n", name)
	}
	return failures
}

func toolNames(conf config.Config, dir string) (names []string) {
	dirs := []string{}
	for {
		dirs = append(dirs, dir)
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, home)
	}

	seen := map[string]bool{}
	for _, dir := range dirs {
		tools, err := toolversions.GetAllToolsAndVersions(filepath.Join(dir, conf.DefaultToolVersionsFilename))
		if err != nil {
			continue
		}
		for _, tool := range tools {
			if !seen[tool.Name] {
				seen[tool.Name] = true
				names = append(names, tool.Name)
			}
		}
	}
	return names
}
