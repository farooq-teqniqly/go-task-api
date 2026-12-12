package main

import (
	"os"
	"testing"
)

// Passes locally so the pre-push hook allows the push, and fails on GitHub Actions.
func TestThrowaway_OnCI_Fails(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		t.Fatal("deliberate failure to test the required checks")
	}
}
