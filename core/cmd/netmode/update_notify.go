package main

import (
	"context"
	"fmt"
	"io"

	"github.com/ohseobin/delistnet/core"
)

// checkForUpdate is a package variable so tests can stub the network call.
var checkForUpdate = func(ctx context.Context, current string) (core.UpdateInfo, error) {
	return core.NewUpdateChecker(current).Check(ctx)
}

// showUpdatePrompt is platform-specific: a native Windows message box on
// Windows, a no-op elsewhere (the console notice is the fallback).
var showUpdatePrompt = promptForUpdate

// formatUpdateNotice returns the concise console notice shown when a newer
// release is available.
func formatUpdateNotice(info core.UpdateInfo) string {
	return fmt.Sprintf("[NetMode] Update available: %s (current: %s)\n[NetMode] Download: %s\n",
		info.LatestVersion, info.CurrentVersion, info.ReleaseURL)
}

// updateMessageBody is the body text shown in the native Windows update dialog.
func updateMessageBody(latest, current string) string {
	return fmt.Sprintf("A new version of NetMode is available (%s).\nYou are currently running %s.\n\nOpen the download page now?", latest, current)
}

// isAllowedReleaseURL reports whether raw is an HTTPS URL under NetMode's
// GitHub release area. Only such URLs may be opened in the default browser.
func isAllowedReleaseURL(raw string) bool {
	return core.IsAllowedReleaseURL(raw)
}

// notifyUpdate checks for a newer release and, if one exists, prints a short
// console notice and shows the platform update prompt. Missing releases
// (HTTP 404), network failures, and timeouts stay silent so offline users are
// never disturbed.
func notifyUpdate(ctx context.Context, w io.Writer, current string) {
	info, err := checkForUpdate(ctx, current)
	if err != nil || !info.UpdateAvailable {
		return
	}
	fmt.Fprint(w, formatUpdateNotice(info))
	showUpdatePrompt(info.LatestVersion, info.CurrentVersion, info.ReleaseURL)
}
