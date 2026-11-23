package shims

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Hatchbox: shims run `exec asdf exec ...`, which fails with "asdf: command
// not found" from crontabs and scripts that call a shim by its full path with a
// bare PATH. pathFallback returns a line that appends the directory of the asdf
// binary writing the shim to PATH when asdf isn't already on it. It's empty
// when that binary isn't named asdf (go test, for example).
func pathFallback() string {
	binary := asdfBinary(os.Args[0])
	if binary == "" {
		return ""
	}
	return fmt.Sprintf("command -v asdf >/dev/null 2>&1 || PATH=\"$PATH\":%s\n", shellQuote(filepath.Dir(binary)))
}

// asdfBinary returns the absolute path asdf was run as, without resolving
// symlinks, so a symlinked install (such as Homebrew's) keeps working across
// upgrades.
func asdfBinary(argv0 string) string {
	if filepath.Base(argv0) != "asdf" {
		return ""
	}
	if !strings.Contains(argv0, "/") {
		found, err := exec.LookPath(argv0)
		if err != nil {
			return ""
		}
		argv0 = found
	}
	abs, err := filepath.Abs(argv0)
	if err != nil {
		return ""
	}
	return abs
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
