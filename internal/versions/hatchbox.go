package versions

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/asdf-vm/asdf/internal/config"
	"github.com/asdf-vm/asdf/internal/installs"
	"github.com/asdf-vm/asdf/internal/plugins"
	"github.com/asdf-vm/asdf/internal/resolve"
	"github.com/asdf-vm/asdf/internal/toolversions"
)

// addMissingPlugins is the Hatchbox fork's `asdf install` step that adds the
// plugin for each tool named in the nearest .tool-versions or mise config
// file, so an app's tools install without a `plugin add` for each first.
// Plugins come from the plugin index, like `asdf plugin add <name>`. A tool
// only the mise config names, like a dev tool the index doesn't have, is
// skipped with a warning; one in .tool-versions fails the install.
func addMissingPlugins(conf config.Config, dir string, stdErr io.Writer) (failures []error) {
	toolVersionsNames, miseNames, err := toolNames(conf, dir)
	if err != nil {
		return []error{err}
	}

	for _, name := range append(toolVersionsNames, miseNames...) {
		err := plugins.Add(conf, name, "", "")
		var existsErr plugins.PluginAlreadyExists
		switch {
		case errors.As(err, &existsErr):
		case err != nil && slices.Contains(toolVersionsNames, name):
			failures = append(failures, fmt.Errorf("unable to add plugin %s: %w", name, err))
		case err != nil:
			fmt.Fprintf(stdErr, "skipping %s from the mise config: unable to add plugin: %s\n", name, err)
		default:
			fmt.Fprintf(stdErr, "added plugin %s\n", name)
		}
	}
	return failures
}

// toolNames lists the tools in .tool-versions, and the other tools in the mise
// config file, in the first of dir and its parents that has either
func toolNames(conf config.Config, dir string) (toolVersionsNames, miseNames []string, err error) {
	for {
		names, found, err := resolve.MiseToolNames(dir)
		if err != nil {
			return nil, nil, err
		}

		tools, tvErr := toolversions.GetAllToolsAndVersions(filepath.Join(dir, conf.DefaultToolVersionsFilename))
		for _, tool := range tools {
			toolVersionsNames = append(toolVersionsNames, tool.Name)
		}
		for _, name := range names {
			if !slices.Contains(toolVersionsNames, name) {
				miseNames = append(miseNames, name)
			}
		}
		if found || tvErr == nil {
			return toolVersionsNames, miseNames, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return nil, nil, nil
		}
		dir = parent
	}
}

// resolvePartialVersion is the Hatchbox fork's `asdf install` step that turns
// a partial version like "24", "3.4" or "latest", or nodejs's "lts", into the
// newest stable release it matches, like "24.11.1". Versions that are
// installed, released as written, or otherwise don't start with a digit
// (system, ref:...) are used as they are.
func resolvePartialVersion(conf config.Config, plugin plugins.Plugin, version string, stdErr io.Writer) string {
	written := version
	if alias, ok := resolveAlias(conf, plugin, version, stdErr); ok {
		version = alias
	}

	if isPartialCandidate(conf, plugin, version) {
		allVersions, err := AllVersions(plugin, stdErr)
		if err == nil && !slices.Contains(allVersions, version) {
			if matches := matchingVersions(allVersions, version); len(matches) > 0 {
				version = matches[len(matches)-1]
			}
		}
	}

	if version != written {
		fmt.Fprintf(stdErr, "resolved %s %s to %s\n", plugin.Name, written, version)
	}
	return version
}

// InstalledMatch returns the newest installed release a partial version
// matches, for `asdf current --json` to report what `asdf install` resolved
// it to. A version that's installed as written, or matches nothing installed,
// is returned as it is.
func InstalledMatch(conf config.Config, plugin plugins.Plugin, version string, stdErr io.Writer) string {
	written := version
	if alias, ok := resolveAlias(conf, plugin, version, stdErr); ok {
		if installs.IsInstalled(conf, plugin, toolversions.Parse(alias)) {
			return alias
		}
		version = alias
	}

	if isPartialCandidate(conf, plugin, version) {
		if allVersions, err := AllVersions(plugin, stdErr); err == nil {
			matches := matchingVersions(allVersions, version)
			for i := len(matches) - 1; i >= 0; i-- {
				if installs.IsInstalled(conf, plugin, toolversions.Parse(matches[i])) {
					return matches[i]
				}
			}
		}
	}
	return written
}

// Partial versions are only resolved with `resolve_partial_versions = yes` in
// .asdfrc, which Hatchbox sets, so asdf otherwise installs versions as written.
func resolvingPartialVersions(conf config.Config) bool {
	setting, _ := conf.GetHook("resolve_partial_versions")
	return setting == "yes"
}

// resolveAlias resolves an alias like nodejs's "lts", "lts/iron" or
// "lts-iron" with the plugin's own `resolve` command, which asdf-nodejs has,
// so it's installed as an exact release rather than into a folder named "lts"
// that never moves on. It's only used when the command prints a version that
// starts with a digit, which may itself be partial: asdf-nodejs resolves
// "lts/jod" to "22".
func resolveAlias(conf config.Config, plugin plugins.Plugin, version string, stdErr io.Writer) (string, bool) {
	if !resolvingPartialVersions(conf) || !strings.HasPrefix(version, "lts") {
		return "", false
	}

	path, err := plugin.ExtensionCommandPath("resolve")
	if err != nil {
		return "", false
	}

	cmd := exec.Command(path, version)
	cmd.Stderr = stdErr
	output, err := cmd.Output()
	resolved := strings.TrimSpace(string(output))
	if err != nil || resolved == "" || resolved[0] < '0' || resolved[0] > '9' {
		return "", false
	}
	return resolved, true
}

func isPartialCandidate(conf config.Config, plugin plugins.Plugin, version string) bool {
	if !resolvingPartialVersions(conf) {
		return false
	}

	parsed := toolversions.Parse(version)
	numeric := version != "" && version[0] >= '0' && version[0] <= '9'
	return parsed.Type == "version" && (numeric || version == "latest") && !installs.IsInstalled(conf, plugin, parsed)
}

// matchingVersions keeps the stable releases in allVersions (in list-all
// order, oldest first) that version is a prefix of up to a "." or "-", so "3.1"
// matches "3.1.7" but not "3.10.0", and "2.0.0" matches "2.0.0-p648". "latest"
// matches every stable release that starts with a digit.
func matchingVersions(allVersions []string, version string) (matches []string) {
	for _, candidate := range filterByRegex(allVersions, latestFilterRegex, false) {
		if version == "latest" && candidate[0] >= '0' && candidate[0] <= '9' ||
			strings.HasPrefix(candidate, version+".") || strings.HasPrefix(candidate, version+"-") {
			matches = append(matches, candidate)
		}
	}
	return matches
}
