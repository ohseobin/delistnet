//go:build windows

package main

import (
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	user32DLL       = syscall.NewLazyDLL("user32.dll")
	procMessageBoxW = user32DLL.NewProc("MessageBoxW")
)

const (
	mbYesNo           = 0x00000004
	mbIconInformation = 0x00000040
	messageBoxIDYes   = 6
)

// promptForUpdate shows a native Windows message box (MessageBoxW) announcing
// a newer NetMode release. If the user chooses Yes, the verified release page
// is opened in the default browser. It runs on the background update-check
// goroutine so proxy startup is never blocked.
func promptForUpdate(latest, current, releaseURL string) bool {
	titlePtr, err := syscall.UTF16PtrFromString("NetMode Update Available")
	if err != nil {
		return false
	}
	bodyPtr, err := syscall.UTF16PtrFromString(updateMessageBody(latest, current))
	if err != nil {
		return false
	}

	r1, _, _ := procMessageBoxW.Call(
		0,
		uintptr(unsafe.Pointer(bodyPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		uintptr(mbYesNo|mbIconInformation),
	)
	runtime.KeepAlive(bodyPtr)
	runtime.KeepAlive(titlePtr)

	if int(r1) != messageBoxIDYes {
		return false
	}
	if !isAllowedReleaseURL(releaseURL) {
		return false
	}
	return openBrowser(releaseURL)
}

// openBrowser opens target with the default handler for https URLs via
// rundll32's FileProtocolHandler (no cgo and no extra dependencies).
func openBrowser(target string) bool {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	if err := cmd.Start(); err != nil {
		return false
	}
	_ = cmd.Process.Release()
	return true
}
