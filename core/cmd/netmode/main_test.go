package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/ohseobin/delistnet/core"
)

func runCLI(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestRunVersion(t *testing.T) {
	code, out, errOut := runCLI("--version")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if strings.TrimSpace(out) != "NetMode v0.3.1" {
		t.Errorf("stdout = %q, want NetMode v0.3.1", out)
	}
	if errOut != "" {
		t.Errorf("stderr = %q, want empty", errOut)
	}
}

func TestRunHelp(t *testing.T) {
	code, out, errOut := runCLI("--help")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	// "headless" and "gui" are also grepped by the CI smoke test in
	// .github/workflows/build.yml, so the v0.2 compatibility notes must stay.
	for _, want := range []string{"Usage", "--mode", "--check", "--split-size", "--no-update-check", "doh", "split", "ech", "headless", "gui", "NetMode.exe"} {
		if !strings.Contains(out, want) {
			t.Errorf("help output missing %q", want)
		}
	}
	if strings.Contains(strings.ToLower(out), "vpn") || strings.Contains(strings.ToLower(out), "wireguard") {
		t.Errorf("help output should not mention VPN mode:\n%s", out)
	}
	if strings.TrimSpace(errOut) != "" {
		t.Errorf("stderr = %q, want empty", errOut)
	}
}

func TestRunNoArgsPrintsUsage(t *testing.T) {
	code, out, errOut := runCLI()
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	for _, want := range []string{"Usage", "--mode", "NetMode.exe"} {
		if !strings.Contains(out, want) {
			t.Errorf("no-argument output missing %q", want)
		}
	}
	if strings.TrimSpace(errOut) != "" {
		t.Errorf("stderr = %q, want empty", errOut)
	}
}

// TestRunCompatFlagsHitConsolePath verifies that the legacy v0.2 flags are
// still accepted without opening any desktop UI: an invalid mode must fail
// with the normal console configuration error.
func TestRunCompatFlagsHitConsolePath(t *testing.T) {
	for _, flagArg := range []string{"--headless", "--gui"} {
		t.Run(flagArg, func(t *testing.T) {
			code, _, errOut := runCLI(flagArg, "--mode", "bogus")
			if code != 2 {
				t.Errorf("exit code = %d, want 2", code)
			}
			if !strings.Contains(errOut, "Configuration error") {
				t.Errorf("stderr = %q, want it to contain %q", errOut, "Configuration error")
			}
		})
	}
}

func TestRunRejectsBadInput(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"invalid mode", []string{"--mode", "bogus"}, "Configuration error"},
		{"removed vpn mode", []string{"--mode", "vpn"}, "Configuration error"},
		{"unknown mode flag with no-update-check", []string{"--no-update-check", "--mode", "vpn"}, "Configuration error"},
		{"invalid split size", []string{"--mode", "split", "--split-size", "1"}, "Configuration error"},
		{"negative split delay", []string{"--split-delay-ms", "-1"}, "Configuration error"},
		{"invalid listen", []string{"--listen", "127.0.0.1"}, "Configuration error"},
		{"unknown positional argument", []string{"extra"}, "Unknown argument"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, _, errOut := runCLI(tc.args...)
			if code != 2 {
				t.Errorf("exit code = %d, want 2", code)
			}
			if !strings.Contains(errOut, tc.want) {
				t.Errorf("stderr = %q, want it to contain %q", errOut, tc.want)
			}
		})
	}
}

func newTestDoH(t *testing.T, handler func(name string, qtype int) (int, []map[string]any)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("name")
		qtype, _ := strconv.Atoi(r.URL.Query().Get("type"))
		status, answer := handler(name, qtype)
		if answer == nil {
			answer = []map[string]any{}
		}
		w.Header().Set("Content-Type", "application/dns-json")
		_ = json.NewEncoder(w).Encode(map[string]any{"Status": status, "Answer": answer})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRunCheckWithDoH(t *testing.T) {
	srv := newTestDoH(t, func(name string, qtype int) (int, []map[string]any) {
		switch {
		case name == "ech.test" && qtype == 1:
			return 0, []map[string]any{{"name": name, "type": 1, "TTL": 60, "data": "203.0.113.10"}}
		case name == "ech.test" && qtype == 65:
			return 0, []map[string]any{{"name": name, "type": 65, "TTL": 60, "data": `1 . alpn=h2 ech="AEn+FAKECONFIG"`}}
		case name == "noech.test" && qtype == 1:
			return 0, []map[string]any{{"name": name, "type": 1, "TTL": 60, "data": "203.0.113.11"}}
		case name == "noech.test" && qtype == 65:
			return 0, []map[string]any{{"name": name, "type": 65, "TTL": 60, "data": `1 . alpn=h2`}}
		default:
			return 0, nil
		}
	})

	code, out, errOut := runCLI("--check", "ech.test", "--doh-url", srv.URL+"/dns-query")
	if code != 0 {
		t.Fatalf("check ech.test exit code = %d, stderr=%s", code, errOut)
	}
	for _, want := range []string{
		"DNS/ECH diagnostics: ech.test",
		"A          : 203.0.113.10",
		`HTTPS      : 1 . alpn=h2 ech="AEn+FAKECONFIG"`,
		"ECH        : advertised - ech=AEn+FAKECONFIG",
		"encrypted ECH handshake",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("check output missing %q:\n%s", want, out)
		}
	}

	code, out, _ = runCLI("--check", "noech.test", "--doh-url", srv.URL+"/dns-query")
	if code != 0 {
		t.Fatalf("check noech.test exit code = %d", code)
	}
	if !strings.Contains(out, "ECH        : not advertised") {
		t.Errorf("check output for no-ECH domain:\n%s", out)
	}
}

func TestRunCheckFailureReturnsNonZero(t *testing.T) {
	srv := newTestDoH(t, func(name string, qtype int) (int, []map[string]any) {
		return 3, nil // NXDOMAIN
	})
	code, out, _ := runCLI("--check", "missing.test", "--doh-url", srv.URL+"/dns-query")
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	for _, want := range []string{"lookup failed", "NXDOMAIN"} {
		if !strings.Contains(out, want) {
			t.Errorf("failure output missing %q:\n%s", want, out)
		}
	}
}

func TestRunCheckAcceptsNoUpdateCheckFlag(t *testing.T) {
	srv := newTestDoH(t, func(name string, qtype int) (int, []map[string]any) {
		if name == "plain.test" && qtype == 1 {
			return 0, []map[string]any{{"name": name, "type": 1, "TTL": 60, "data": "203.0.113.10"}}
		}
		return 0, nil
	})
	code, _, _ := runCLI("--no-update-check", "--check", "plain.test", "--doh-url", srv.URL+"/dns-query")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
}

func TestUpdateMessageBody(t *testing.T) {
	got := updateMessageBody("v0.2.0", "v0.1.0")
	want := "A new version of NetMode is available (v0.2.0).\nYou are currently running v0.1.0.\n\nOpen the download page now?"
	if got != want {
		t.Errorf("updateMessageBody = %q, want %q", got, want)
	}
}

func TestIsAllowedReleaseURL(t *testing.T) {
	allowed := []string{
		"https://github.com/ohseobin/delistnet/releases/tag/v0.2.0",
		"https://github.com/ohseobin/delistnet/releases/latest",
		"https://github.com/ohseobin/delistnet/",
	}
	for _, u := range allowed {
		if !isAllowedReleaseURL(u) {
			t.Errorf("isAllowedReleaseURL(%q) = false, want true", u)
		}
	}
	rejected := []string{
		"",
		"http://github.com/ohseobin/delistnet/releases/tag/v0.2.0",
		"https://evil.example/ohseobin/delistnet/releases",
		"https://github.com/ohseobin/delistnet-evil/releases",
		"https://github.com/ohseobin/delistnet/../other/repo",
		"https://github.com@evil.example/ohseobin/delistnet/",
		"javascript:alert(1)",
		"file:///C:/Windows/System32/calc.exe",
		"https://github.com/other/repo/releases",
	}
	for _, u := range rejected {
		if isAllowedReleaseURL(u) {
			t.Errorf("isAllowedReleaseURL(%q) = true, want false", u)
		}
	}
}

func TestNotifyUpdatePrintsNoticeAndPrompts(t *testing.T) {
	origCheck, origPrompt := checkForUpdate, showUpdatePrompt
	defer func() {
		checkForUpdate, showUpdatePrompt = origCheck, origPrompt
	}()

	releaseURL := "https://github.com/ohseobin/delistnet/releases/tag/v0.2.0"
	checkForUpdate = func(ctx context.Context, current string) (core.UpdateInfo, error) {
		return core.UpdateInfo{
			CurrentVersion:  current,
			LatestVersion:   "v0.2.0",
			ReleaseURL:      releaseURL,
			UpdateAvailable: true,
		}, nil
	}
	var prompted []string
	showUpdatePrompt = func(latest, current, url string) bool {
		prompted = []string{latest, current, url}
		return true
	}

	var buf bytes.Buffer
	notifyUpdate(context.Background(), &buf, "v0.1.0")
	out := buf.String()
	for _, want := range []string{
		"Update available: v0.2.0 (current: v0.1.0)",
		"Download: " + releaseURL,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("console notice missing %q:\n%s", want, out)
		}
	}
	if len(prompted) != 3 || prompted[0] != "v0.2.0" || prompted[1] != "v0.1.0" || prompted[2] != releaseURL {
		t.Errorf("showUpdatePrompt args = %v, want [v0.2.0 v0.1.0 %s]", prompted, releaseURL)
	}
}

func TestNotifyUpdateStaysQuiet(t *testing.T) {
	origCheck, origPrompt := checkForUpdate, showUpdatePrompt
	defer func() {
		checkForUpdate, showUpdatePrompt = origCheck, origPrompt
	}()

	cases := []struct {
		name string
		info core.UpdateInfo
		err  error
	}{
		{"up to date", core.UpdateInfo{CurrentVersion: "v0.1.0", LatestVersion: "v0.1.0", UpdateAvailable: false}, nil},
		{"no release yet (404)", core.UpdateInfo{}, core.ErrNoRelease},
		{"network error", core.UpdateInfo{}, errors.New("network unreachable")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			checkForUpdate = func(ctx context.Context, current string) (core.UpdateInfo, error) {
				return tc.info, tc.err
			}
			prompted := false
			showUpdatePrompt = func(latest, current, url string) bool {
				prompted = true
				return false
			}
			var buf bytes.Buffer
			notifyUpdate(context.Background(), &buf, "v0.1.0")
			if buf.Len() != 0 {
				t.Errorf("expected no output, got %q", buf.String())
			}
			if prompted {
				t.Error("showUpdatePrompt must not be called when there is no newer release")
			}
		})
	}
}
