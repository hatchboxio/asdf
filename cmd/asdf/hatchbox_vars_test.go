package main

import "testing"

// TestHatchboxVars runs the Hatchbox fork's .asdf-vars integration tests. It
// lives in its own file so upstream changes to main_test.go merge cleanly.
func TestHatchboxVars(t *testing.T) {
	dir := t.TempDir()
	buildAsdf(t, dir)
	runBatsFile(t, dir, "hatchbox_vars.bats")
}
