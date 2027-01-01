//go:build windows

package main

import (
	"os"
	"syscall"
)

var (
	kernel32DLL       = syscall.NewLazyDLL("kernel32.dll")
	procAttachConsole = kernel32DLL.NewProc("AttachConsole")
	procGetFileType   = kernel32DLL.NewProc("GetFileType")
)

const (
	attachParentProcess = ^uintptr(0) // ATTACH_PARENT_PROCESS = (DWORD)-1
	fileTypeUnknown     = 0
)

func isUnredirectedStdHandle(stdHandleID int) bool {
	h, err := syscall.GetStdHandle(stdHandleID)
	if err != nil || h == 0 || h == syscall.InvalidHandle {
		return true
	}
	ft, _, _ := procGetFileType.Call(uintptr(h))
	return ft == fileTypeUnknown
}

// attachConsoleForCLI attaches to the parent terminal console when a
// windowsgui binary is run interactively for CLI subcommands, without
// touching redirected pipes or files.
func attachConsoleForCLI() {
	stdoutUnknown := isUnredirectedStdHandle(syscall.STD_OUTPUT_HANDLE)
	stderrUnknown := isUnredirectedStdHandle(syscall.STD_ERROR_HANDLE)
	if !stdoutUnknown && !stderrUnknown {
		return
	}
	r1, _, _ := procAttachConsole.Call(attachParentProcess)
	if r1 == 0 {
		return
	}
	conOut, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
	if err != nil {
		return
	}
	if stdoutUnknown {
		os.Stdout = conOut
	}
	if stderrUnknown {
		os.Stderr = conOut
	}
}
