//go:build windows

package platform

import "os/exec"

func configureProcessGroup(*exec.Cmd) {}

// terminateProcessTree kills the direct launcher process on Windows. Full
// descendant-tree termination would require a Job Object; detached launches
// remain best-effort and are reaped by the Wait goroutine.
func terminateProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}
