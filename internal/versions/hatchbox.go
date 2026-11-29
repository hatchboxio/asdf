package versions

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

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
			// already installed, and left as it is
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
func resolvePartialVersion(conf config.Config, plugin plugins.Plugin, version string, stdErr io.Writer) (string, error) {
	resolved, err := resolveNodeLTS(conf, plugin, version)
	if err != nil {
		return "", err
	}
	if resolved != "" {
		fmt.Fprintf(stdErr, "resolved %s %s to %s\n", plugin.Name, version, resolved)
		return resolved, nil
	}

	if !isPartialCandidate(conf, plugin, version) {
		return version, nil
	}

	allVersions, err := AllVersions(plugin, stdErr)
	if err != nil || slices.Contains(allVersions, version) {
		return version, nil
	}

	matches := matchingVersions(allVersions, version)
	if len(matches) == 0 {
		return version, nil
	}

	resolved = matches[len(matches)-1]
	fmt.Fprintf(stdErr, "resolved %s %s to %s\n", plugin.Name, version, resolved)
	return resolved, nil
}

// InstalledMatch returns the newest installed release a partial version
// matches, for `asdf current --json` to report what `asdf install` resolved
// it to. A version that's installed as written, or matches nothing installed,
// is returned as it is. It only runs the plugin's list-all to order several
// installed matches, since installs are listed in directory order.
func InstalledMatch(conf config.Config, plugin plugins.Plugin, version string, stdErr io.Writer) string {
	if resolved, _ := resolveNodeLTS(conf, plugin, version); resolved != "" {
		if installs.IsInstalled(conf, plugin, toolversions.Parse(resolved)) {
			return resolved
		}
		return version
	}

	if !isPartialCandidate(conf, plugin, version) {
		return version
	}

	installed, err := installs.Installed(conf, plugin)
	if err != nil {
		return version
	}
	switch matches := matchingVersions(installed, version); len(matches) {
	case 0:
		return version
	case 1:
		return matches[0]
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

// resolveNodeLTS resolves nodejs's "lts", "lts/jod" or "lts-jod" to the
// newest release nodejs.org marks with that LTS line, so it's installed as an
// exact release rather than into a folder named "lts" that never moves on.
// asdf-nodejs's own resolve command only knows the codenames it lists by
// hand. NODEJS_ORG_MIRROR is honored like asdf-nodejs does. It returns ""
// for a version that isn't an LTS alias.
func resolveNodeLTS(conf config.Config, plugin plugins.Plugin, version string) (string, error) {
	if plugin.Name != "nodejs" || !resolvingPartialVersions(conf) {
		return "", nil
	}

	codename, isLTS := ltsCodename(version)
	if !isLTS {
		return "", nil
	}

	mirror := os.Getenv("NODEJS_ORG_MIRROR")
	if mirror == "" {
		mirror = "https://nodejs.org/dist"
	}
	resolved, err := newestNodeLTS(strings.TrimSuffix(mirror, "/")+"/index.json", codename)
	if err != nil {
		return "", fmt.Errorf("unable to resolve nodejs %s: %w", version, err)
	}
	return resolved, nil
}

// ltsCodename returns the LTS line an "lts", "lts/*", "lts/jod" or "lts-jod"
// version names, empty for the newest one
func ltsCodename(version string) (codename string, isLTS bool) {
	query := strings.ToLower(version)
	switch {
	case query == "lts" || query == "lts/*":
		return "", true
	case strings.HasPrefix(query, "lts/") || strings.HasPrefix(query, "lts-"):
		return query[4:], query[4:] != ""
	default:
		return "", false
	}
}

// newestNodeLTS returns the newest release in a nodejs.org index.json (newest
// first) on the LTS line codename, or on any LTS line when codename is empty
func newestNodeLTS(url, codename string) (string, error) {
	client := http.Client{Timeout: 30 * time.Second}
	response, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s returned %s", url, response.Status)
	}

	var releases []struct {
		Version string `json:"version"`
		LTS     any    `json:"lts"`
	}
	if err := json.NewDecoder(response.Body).Decode(&releases); err != nil {
		return "", fmt.Errorf("unable to read %s: %w", url, err)
	}

	for _, release := range releases {
		line, isLTS := release.LTS.(string)
		if isLTS && (codename == "" || strings.EqualFold(line, codename)) {
			return strings.TrimPrefix(release.Version, "v"), nil
		}
	}
	if codename == "" {
		return "", fmt.Errorf("no LTS release in %s", url)
	}
	return "", fmt.Errorf("no LTS line named %s in %s", codename, url)
}

// Partial versions are only resolved with `resolve_partial_versions = yes` in
// .asdfrc, which Hatchbox sets, so asdf otherwise installs versions as written.
func resolvingPartialVersions(conf config.Config) bool {
	setting, _ := conf.GetHook("resolve_partial_versions")
	return setting == "yes"
}

func isPartialCandidate(conf config.Config, plugin plugins.Plugin, version string) bool {
	if !resolvingPartialVersions(conf) {
		return false
	}

	parsed := toolversions.Parse(version)
	numeric := regexp.MustCompile(numericStartFilterRegex).MatchString(version)
	return parsed.Type == "version" && (numeric || version == "latest") && !installs.IsInstalled(conf, plugin, parsed)
}

// matchingVersions keeps the stable releases in allVersions (in list-all
// order, oldest first) that version is a prefix of up to a "." or "-", so "3.1"
// matches "3.1.7" but not "3.10.0", and "2.0.0" matches "2.0.0-p648". "latest"
// matches every stable release that starts with a digit.
func matchingVersions(allVersions []string, version string) (matches []string) {
	stable := filterByRegex(allVersions, latestFilterRegex, false)
	if version == "latest" {
		return filterByRegex(stable, numericStartFilterRegex, true)
	}
	for _, candidate := range stable {
		if strings.HasPrefix(candidate, version+".") || strings.HasPrefix(candidate, version+"-") {
			matches = append(matches, candidate)
		}
	}
	return matches
}
