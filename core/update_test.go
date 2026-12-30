package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParseSemVer(t *testing.T) {
	valid := []struct {
		in   string
		want SemVer
	}{
		{"v0.1.0", SemVer{Major: 0, Minor: 1, Patch: 0}},
		{"0.2.0", SemVer{Major: 0, Minor: 2, Patch: 0}},
		{"V1.2.3", SemVer{Major: 1, Minor: 2, Patch: 3}},
		{" v2.3.4 ", SemVer{Major: 2, Minor: 3, Patch: 4}},
		{"1.2.3-rc.1", SemVer{Major: 1, Minor: 2, Patch: 3, Pre: []string{"rc", "1"}}},
		{"v1.2.3-beta.2+build.5", SemVer{Major: 1, Minor: 2, Patch: 3, Pre: []string{"beta", "2"}}},
		{"1.2.3+build.5", SemVer{Major: 1, Minor: 2, Patch: 3}},
		{"2", SemVer{Major: 2}},
		{"0.2", SemVer{Major: 0, Minor: 2}},
	}
	for _, tc := range valid {
		got, ok := ParseSemVer(tc.in)
		if !ok {
			t.Errorf("ParseSemVer(%q) ok = false, want true", tc.in)
			continue
		}
		if got.Major != tc.want.Major || got.Minor != tc.want.Minor || got.Patch != tc.want.Patch {
			t.Errorf("ParseSemVer(%q) = %+v, want %+v", tc.in, got, tc.want)
		}
		if len(got.Pre) != len(tc.want.Pre) {
			t.Errorf("ParseSemVer(%q) pre = %v, want %v", tc.in, got.Pre, tc.want.Pre)
			continue
		}
		for i := range got.Pre {
			if got.Pre[i] != tc.want.Pre[i] {
				t.Errorf("ParseSemVer(%q) pre = %v, want %v", tc.in, got.Pre, tc.want.Pre)
				break
			}
		}
	}

	invalid := []string{"", "   ", "v", "V", "nightly", "1.2.x", "1.2.3.4", "1.2.3-", "1.2.3-alpha..1", "1..2", "+build"}
	for _, in := range invalid {
		if got, ok := ParseSemVer(in); ok {
			t.Errorf("ParseSemVer(%q) = %+v, want ok=false", in, got)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v0.1.0", "v0.2.0", -1},
		{"v0.2.0", "v0.1.0", 1},
		{"v0.2.0", "0.2.0", 0},
		{"v0.2.0", "V0.2.0", 0},
		{"v0.10.0", "v0.2.0", 1},
		{"v1.0.0", "v0.99.99", 1},
		{"v0.2.0-rc.1", "v0.2.0", -1},
		{"v0.2.0", "v0.2.0-rc.1", 1},
		{"v0.2.0-rc.10", "v0.2.0-rc.2", 1},
		{"v0.2.0-alpha", "v0.2.0-beta", -1},
		{"v0.2.0-alpha.1", "v0.2.0-alpha.beta", -1},
		{"v0.2.0-alpha", "v0.2.0-alpha.1", -1},
		{"v0.2.0+build1", "v0.2.0+build2", 0},
		{"v0.2.0-rc.1+build1", "v0.2.0-rc.1+build2", 0},
		{"nightly", "v0.2.0", 0},
		{"v0.2.0", "nightly", 0},
		{"nightly", "nightly", 0},
	}
	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestUpdateCheckerAgainstHTTPTestServer(t *testing.T) {
	var gotAccept, gotUserAgent, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAccept = r.Header.Get("Accept")
		gotUserAgent = r.Header.Get("User-Agent")
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v0.2.0","html_url":"https://github.com/ohseobin/delistnet/releases/tag/v0.2.0"}`))
	}))
	defer srv.Close()

	endpoint := srv.URL + "/repos/ohseobin/delistnet/releases/latest"
	checker := &UpdateChecker{
		Endpoint:       endpoint,
		CurrentVersion: "v0.1.0",
		Timeout:        time.Second,
		Client:         srv.Client(),
	}
	info, err := checker.Check(context.Background())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if gotPath != "/repos/ohseobin/delistnet/releases/latest" {
		t.Errorf("request path = %q", gotPath)
	}
	if gotAccept != "application/vnd.github+json" {
		t.Errorf("Accept header = %q, want application/vnd.github+json", gotAccept)
	}
	if gotUserAgent != "NetMode/v0.1.0" {
		t.Errorf("User-Agent header = %q, want NetMode/v0.1.0", gotUserAgent)
	}
	if !info.UpdateAvailable {
		t.Error("expected UpdateAvailable = true for v0.1.0 -> v0.2.0")
	}
	if info.LatestVersion != "v0.2.0" {
		t.Errorf("LatestVersion = %q, want v0.2.0", info.LatestVersion)
	}
	if info.CurrentVersion != "v0.1.0" {
		t.Errorf("CurrentVersion = %q, want v0.1.0", info.CurrentVersion)
	}
	if info.ReleaseURL != "https://github.com/ohseobin/delistnet/releases/tag/v0.2.0" {
		t.Errorf("ReleaseURL = %q", info.ReleaseURL)
	}

	// Same version, or a running version ahead of the latest release: no update.
	for _, current := range []string{"v0.2.0", "0.2.0", "v0.3.0"} {
		checker.CurrentVersion = current
		info, err := checker.Check(context.Background())
		if err != nil {
			t.Fatalf("Check(%s): %v", current, err)
		}
		if info.UpdateAvailable {
			t.Errorf("UpdateAvailable = true for current %q vs latest v0.2.0", current)
		}
	}

	// A pre-release earlier than the latest release should still see the update.
	checker.CurrentVersion = "v0.2.0-rc.1"
	info, err = checker.Check(context.Background())
	if err != nil {
		t.Fatalf("Check(v0.2.0-rc.1): %v", err)
	}
	if !info.UpdateAvailable {
		t.Error("UpdateAvailable = false for current v0.2.0-rc.1 vs latest v0.2.0")
	}
}

func TestUpdateCheckerNonSemverTagIsNotAnUpdate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"nightly","html_url":"https://example.test/nightly"}`))
	}))
	defer srv.Close()

	checker := &UpdateChecker{Endpoint: srv.URL, CurrentVersion: "v0.1.0", Timeout: time.Second, Client: srv.Client()}
	info, err := checker.Check(context.Background())
	if err != nil {
		t.Fatalf("Check with non-semver tag should not error, got %v", err)
	}
	if info.UpdateAvailable {
		t.Error("non-semver tag must not trigger an update notice")
	}
	if info.LatestVersion != "nightly" {
		t.Errorf("LatestVersion = %q, want nightly", info.LatestVersion)
	}
}

func TestUpdateCheckerNoRelease(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
	}))
	defer srv.Close()

	checker := &UpdateChecker{Endpoint: srv.URL, CurrentVersion: "v0.1.0", Timeout: time.Second, Client: srv.Client()}
	info, err := checker.Check(context.Background())
	if !errors.Is(err, ErrNoRelease) {
		t.Fatalf("error = %v, want ErrNoRelease", err)
	}
	if info.UpdateAvailable {
		t.Error("UpdateAvailable should be false when no release exists")
	}
}

func TestUpdateCheckerServerErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`},
		{"invalid JSON", http.StatusOK, `not-json`},
		{"empty tag_name", http.StatusOK, `{"tag_name":"","html_url":"https://example.test"}`},
		{"rate limited", http.StatusForbidden, `{"message":"API rate limit exceeded"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			checker := &UpdateChecker{Endpoint: srv.URL, CurrentVersion: "v0.1.0", Timeout: time.Second, Client: srv.Client()}
			info, err := checker.Check(context.Background())
			if err == nil {
				t.Fatalf("expected an error for %s", tc.name)
			}
			if errors.Is(err, ErrNoRelease) {
				t.Fatalf("%s should not be reported as ErrNoRelease", tc.name)
			}
			if info.UpdateAvailable {
				t.Errorf("UpdateAvailable should be false on error")
			}
		})
	}
}

func TestUpdateCheckerTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer srv.Close()

	checker := &UpdateChecker{Endpoint: srv.URL, CurrentVersion: "v0.1.0", Timeout: 50 * time.Millisecond, Client: srv.Client()}
	start := time.Now()
	_, err := checker.Check(context.Background())
	if err == nil {
		t.Fatal("expected a timeout error")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("Check took %s despite a 50ms timeout", elapsed)
	}
}

func TestUpdateCheckerDefaults(t *testing.T) {
	checker := NewUpdateChecker("")
	if checker.Endpoint != DefaultReleaseAPIURL {
		t.Errorf("default endpoint = %q, want %q", checker.Endpoint, DefaultReleaseAPIURL)
	}
	if checker.Timeout != DefaultUpdateTimeout {
		t.Errorf("default timeout = %s, want %s", checker.Timeout, DefaultUpdateTimeout)
	}
	if checker.CurrentVersion != Version {
		t.Errorf("default current version = %q, want %q", checker.CurrentVersion, Version)
	}
	if DefaultUpdateTimeout > 5*time.Second {
		t.Errorf("DefaultUpdateTimeout = %s is too long for a launch check", DefaultUpdateTimeout)
	}
}

func TestFetchLatestReleaseDefaultUserAgentAndEndpoint(t *testing.T) {
	// An invalid endpoint should fail cleanly instead of panicking.
	if _, err := FetchLatestRelease(context.Background(), "://bad-endpoint", "", nil); err == nil {
		t.Error("expected an error for an invalid endpoint")
	}
}

func TestIsAllowedReleaseURL(t *testing.T) {
	allowed := []string{
		"https://github.com/ohseobin/delistnet/releases/tag/v0.3.0",
		"https://github.com/ohseobin/delistnet/releases/latest",
		"https://github.com/ohseobin/delistnet/",
	}
	for _, u := range allowed {
		if !IsAllowedReleaseURL(u) {
			t.Errorf("IsAllowedReleaseURL(%q) = false, want true", u)
		}
	}
	rejected := []string{
		"",
		"http://github.com/ohseobin/delistnet/releases/tag/v0.3.0",
		"https://evil.example/ohseobin/delistnet/releases",
		"https://github.com/ohseobin/delistnet-evil/releases",
		"https://github.com/ohseobin/delistnet/../other/repo",
		"https://github.com@evil.example/ohseobin/delistnet/",
		"javascript:alert(1)",
		"https://github.com/other/repo/releases",
	}
	for _, u := range rejected {
		if IsAllowedReleaseURL(u) {
			t.Errorf("IsAllowedReleaseURL(%q) = true, want false", u)
		}
	}
}
