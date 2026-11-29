package versions

import (
	"net/http"
	"net/http/httptest"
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

func TestLTSCodename(t *testing.T) {
	tests := map[string]struct {
		codename string
		isLTS    bool
	}{
		"lts":      {"", true},
		"LTS/*":    {"", true},
		"lts/jod":  {"jod", true},
		"lts-Iron": {"iron", true},
		"lts/":     {"", false},
		"24":       {"", false},
		"latest":   {"", false},
	}
	for version, want := range tests {
		if codename, isLTS := ltsCodename(version); codename != want.codename || isLTS != want.isLTS {
			t.Errorf("ltsCodename(%q) = %q, %v, want %q, %v", version, codename, isLTS, want.codename, want.isLTS)
		}
	}
}

func TestNewestNodeLTS(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`[
			{"version":"v27.0.0","lts":false},
			{"version":"v26.13.1","lts":"Lithium"},
			{"version":"v26.13.0","lts":"Lithium"},
			{"version":"v24.22.3","lts":"Krypton"},
			{"version":"v22.23.5","lts":"Jod"}
		]`))
	}))
	defer server.Close()

	tests := map[string]string{"": "26.13.1", "jod": "22.23.5", "krypton": "24.22.3"}
	for codename, want := range tests {
		if got, err := newestNodeLTS(server.URL, codename); got != want || err != nil {
			t.Errorf("newestNodeLTS(%q) = %q, %v, want %q", codename, got, err, want)
		}
	}

	if _, err := newestNodeLTS(server.URL, "nope"); err == nil {
		t.Error("unknown codename: no error")
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer failing.Close()
	if _, err := newestNodeLTS(failing.URL, ""); err == nil {
		t.Error("502: no error")
	}
}
