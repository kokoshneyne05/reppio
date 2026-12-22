//go:build linux && 386

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"appleseum/backend/internal/ishlauncher"
)

func registerLauncherFlag(flags *flag.FlagSet, target *string) {
	flags.StringVar(target, "launcher", "", "")
}

func validateLauncher(value string, flagCount int) error {
	if flagCount > 1 {
		return errors.New("--launcher cannot be combined with other options")
	}
	if value != "ish" {
		return fmt.Errorf("unsupported launcher: %q", value)
	}
	return nil
}

func runLauncher(name string, ish bool) error {
	if name != "ish" {
		return fmt.Errorf("unsupported launcher: %s", name)
	}
	if !ish {
		return errors.New("--launcher=ish is only supported in iSH")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return ishlauncher.Run(ctx, ishlauncher.Config{})
}
