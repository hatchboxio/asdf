package shims

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAsdfBinary(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "asdf")
	require.NoError(t, os.WriteFile(binary, []byte("#!/bin/sh\n"), 0o755))

	assert.Equal(t, binary, asdfBinary(binary))
	assert.Equal(t, "", asdfBinary(filepath.Join(dir, "shims.test")))

	t.Setenv("PATH", dir)
	assert.Equal(t, binary, asdfBinary("asdf"))

	t.Setenv("PATH", t.TempDir())
	assert.Equal(t, "", asdfBinary("asdf"))
}

func TestPathFallback(t *testing.T) {
	argv0 := os.Args[0]
	t.Cleanup(func() { os.Args[0] = argv0 })

	os.Args[0] = "/home/deploy/it's/bin/asdf"
	assert.Equal(t, "command -v asdf >/dev/null 2>&1 || PATH=\"$PATH\":'/home/deploy/it'\\''s/bin'\n", pathFallback())

	os.Args[0] = "/tmp/shims.test"
	assert.Equal(t, "", pathFallback())
}
