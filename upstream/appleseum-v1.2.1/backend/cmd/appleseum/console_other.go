//go:build !unix && !windows

package main

import "io"

func enableConsoleAnsi(io.Writer) bool {
	return true
}

func terminalWidth(io.Writer) int {
	return 0
}
