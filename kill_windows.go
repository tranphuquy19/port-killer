//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"strconv"
)

// KillPID terminates a process via taskkill.exe (always available on Windows
// since XP). Without /F it requests a graceful close (WM_CLOSE for top-level
// windows); with /F it forces termination.
func KillPID(pid int, force bool) error {
	args := []string{"/PID", strconv.Itoa(pid)}
	if force {
		args = append(args, "/F")
	}
	out, err := exec.Command("taskkill", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("taskkill: %v: %s", err, string(out))
	}
	return nil
}

// SignalName returns a human-readable description of the action KillPID takes.
// Windows has no real SIGTERM/SIGKILL; we map to the closest equivalents.
func SignalName(force bool) string {
	if force {
		return "TerminateProcess"
	}
	return "WM_CLOSE"
}
