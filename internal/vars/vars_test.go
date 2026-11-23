package vars

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []Var
	}{
		{"simple", "FOO=bar\nBAZ=qux\n", []Var{{"FOO", "bar", false}, {"BAZ", "qux", false}}},
		{"no trailing newline", "FOO=bar", []Var{{"FOO", "bar", false}}},
		{"empty value", "FOO=\n", []Var{{"FOO", "", false}}},
		{"equals in value", "URL=postgres://u:p@h/db?a=b\n", []Var{{"URL", "postgres://u:p@h/db?a=b", false}}},
		{"literal value", "A='$HOME' \"x\" `id` \\n $(id)\n", []Var{{"A", "'$HOME' \"x\" `id` \\n $(id)", false}}},
		{"conditional", "FOO?=bar\n", []Var{{"FOO", "bar", true}}},
		{"multi-line", "KEY=-----BEGIN\nabc\n-----END\nNEXT=1\n", []Var{{"KEY", "-----BEGIN\nabc\n-----END", false}, {"NEXT", "1", false}}},
		{"trims lines", "  FOO=bar  \n\tline\t\n", []Var{{"FOO", "bar\nline", false}}},
		{"drops trailing blank lines", "FOO=bar\n\n\n", []Var{{"FOO", "bar", false}}},
		{"keeps inner blank lines", "FOO=a\n\nb\n", []Var{{"FOO", "a\n\nb", false}}},
		{"ignores lines before first var", "# comment\nFOO=bar\n", []Var{{"FOO", "bar", false}}},
		{"lowercase start continues value", "FOO=a\nbar=b\n", []Var{{"FOO", "a\nbar=b", false}}},
		{"mixed case name", "_Foo1=a\n", []Var{{"_Foo1", "a", false}}},
		{"duplicate", "A=1\nA=2\n", []Var{{"A", "1", false}, {"A", "2", false}}},
		{"empty file", "", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, Parse(tt.content))
		})
	}
}

func TestPaths(t *testing.T) {
	dataDir := t.TempDir()
	root := t.TempDir()
	app := filepath.Join(root, "app")
	release := filepath.Join(app, "releases", "1")
	require.NoError(t, os.MkdirAll(release, 0o755))

	writeFile(t, filepath.Join(dataDir, "vars"), "G=1\n")
	writeFile(t, filepath.Join(root, FileName), "R=1\n")
	writeFile(t, filepath.Join(release, FileName), "X=1\n")
	require.NoError(t, os.Mkdir(filepath.Join(app, FileName), 0o755)) // directories are skipped

	assert.Equal(t, []string{
		filepath.Join(dataDir, "vars"),
		filepath.Join(root, FileName),
		filepath.Join(release, FileName),
	}, Paths(dataDir, release))

	assert.Equal(t, []string{filepath.Join(root, FileName)}, Paths("", app))
}

func TestApply(t *testing.T) {
	files := []File{
		{Vars: []Var{{"A", "outer", false}, {"B", "default", true}, {"C", "default", true}, {"D", "default", true}}},
		{Vars: []Var{{"A", "inner", false}, {"E", "x", false}, {"E", "y", true}}},
	}
	env := Apply(map[string]string{"B": "set", "C": ""}, files)

	assert.Equal(t, map[string]string{"A": "inner", "B": "set", "C": "default", "D": "default", "E": "x"}, env)
}

func TestWriteScript(t *testing.T) {
	var out strings.Builder
	files := []File{{Path: "/a/.asdf-vars", Vars: []Var{{"A", "it's", false}, {"B", "x\ny", true}}}}
	require.NoError(t, WriteScript(&out, files))

	assert.Equal(t, "# /a/.asdf-vars\nexport A='it'\\''s'\n[ -n \"$B\" ] || export B='x\ny'\n\n", out.String())
}

// TestMatchesBashFork runs the bash fork's `asdf vars` (vendored in testdata
// from github.com/excid3/asdf) and this package on the same files, then checks
// both print the same script and that evaluating it gives the same environment
// as Apply.
func TestMatchesBashFork(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not installed")
	}
	script, err := filepath.Abs("testdata/command-vars.bash")
	require.NoError(t, err)

	cases := map[string]string{
		"simple":       "FOO=bar\nBAZ=qux\n",
		"quotes":       "A=it's \"quoted\" '' \\ `id` $(id) $HOME\n",
		"multi-line":   "KEY=-----BEGIN KEY-----\nMIIE\n  indented\n\n-----END KEY-----\nNEXT=1",
		"json":         `JSON={"a":"b\n","c":[1,2]}` + "\n",
		"conditional":  "PRESET?=ignored\nUNSET?=used\nEMPTY?=used\n",
		"comment":      "# leading comment\nFOO=bar\n",
		"lowercase":    "FOO=a\nlower=b\n",
		"duplicates":   "A=1\nA=2\nB?=3\n",
		"trailing":     "A=1\n\n\n  \n",
		"whitespace":   "  A=1  \n\tB=2\t\n",
		"equals":       "URL=redis://:p=w@h:6379/0?x=y\n",
		"empty value":  "A=\nB=x\n",
		"crlf":         "A=1\r\nB=2\r\n",
		"no newline":   "A=1",
		"unicode":      "A=héllo wörld ✓\n",
		"empty":        "",
		"only comment": "# nothing\n",
	}

	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			dataDir := t.TempDir()
			root := t.TempDir()
			dir := filepath.Join(root, "app", "current")
			require.NoError(t, os.MkdirAll(dir, 0o755))

			writeFile(t, filepath.Join(dataDir, "vars"), "GLOBAL=1\nPRESET?=global\n")
			writeFile(t, filepath.Join(root, FileName), "OUTER=1\nA=outer\n")
			writeFile(t, filepath.Join(dir, FileName), content)

			baseEnv := []string{"PATH=" + os.Getenv("PATH"), "ASDF_DIR=" + dataDir, "PRESET=preset", "EMPTY="}

			cmd := exec.Command(bash, script)
			cmd.Dir = dir
			cmd.Env = append(baseEnv, "PWD="+dir)
			want, err := cmd.Output()
			require.NoError(t, err)

			var files []File
			for _, path := range Paths(dataDir, dir) {
				data, err := os.ReadFile(path)
				require.NoError(t, err)
				files = append(files, File{Path: path, Vars: Parse(string(data))})
			}
			var got strings.Builder
			require.NoError(t, WriteScript(&got, files))
			assert.Equal(t, string(want), got.String())

			// Evaluate the bash fork's script and compare the environment it
			// produces with Apply.
			eval := exec.Command(bash, "-c", `eval "$1"; env -0`, "bash", string(want))
			eval.Env = baseEnv
			out, err := eval.Output()
			require.NoError(t, err)

			evaluated := map[string]string{}
			for _, kv := range strings.Split(string(out), "\x00") {
				if name, value, ok := strings.Cut(kv, "="); ok {
					evaluated[name] = value
				}
			}
			applied := Apply(map[string]string{"PRESET": "preset", "EMPTY": ""}, files)
			for name, value := range applied {
				assert.Equal(t, value, evaluated[name], name)
			}
		})
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}
