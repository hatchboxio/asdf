package resolve

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeMiseFile(t *testing.T, name, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestFindVersionsInMiseFile(t *testing.T) {
	dir := writeMiseFile(t, "mise.toml", `
[env]
RAILS_ENV = "production"

[tools]
ruby = "3.4"
node = ["22", "20"]
bun = { version = "1.2", os = ["linux"] }
"npm:prettier" = "latest"
`)

	tests := map[string][]string{
		"ruby":   {"3.4"},
		"nodejs": {"22", "20"},
		"bun":    {"1.2"},
	}
	for plugin, want := range tests {
		versions, found, err := findVersionsInMiseFile(dir, plugin)
		if err != nil || !found || !slices.Equal(versions.Versions, want) || versions.Source != "mise.toml" || versions.Directory != dir {
			t.Errorf("%s: got %+v, %v, %v; want %v from mise.toml", plugin, versions, found, err, want)
		}
	}

	if _, found, _ := findVersionsInMiseFile(dir, "python"); found {
		t.Error("python: found a version that isn't set")
	}

	names, found, err := MiseToolNames(dir)
	slices.Sort(names)
	if err != nil || !found || !slices.Equal(names, []string{"bun", "nodejs", "ruby"}) {
		t.Errorf("MiseToolNames = %v, %v, %v", names, found, err)
	}
}

func TestFindVersionsInDotMiseFile(t *testing.T) {
	dir := writeMiseFile(t, ".mise.toml", "[tools]\ngo = \"1.26\"\n")

	versions, found, err := findVersionsInMiseFile(dir, "golang")
	if err != nil || !found || !slices.Equal(versions.Versions, []string{"1.26"}) || versions.Source != ".mise.toml" {
		t.Errorf("got %+v, %v, %v", versions, found, err)
	}
}

func TestFindVersionsInMiseFileErrors(t *testing.T) {
	if _, found, err := findVersionsInMiseFile(t.TempDir(), "ruby"); found || err != nil {
		t.Errorf("no mise file: got %v, %v", found, err)
	}

	if _, _, err := findVersionsInMiseFile(writeMiseFile(t, "mise.toml", "[tools\n"), "ruby"); err == nil {
		t.Error("invalid TOML: no error")
	}

	if _, _, err := findVersionsInMiseFile(writeMiseFile(t, "mise.toml", "[tools]\nruby = { os = [\"linux\"] }\n"), "ruby"); err == nil {
		t.Error("table without a version: no error")
	}
}
