package precompiled

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/asdf-vm/asdf/internal/toolversions"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestURL(t *testing.T) {
	t.Setenv("ASDF_RUBY_PRECOMPILED", "")
	t.Setenv("ASDF_RUBY_PRECOMPILED_URL", "")
	t.Setenv("RUBY_CONFIGURE_OPTS", "")

	version := func(v string) toolversions.Version { return toolversions.Parse(v) }

	url, ok := URL("ruby", version("3.4.7"), "linux", "amd64")
	assert.True(t, ok)
	assert.Equal(t, DefaultURL+"/3.4.7/ruby-3.4.7.x86_64_linux.tar.gz", url)

	url, ok = URL("ruby", version("2.0.0"), "linux", "arm64")
	assert.True(t, ok)
	assert.Equal(t, DefaultURL+"/2.0.0-p648/ruby-2.0.0-p648.arm64_linux.tar.gz", url)

	url, ok = URL("ruby", version("1.9.3-p551"), "linux", "arm64")
	assert.True(t, ok)
	assert.Equal(t, DefaultURL+"/1.9.3-p551/ruby-1.9.3-p551.arm64_linux.tar.gz", url)

	for _, skipped := range []struct {
		plugin, version, goos, goarch string
	}{
		{"nodejs", "22.1.0", "linux", "amd64"},
		{"ruby", "jruby-9.4.8.0", "linux", "amd64"},
		{"ruby", "truffleruby-24.0.0", "linux", "amd64"},
		{"ruby", "3.5.0-preview1", "linux", "amd64"},
		{"ruby", "3.4-dev", "linux", "amd64"},
		{"ruby", "ref:abc123", "linux", "amd64"},
		{"ruby", "3.4.7", "darwin", "arm64"},
		{"ruby", "3.4.7", "linux", "386"},
	} {
		_, ok := URL(skipped.plugin, version(skipped.version), skipped.goos, skipped.goarch)
		assert.False(t, ok, "%+v", skipped)
	}

	t.Setenv("ASDF_RUBY_PRECOMPILED_URL", "https://example.com/rubies/")
	url, _ = URL("ruby", version("3.4.7"), "linux", "amd64")
	assert.Equal(t, "https://example.com/rubies/3.4.7/ruby-3.4.7.x86_64_linux.tar.gz", url)

	for _, value := range []string{"0", "false", "FALSE", "no", "off"} {
		t.Setenv("ASDF_RUBY_PRECOMPILED", value)
		_, ok = URL("ruby", version("3.4.7"), "linux", "amd64")
		assert.False(t, ok, value)
	}

	t.Setenv("ASDF_RUBY_PRECOMPILED", "")
	t.Setenv("RUBY_CONFIGURE_OPTS", "--enable-yjit")
	_, ok = URL("ruby", version("3.4.7"), "linux", "amd64")
	assert.False(t, ok)
}

func TestInstallFromURL(t *testing.T) {
	RetryDelays = []time.Duration{time.Millisecond, time.Millisecond}
	t.Setenv("ASDF_RUBY_PRECOMPILED", "")
	t.Setenv("RUBY_CONFIGURE_OPTS", "")
	goos, goarch := GOOS, GOARCH
	GOOS, GOARCH = "linux", "amd64"
	t.Cleanup(func() { GOOS, GOARCH = goos, goarch })

	working := tarball(t, "#!/bin/sh\nexit 0\n")
	broken := tarball(t, "#!/bin/sh\necho 'cannot load such file -- openssl' >&2\nexit 1\n")
	var flaky atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/1.0.0/ruby-1.0.0.x86_64_linux.tar.gz":
			w.Write(working)
		case "/1.0.1/ruby-1.0.1.x86_64_linux.tar.gz":
			w.Write(broken)
		case "/1.0.2/ruby-1.0.2.x86_64_linux.tar.gz":
			w.Write([]byte("not a tarball"))
		case "/1.0.3/ruby-1.0.3.x86_64_linux.tar.gz":
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		case "/1.0.4/ruby-1.0.4.x86_64_linux.tar.gz":
			if flaky.Add(1) < 3 {
				http.Error(w, "unavailable", http.StatusBadGateway)
				return
			}
			w.Write(working)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("ASDF_RUBY_PRECOMPILED_URL", server.URL)

	run := func(t *testing.T, version string) (Result, string, string) {
		installDir, downloadDir := t.TempDir(), t.TempDir()
		var stdErr bytes.Buffer
		result := Install("ruby", toolversions.Parse(version), installDir, downloadDir, &stdErr)
		entries, _ := os.ReadDir(downloadDir)
		assert.Empty(t, entries, "download dir should be cleaned up")
		return result, installDir, stdErr.String()
	}

	t.Run("extracts the release into the install dir", func(t *testing.T) {
		result, installDir, _ := run(t, "1.0.0")
		assert.Equal(t, Result{Installed: true}, result)
		assert.FileExists(t, filepath.Join(installDir, "bin", "ruby"))
		assert.FileExists(t, filepath.Join(installDir, "lib", "ruby", "README"))
	})

	t.Run("compiles when there's no release", func(t *testing.T) {
		result, _, stdErr := run(t, "9.9.9")
		assert.Equal(t, Result{}, result)
		assert.Contains(t, stdErr, "(HTTP 404). Compiling from source instead.")
		assert.NotContains(t, stdErr, "retrying")
	})

	t.Run("compiles when the build doesn't work here", func(t *testing.T) {
		result, installDir, stdErr := run(t, "1.0.1")
		assert.Equal(t, Result{}, result)
		assert.Contains(t, stdErr, "cannot load such file -- openssl")
		entries, _ := os.ReadDir(installDir)
		assert.Empty(t, entries)
		assert.DirExists(t, installDir)
	})

	t.Run("compiles when the tarball doesn't extract", func(t *testing.T) {
		result, _, stdErr := run(t, "1.0.2")
		assert.Equal(t, Result{}, result)
		assert.Contains(t, stdErr, "tar:")
	})

	t.Run("fails instead of compiling when downloads keep failing", func(t *testing.T) {
		result, installDir, stdErr := run(t, "1.0.3")
		assert.False(t, result.Installed)
		assert.ErrorContains(t, result.Err, "couldn't download precompiled Ruby 1.0.3: HTTP 503")
		assert.Equal(t, 2, strings.Count(stdErr, "retrying"))
		entries, _ := os.ReadDir(installDir)
		assert.Empty(t, entries)
	})

	t.Run("retries temporary failures", func(t *testing.T) {
		result, _, _ := run(t, "1.0.4")
		assert.Equal(t, Result{Installed: true}, result)
	})
}

func TestSmokeTestRunsOnRuby(t *testing.T) {
	ruby, err := exec.LookPath("ruby")
	if err != nil {
		t.Skip("ruby not installed")
	}
	out, err := exec.Command(ruby, "-e", smokeTest).CombinedOutput()
	assert.NoError(t, err, string(out))
}

func TestInstallSkipsOtherPlugins(t *testing.T) {
	var stdErr bytes.Buffer
	assert.Equal(t, Result{}, Install("nodejs", toolversions.Parse("22.1.0"), t.TempDir(), t.TempDir(), &stdErr))
	assert.Empty(t, stdErr.String())
}

// tarball builds a release tarball laid out like precompiled-ruby's, with a
// top-level ruby-x.y.z directory and the given bin/ruby script.
func tarball(t *testing.T, rubyScript string) []byte {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "ruby-9.9.9")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "bin"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "lib", "ruby"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "bin", "ruby"), []byte(rubyScript), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "lib", "ruby", "README"), []byte("x"), 0o644))

	out := filepath.Join(dir, "ruby.tar.gz")
	cmd := exec.Command("tar", "-czf", out, "-C", dir, "ruby-9.9.9")
	require.NoError(t, cmd.Run())

	data, err := os.ReadFile(out)
	require.NoError(t, err)
	return data
}
