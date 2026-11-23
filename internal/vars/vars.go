// Package vars loads environment variables from .asdf-vars files. It ports the
// `asdf vars` command from the bash asdf fork at github.com/excid3/asdf so
// every shim run through `asdf exec` gets the variables for its directory.
//
// Files are read lowest precedence first: $ASDF_DATA_DIR/vars, then each
// .asdf-vars from the outermost parent directory down to the working directory.
//
// The file format matches the bash fork exactly:
//
//	FOO=bar      sets FOO
//	FOO?=bar     sets FOO only when it is unset or empty
//	CERT=line 1  a line that doesn't start a variable continues the value
//	line 2       of the variable before it
//
// Each line is trimmed of surrounding spaces and tabs, values are literal (no
// quoting or expansion), and trailing newlines are dropped from a value.
package vars

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// FileName is the name of the per-directory vars file.
const FileName = ".asdf-vars"

var varLine = regexp.MustCompile(`^([A-Z_][0-9A-Za-z_]*)(\??)=(.*)$`)

// Var is one variable assignment from a vars file.
type Var struct {
	Name        string
	Value       string
	Conditional bool
}

// File is a parsed vars file.
type File struct {
	Path string
	Vars []Var
}

// Paths returns the vars files that apply to dir, lowest precedence first.
// Only files that exist are returned.
func Paths(dataDir, dir string) []string {
	var paths []string

	if dataDir != "" {
		if global := filepath.Join(dataDir, "vars"); isFile(global) {
			paths = append(paths, global)
		}
	}

	// Walk up from dir. Like the bash fork, the filesystem root is not checked.
	var found []string
	for root := filepath.Clean(dir); root != "/" && root != "." && root != ""; root = filepath.Dir(root) {
		if path := filepath.Join(root, FileName); isFile(path) {
			found = append(found, path)
		}
	}
	for i := len(found) - 1; i >= 0; i-- {
		paths = append(paths, found[i])
	}

	return paths
}

// Load reads and parses the vars files that apply to the current directory.
// Files that can't be read are reported on stderr and skipped, as `cat` did in
// the bash fork.
func Load(dataDir string) []File {
	dir, err := os.Getwd()
	if err != nil {
		return nil
	}

	var files []File
	for _, path := range Paths(dataDir, dir) {
		content, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "asdf: %s\n", err)
			continue
		}
		files = append(files, File{Path: path, Vars: Parse(string(content))})
	}
	return files
}

// Parse reads the variables in a vars file's content.
func Parse(content string) []Var {
	var vars []Var
	var current *Var
	var lines []string

	flush := func() {
		if current != nil {
			current.Value = strings.TrimRight(strings.Join(lines, "\n"), "\n")
			vars = append(vars, *current)
		}
	}

	for _, line := range strings.Split(content, "\n") {
		line = strings.Trim(line, " \t")

		if match := varLine.FindStringSubmatch(line); match != nil {
			flush()
			current = &Var{Name: match[1], Conditional: match[2] == "?"}
			lines = []string{match[3]}
		} else {
			// Lines before the first variable are ignored.
			lines = append(lines, line)
		}
	}
	flush()

	return vars
}

// Apply sets the variables from files onto env in order. A conditional
// variable is only set when env doesn't already have a non-empty value.
func Apply(env map[string]string, files []File) map[string]string {
	for _, file := range files {
		for _, v := range file.Vars {
			if v.Conditional && env[v.Name] != "" {
				continue
			}
			env[v.Name] = v.Value
		}
	}
	return env
}

// Setenv sets the variables from files on the current process, so commands
// asdf runs before it execs (such as pre-exec hooks) see them too.
func Setenv(files []File) {
	for _, file := range files {
		for _, v := range file.Vars {
			if v.Conditional && os.Getenv(v.Name) != "" {
				continue
			}
			os.Setenv(v.Name, v.Value)
		}
	}
}

// WriteScript writes files as a script for `eval` in a Bourne-compatible shell,
// in the same format the bash fork's `asdf vars` printed.
func WriteScript(w io.Writer, files []File) error {
	for _, file := range files {
		if _, err := fmt.Fprintf(w, "# %s\n", file.Path); err != nil {
			return err
		}
		for _, v := range file.Vars {
			assignment := fmt.Sprintf("export %s=%s", v.Name, quote(v.Value))
			if v.Conditional {
				assignment = fmt.Sprintf(`[ -n "$%s" ] || %s`, v.Name, assignment)
			}
			if _, err := fmt.Fprintln(w, assignment); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintln(w); err != nil {
			return err
		}
	}
	return nil
}

func quote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
