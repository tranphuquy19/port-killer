//go:build linux || darwin

package main

import "syscall"

// KillPID sends SIGTERM (or SIGKILL when force) to pid. Returns the
// underlying syscall error so callers can distinguish EPERM / ESRCH.
func KillPID(pid int, force bool) error {
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	return syscall.Kill(pid, sig)
}

// SignalName returns the human-readable name of the signal KillPID will send.
func SignalName(force bool) string {
	if force {
		return "SIGKILL"
	}
	return "SIGTERM"
}
