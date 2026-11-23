package main

import "testing"

// TestHatchbox runs the Hatchbox fork's integration tests. It
// lives in its own file so upstream changes to main_test.go merge cleanly.
func TestHatchbox(t *testing.T) {
	dir := t.TempDir()
	buildAsdf(t, dir)
	runBatsFile(t, dir, "hatchbox.bats")
}
