package model

import "testing"

// TestSpeciesLogf checks that Logf appends formatted text to the log.
func TestSpeciesLogf(t *testing.T) {
	sp := &Species{Log: []byte("a\n")}
	sp.Logf("b %d\n", 2)
	sp.Logf("c")
	if got, want := string(sp.Log), "a\nb 2\nc"; got != want {
		t.Errorf("Log = %q, want %q", got, want)
	}
}
