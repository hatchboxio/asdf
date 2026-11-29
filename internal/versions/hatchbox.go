package versions

import (
	"errors"
	"fmt"
	"io"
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
// a partial version like "24", "3.4" or "latest" into the newest stable
// release it matches, like "24.11.1". Versions that are installed, released as
// written, or don't start with a digit (system, lts, ref:...) are used as they
// are.
func resolvePartialVersion(conf config.Config, plugin plugins.Plugin, version string, stdErr io.Writer) string {
	if !isPartialCandidate(conf, plugin, version) {
		return version
	}

	allVersions, err := AllVersions(plugin, stdErr)
	if err != nil || slices.Contains(allVersions, version) {
		return version
	}

	matches := matchingVersions(allVersions, version)
	if len(matches) == 0 {
		return version
	}

	resolved := matches[len(matches)-1]
	fmt.Fprintf(stdErr, "resolved %s %s to %s\n", plugin.Name, version, resolved)
	return resolved
}

// InstalledMatch returns the newest installed release a partial version
// matches, for `asdf current --json` to report what `asdf install` resolved
// it to. A version that's installed as written, or matches nothing installed,
// is returned as it is.
func InstalledMatch(conf config.Config, plugin plugins.Plugin, version string, stdErr io.Writer) string {
	if !isPartialCandidate(conf, plugin, version) {
		return version
	}

	allVersions, err := AllVersions(plugin, stdErr)
	if err != nil {
		return version
	}

	matches := matchingVersions(allVersions, version)
	for i := len(matches) - 1; i >= 0; i-- {
		if installs.IsInstalled(conf, plugin, toolversions.Parse(matches[i])) {
			return matches[i]
		}
	}
	return version
}

// Partial versions are only resolved with `resolve_partial_versions = yes` in
// .asdfrc, which Hatchbox sets, so asdf otherwise installs versions as written.
func isPartialCandidate(conf config.Config, plugin plugins.Plugin, version string) bool {
	if setting, _ := conf.GetHook("resolve_partial_versions"); setting != "yes" {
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
