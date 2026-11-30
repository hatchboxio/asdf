// Package precompiled installs prebuilt Ruby releases from
// github.com/hatchboxio/precompiled-ruby before the ruby plugin compiles from
// source. This is a Hatchbox fork addition.
//
// A precompiled build is tried for `asdf install ruby <version>` when:
//   - the version is plain MRI (3.4.7, 2.7.8, 1.8.7-p374), not jruby-, dev or preview builds
//   - the machine is Linux on x86_64 or arm64
//   - ASDF_RUBY_PRECOMPILED isn't "0" or "false"
//   - RUBY_CONFIGURE_OPTS isn't set (custom build options mean compiling)
//
// When there's no release for the version (404), or the build doesn't work on
// this machine, the ruby plugin compiles it as usual. Other download failures
// (network errors, 5xx) are retried and then fail the install rather than
// starting a long compile, so a GitHub outage can't push small servers into
// building Ruby. ASDF_RUBY_PRECOMPILED_URL changes where releases come from.
package precompiled

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/asdf-vm/asdf/internal/plugins"
	"github.com/asdf-vm/asdf/internal/toolversions"
)

// DefaultURL is where precompiled Ruby releases are downloaded from.
const DefaultURL = "https://github.com/hatchboxio/precompiled-ruby/releases/download"

var mriVersion = regexp.MustCompile(`^\d+\.\d+\.\d+(-p\d+)?$`)

// Old Rubies are released under their full patch level.
var patchLevels = map[string]string{
	"1.8.7": "1.8.7-p374",
	"1.9.3": "1.9.3-p551",
	"2.0.0": "2.0.0-p648",
}

// The installed Ruby must start and load these, so a build missing a system
// library falls back to compiling instead of failing later in the app. The
// script stays Ruby 1.8 compatible; 1.8 has no psych or fiddle.
const smokeTest = `%w(openssl zlib socket digest/sha2).each { |lib| require lib }
%w(psych fiddle).each { |lib| require lib } if RUBY_VERSION >= "1.9"`

var (
	// Client downloads releases. Tests replace it.
	Client = &http.Client{Timeout: 10 * time.Minute}
	// GOOS picks the release platform's OS. Tests replace it.
	GOOS = runtime.GOOS
	// GOARCH picks the release platform's architecture. Tests replace it.
	GOARCH = runtime.GOARCH
	// RetryDelays are the waits between download attempts. Tests shorten them.
	RetryDelays = []time.Duration{2 * time.Second, 10 * time.Second}

	errNotFound = errors.New("HTTP 404")
)

// Result is the outcome of trying a precompiled install.
type Result struct {
	// Installed is true when a precompiled build was installed, so the plugin's
	// download and install callbacks must be skipped.
	Installed bool
	// Err is set when the download failed in a way that shouldn't fall back to
	// compiling. It's returned in place of the download callback's result.
	Err error
}

// Install installs a precompiled build of the version into installDir when the
// plugin is ruby and a release exists for this machine.
func Install(pluginName string, version toolversions.Version, installDir, downloadDir string, stdErr io.Writer) Result {
	url, ok := URL(pluginName, version, GOOS, GOARCH)
	if !ok {
		return Result{}
	}

	fmt.Fprintf(stdErr, "Downloading precompiled Ruby %s from %s\n", version.Value, url)
	err := install(url, installDir, downloadDir, stdErr)
	if err == nil {
		return Result{Installed: true}
	}

	cleanDir(installDir)

	var unusable unusableError
	if errors.Is(err, errNotFound) || errors.As(err, &unusable) {
		fmt.Fprintf(stdErr, "Couldn't use precompiled Ruby %s (%s). Compiling from source instead.\n", version.Value, err)
		return Result{}
	}

	return Result{Err: fmt.Errorf("couldn't download precompiled Ruby %s: %w (set ASDF_RUBY_PRECOMPILED=false to compile instead)", version.Value, err)}
}

// URL returns the release tarball for a Ruby version on an OS and
// architecture, and whether a precompiled build should be tried at all.
func URL(pluginName string, version toolversions.Version, goos, goarch string) (string, bool) {
	if pluginName != "ruby" || version.Type != "version" || !mriVersion.MatchString(version.Value) {
		return "", false
	}
	if disabled(os.Getenv("ASDF_RUBY_PRECOMPILED")) || os.Getenv("RUBY_CONFIGURE_OPTS") != "" {
		return "", false
	}

	platform, ok := platforms[goos+"/"+goarch]
	if !ok {
		return "", false
	}

	release := version.Value
	if full, ok := patchLevels[release]; ok {
		release = full
	}

	base := strings.TrimRight(os.Getenv("ASDF_RUBY_PRECOMPILED_URL"), "/")
	if base == "" {
		base = DefaultURL
	}
	return fmt.Sprintf("%s/%s/ruby-%s.%s.tar.gz", base, release, release, platform), true
}

// RunCallback runs a plugin callback unless a precompiled build was installed.
// A download error from Install is returned from the download callback.
func RunCallback(result Result, plugin plugins.Plugin, callback string, args []string, env map[string]string, stdOut, stdErr io.Writer) error {
	if result.Err != nil && callback == "download" {
		return result.Err
	}
	if result.Installed {
		return nil
	}
	return plugin.RunCallback(callback, args, env, stdOut, stdErr)
}

var platforms = map[string]string{
	"linux/amd64": "x86_64_linux",
	"linux/arm64": "arm64_linux",
}

// unusableError means the release downloaded but can't be used on this
// machine, so compiling is the right fallback.
type unusableError struct{ msg string }

func (e unusableError) Error() string { return e.msg }

func disabled(value string) bool {
	switch strings.ToLower(value) {
	case "0", "false", "no", "off":
		return true
	}
	return false
}

func install(url, installDir, downloadDir string, stdErr io.Writer) error {
	if err := os.MkdirAll(downloadDir, 0o777); err != nil {
		return err
	}
	tarball := filepath.Join(downloadDir, filepath.Base(url))
	defer os.Remove(tarball)

	if err := downloadWithRetries(url, tarball, stdErr); err != nil {
		return err
	}

	if out, err := exec.Command("tar", "-xzf", tarball, "-C", installDir, "--strip-components=1").CombinedOutput(); err != nil {
		return unusableError{fmt.Sprintf("tar: %s", strings.TrimSpace(string(out)))}
	}

	ruby := filepath.Join(installDir, "bin", "ruby")
	if out, err := exec.Command(ruby, "-e", smokeTest).CombinedOutput(); err != nil {
		return unusableError{fmt.Sprintf("%s doesn't work here: %s", ruby, strings.TrimSpace(string(out)))}
	}
	return nil
}

func downloadWithRetries(url, path string, stdErr io.Writer) error {
	err := download(url, path)
	for _, delay := range RetryDelays {
		if err == nil || errors.Is(err, errNotFound) {
			return err
		}
		fmt.Fprintf(stdErr, "Download failed (%s), retrying in %s\n", err, delay)
		time.Sleep(delay)
		err = download(url, path)
	}
	return err
}

func download(url, path string) error {
	resp, err := Client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return errNotFound
	default:
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	file, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(file, resp.Body); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// cleanDir empties a directory without removing it, so the install can
// continue into it.
func cleanDir(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		os.RemoveAll(filepath.Join(dir, entry.Name()))
	}
}
