package versions

import (
	"slices"
	"testing"
)

func TestMatchingVersions(t *testing.T) {
	all := []string{"2.0.0-p647", "2.0.0-p648", "3.1.6", "3.1.7", "3.10.0", "24.0.0-rc.1", "24.9.0", "24.11.1", "25.0.0-pre", "jruby-9.4.0.0"}

	tests := map[string][]string{
		"3.1":    {"3.1.6", "3.1.7"},
		"3":      {"3.1.6", "3.1.7", "3.10.0"},
		"2.0.0":  {"2.0.0-p647", "2.0.0-p648"},
		"24":     {"24.9.0", "24.11.1"},
		"25":     nil,
		"4":      nil,
		"latest": {"2.0.0-p647", "2.0.0-p648", "3.1.6", "3.1.7", "3.10.0", "24.9.0", "24.11.1"},
	}
	for version, want := range tests {
		if got := matchingVersions(all, version); !slices.Equal(got, want) {
			t.Errorf("matchingVersions(%q) = %v, want %v", version, got, want)
		}
	}
}
