//go:build linux && 386

package main

import (
	"strings"
	"testing"
)

func TestLauncherOptionsIsh(t *testing.T) {
	o, err := parseOptions([]string{"--launcher=ish"})
	if err != nil || o.launcher != "ish" {
		t.Fatalf("parseOptions(--launcher=ish) = %+v, %v", o, err)
	}
	for _, args := range [][]string{
		{"--launcher="},
		{"--launcher=", "--settings"},
		{"--launcher=other"},
		{"--launcher=ish", "--settings"},
		{"--launcher=ish", "--http", "8080"},
		{"--launcher=ish", "--idle-timeout", "5m"},
		{"--launcher=ish", "extra"},
	} {
		if _, err := parseOptions(args); err == nil {
			t.Fatalf("parseOptions(%q) accepted invalid launcher options", args)
		}
	}
	if err := runLauncher("ish", false); err == nil || !strings.Contains(err.Error(), "iSH") {
		t.Fatalf("runLauncher outside iSH = %v, want iSH error", err)
	}
}
