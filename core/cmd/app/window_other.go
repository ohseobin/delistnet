//go:build darwin || linux

package main

import "os"

// showWindow opens the control screen and waits until quit (nil: don't wait).
func showWindow(url string, quit chan os.Signal) {
	openBrowser(url)
	if quit != nil {
		<-quit
	}
}
