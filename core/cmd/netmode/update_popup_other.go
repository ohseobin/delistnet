//go:build !windows

package main

// promptForUpdate is a no-op outside Windows; the console notice printed by
// notifyUpdate is the fallback.
func promptForUpdate(latest, current, releaseURL string) bool {
	return false
}
