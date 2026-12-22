//go:build !(linux && 386)

package main

import "testing"

func TestLauncherFlagNotRegisteredOutsideIshBuild(t *testing.T) {
	if _, err := parseOptions([]string{"--launcher=ish"}); err == nil {
		t.Fatal("parseOptions accepted --launcher outside linux/386 build")
	}
}
