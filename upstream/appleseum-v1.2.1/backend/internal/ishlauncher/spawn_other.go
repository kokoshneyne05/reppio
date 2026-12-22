//go:build !unix

package ishlauncher

import (
	"fmt"
	"io"
	"os/exec"
)

func startChildProcess(executable string, args []string, env []string) (*childProcess, error) {
	stderr := &tailBuffer{max: maxStderrTailBytes}
	cmd := exec.Command(executable, args...)
	cmd.Env = env
	cmd.Stdin = nil
	cmd.Stdout = io.Discard
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start appleseum: %w", err)
	}

	child := &childProcess{done: make(chan struct{})}
	go func() {
		waitErr := cmd.Wait()
		if waitErr != nil {
			if msg := stderr.String(); msg != "" {
				child.err = fmt.Errorf("appleseum exited (%v): %s", waitErr, msg)
			} else {
				child.err = fmt.Errorf("appleseum exited: %w", waitErr)
			}
		}
		close(child.done)
	}()
	return child, nil
}
