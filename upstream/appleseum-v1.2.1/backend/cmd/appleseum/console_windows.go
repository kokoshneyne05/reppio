//go:build windows

package main

import (
	"io"
	"os"

	"golang.org/x/sys/windows"
)

func enableConsoleAnsi(w io.Writer) bool {
	if file, ok := w.(*os.File); ok {
		handle := windows.Handle(file.Fd())
		var mode uint32
		if err := windows.GetConsoleMode(handle, &mode); err == nil {
			if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
				return true
			}
			return windows.SetConsoleMode(handle, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil
		}
	}
	return hasWindowsAnsiEnv()
}

func terminalWidth(w io.Writer) int {
	file, ok := w.(*os.File)
	if !ok {
		return 0
	}
	info, err := file.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return 0
	}
	var screen windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(windows.Handle(file.Fd()), &screen); err != nil {
		return 0
	}
	width := int(screen.Window.Right-screen.Window.Left) + 1
	if width <= 0 {
		return 0
	}
	return width
}
