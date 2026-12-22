//go:build unix

package ishlauncher

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const (
	defStderrDrainTimeout = time.Second
)

func startChildProcess(executable string, args []string, env []string) (*childProcess, error) {
	if !strings.Contains(executable, "/") {
		resolved, err := exec.LookPath(executable)
		if err != nil {
			return nil, fmt.Errorf("start appleseum: %w", err)
		}
		executable = resolved
	}

	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", os.DevNull, err)
	}
	defer devNull.Close()

	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("stderr pipe: %w", err)
	}
	defer stderrW.Close()

	argv := make([]string, 0, 1+len(args))
	argv = append(argv, executable)
	argv = append(argv, args...)

	// Use ForkExec directly to bypass os.checkPidfd (SYS_pidfd_open), which raises
	// fatal SIGSYS inside iSH on Linux/386.
	pid, err := syscall.ForkExec(executable, argv, &syscall.ProcAttr{
		Env:   env,
		Files: []uintptr{devNull.Fd(), devNull.Fd(), stderrW.Fd()},
	})
	if err != nil {
		stderrR.Close()
		return nil, fmt.Errorf("start appleseum: %w", err)
	}

	stderr := &tailBuffer{max: maxStderrTailBytes}
	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		defer stderrR.Close()
		_, _ = io.Copy(stderr, stderrR)
	}()

	child := &childProcess{done: make(chan struct{})}
	go func() {
		defer close(child.done)
		var status syscall.WaitStatus
		var waitErr error
		for {
			_, waitErr = syscall.Wait4(pid, &status, 0, nil)
			if !errors.Is(waitErr, syscall.EINTR) {
				break
			}
		}
		if waitErr != nil {
			child.err = fmt.Errorf("appleseum wait failed: %w", waitErr)
			return
		}
		if status.Exited() && status.ExitStatus() == 0 {
			return
		}
		select {
		case <-stderrDone:
		case <-time.After(defStderrDrainTimeout):
		}
		statusText := formatWaitStatus(status)
		if msg := stderr.String(); msg != "" {
			child.err = fmt.Errorf("appleseum exited (%s): %s", statusText, msg)
		} else {
			child.err = fmt.Errorf("appleseum exited (%s)", statusText)
		}
	}()
	return child, nil
}

func formatWaitStatus(status syscall.WaitStatus) string {
	switch {
	case status.Exited():
		return fmt.Sprintf("exit status %d", status.ExitStatus())
	case status.Signaled():
		return fmt.Sprintf("signal: %s", status.Signal())
	default:
		return fmt.Sprintf("wait status %#x", uint32(status))
	}
}
