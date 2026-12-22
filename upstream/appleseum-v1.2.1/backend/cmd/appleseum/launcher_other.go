//go:build !(linux && 386)

package main

import "flag"

func registerLauncherFlag(*flag.FlagSet, *string) {}

func validateLauncher(string, int) error { return nil }

func runLauncher(string, bool) error { return nil }
