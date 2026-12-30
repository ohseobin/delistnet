//go:build windows

package main

import (
	"os"
	"syscall"
)

var (
	kernel32DLL            = syscall.NewLazyDLL("kernel32.dll")
	procSetConsoleOutputCP = kernel32DLL.NewProc("SetConsoleOutputCP")
	procSetConsoleCP       = kernel32DLL.NewProc("SetConsoleCP")
	procAttachConsole      = kernel32DLL.NewProc("AttachConsole")
	procGetStdHandle       = kernel32DLL.NewProc("GetStdHandle")
)

const (
	attachParentProcess = ^uintptr(0)      // (DWORD)-1: ATTACH_PARENT_PROCESS
	stdOutputHandle     = ^uintptr(0) - 10 // (DWORD)-11: STD_OUTPUT_HANDLE
)

// setupConsole prepares console output for the Windows executable.
//
// The engine is built as a GUI-subsystem program (-H=windowsgui) so that
// double-clicking it never flashes a black console window. CLI runs still need
// their output to land in the calling terminal:
//
//   - Output redirected to a file or pipe (netmode --help > out.txt, CI):
//     the standard handle is already valid, so it is left untouched.
//   - Started from cmd.exe / PowerShell: attach to the parent console and
//     re-point stdout/stderr at CONOUT$ so output appears in that terminal.
//   - Started from Explorer (no parent console): nothing to attach; the
//     program prints usage and exits.
//
// The attached console is switched to UTF-8 (code page 65001) so punctuation
// and messages render correctly in cmd.exe and PowerShell.
func setupConsole() {
	if !stdoutRedirected() {
		attachParentConsole()
	}
	_, _, _ = procSetConsoleOutputCP.Call(uintptr(65001))
	_, _, _ = procSetConsoleCP.Call(uintptr(65001))
}

func stdoutRedirected() bool {
	h, _, _ := procGetStdHandle.Call(stdOutputHandle)
	return h != 0 && h != ^uintptr(0)
}

func attachParentConsole() {
	if r, _, _ := procAttachConsole.Call(attachParentProcess); r == 0 {
		return
	}
	out, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
	if err != nil {
		return
	}
	os.Stdout = out
	os.Stderr = out
}
