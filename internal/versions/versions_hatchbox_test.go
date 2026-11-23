package versions

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/asdf-vm/asdf/internal/installs"
	"github.com/asdf-vm/asdf/internal/precompiled"
	"github.com/asdf-vm/asdf/internal/toolversions"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Hatchbox: InstallOneVersion installs a precompiled Ruby instead of running
// the ruby plugin, and falls back to the plugin when there's no release.
func TestInstallOneVersionPrecompiledRuby(t *testing.T) {
	t.Setenv("ASDF_CONFIG_FILE", "testdata/asdfrc")
	t.Setenv("ASDF_RUBY_PRECOMPILED", "")
	t.Setenv("RUBY_CONFIGURE_OPTS", "")

	goos, goarch := precompiled.GOOS, precompiled.GOARCH
	precompiled.GOOS, precompiled.GOARCH = "linux", "amd64"
	t.Cleanup(func() { precompiled.GOOS, precompiled.GOARCH = goos, goarch })

	release := rubyTarball(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/3.4.7/ruby-3.4.7.x86_64_linux.tar.gz":
			w.Write(release)
		case "/3.2.0/ruby-3.2.0.x86_64_linux.tar.gz":
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("ASDF_RUBY_PRECOMPILED_URL", server.URL)
	precompiled.RetryDelays = []time.Duration{time.Millisecond}

	t.Run("installs the precompiled release and skips the plugin", func(t *testing.T) {
		conf, _ := generateConfig(t)
		plugin := installPlugin(t, conf, "dummy_plugin", "ruby")
		stdout, stderr := buildOutputs()

		require.NoError(t, InstallOneVersion(conf, plugin, "3.4.7", false, &stdout, &stderr))

		installDir := filepath.Join(conf.DataDir, "installs", "ruby", "3.4.7")
		assert.FileExists(t, filepath.Join(installDir, "bin", "ruby"))
		assert.NoFileExists(t, filepath.Join(installDir, "version"), "plugin install callback ran")
		assert.True(t, installs.IsInstalled(conf, plugin, toolversions.Parse("3.4.7")))
		assert.FileExists(t, filepath.Join(conf.DataDir, "shims", "ruby"))
		assert.Contains(t, stderr.String(), "Downloading precompiled Ruby 3.4.7")
	})

	t.Run("falls back to the plugin without a release", func(t *testing.T) {
		conf, _ := generateConfig(t)
		plugin := installPlugin(t, conf, "dummy_plugin", "ruby")
		stdout, stderr := buildOutputs()

		require.NoError(t, InstallOneVersion(conf, plugin, "3.3.1", false, &stdout, &stderr))

		assertVersionInstalled(t, conf.DataDir, "ruby", "3.3.1")
		assert.Contains(t, stderr.String(), "Couldn't use precompiled Ruby 3.3.1 (HTTP 404)")
	})

	t.Run("fails without compiling when the download keeps failing", func(t *testing.T) {
		conf, _ := generateConfig(t)
		plugin := installPlugin(t, conf, "dummy_plugin", "ruby")
		stdout, stderr := buildOutputs()

		err := InstallOneVersion(conf, plugin, "3.2.0", false, &stdout, &stderr)

		assert.ErrorContains(t, err, "failed to run download callback: couldn't download precompiled Ruby 3.2.0: HTTP 503")
		assert.NoFileExists(t, filepath.Join(conf.DataDir, "installs", "ruby", "3.2.0", "version"), "plugin install callback ran")
		assert.False(t, installs.IsInstalled(conf, plugin, toolversions.Parse("3.2.0")))
	})
}

func rubyTarball(t *testing.T) []byte {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "ruby-3.4.7", "bin")
	require.NoError(t, os.MkdirAll(bin, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "ruby"), []byte("#!/bin/sh\nexit 0\n"), 0o755))

	out := filepath.Join(dir, "ruby.tar.gz")
	require.NoError(t, exec.Command("tar", "-czf", out, "-C", dir, "ruby-3.4.7").Run())
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	return data
}
