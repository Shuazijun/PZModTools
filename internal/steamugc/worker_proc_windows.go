//go:build windows

package steamugc

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

func configureHiddenProc(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}
