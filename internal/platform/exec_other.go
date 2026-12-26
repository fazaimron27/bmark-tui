//go:build !unix && !windows

package platform

import "os/exec"

func configureProcessGroup(*exec.Cmd) {}

func terminateProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}
