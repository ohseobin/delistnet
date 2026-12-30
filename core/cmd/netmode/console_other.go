//go:build !windows

package main

// setupConsole is a no-op outside Windows consoles.
func setupConsole() {}
