//go:build !windows

package steamugc

import "os/exec"

func configureHiddenProc(cmd *exec.Cmd) {}
