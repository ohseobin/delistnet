package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultReleaseAPIURL is the GitHub API endpoint for NetMode's latest
// published release.
const DefaultReleaseAPIURL = "https://api.github.com/repos/ohseobin/delistnet/releases/latest"

// DefaultUpdateTimeout bounds the launch update check so offline users are
// never kept waiting.
const DefaultUpdateTimeout = 3 * time.Second

// ErrNoRelease is returned when the repository has no published release yet
// (HTTP 404). Callers should treat this as "nothing to report".
var ErrNoRelease = errors.New("no published release found")

// Release is the subset of the GitHub release JSON that NetMode uses.
type Release struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
}

// UpdateInfo is the outcome of comparing the running version with the latest
// published release.
type UpdateInfo struct {
	CurrentVersion  string
	LatestVersion   string // release tag name, for example "v0.2.0"
	ReleaseURL      string
	UpdateAvailable bool
}

// SemVer is a parsed semantic version. Build metadata is ignored.
type SemVer struct {
	Major int
	Minor int
	Patch int
	Pre   []string
}

// ParseSemVer parses a semantic version such as "v1.2.3", "1.2.3-rc.1" or
// "1.2.3+build.5". A leading "v"/"V" prefix is optional, and missing minor or
// patch components default to zero. Non-semver strings report ok=false.
func ParseSemVer(raw string) (SemVer, bool) {
	s := strings.TrimSpace(raw)
	if len(s) > 0 && (s[0] == 'v' || s[0] == 'V') {
		s = s[1:]
	}
	if s == "" {
		return SemVer{}, false
	}
	// Build metadata ("+...") does not affect precedence.
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
		if s == "" {
			return SemVer{}, false
		}
	}

	var pre []string
	if i := strings.IndexByte(s, '-'); i >= 0 {
		prePart := s[i+1:]
		s = s[:i]
		if prePart == "" {
			return SemVer{}, false
		}
		pre = strings.Split(prePart, ".")
		for _, id := range pre {
			if id == "" {
				return SemVer{}, false
			}
		}
	}

	parts := strings.Split(s, ".")
	if len(parts) < 1 || len(parts) > 3 {
		return SemVer{}, false
	}
	var nums [3]int
	for i, part := range parts {
		if part == "" {
			return SemVer{}, false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return SemVer{}, false
			}
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return SemVer{}, false
		}
		nums[i] = n
	}
	return SemVer{Major: nums[0], Minor: nums[1], Patch: nums[2], Pre: pre}, true
}

// CompareSemVer compares two parsed versions and returns -1 if a < b, 0 if
// they are equal, or 1 if a > b, following semantic version precedence.
func CompareSemVer(a, b SemVer) int {
	if c := cmpInt(a.Major, b.Major); c != 0 {
		return c
	}
	if c := cmpInt(a.Minor, b.Minor); c != 0 {
		return c
	}
	if c := cmpInt(a.Patch, b.Patch); c != 0 {
		return c
	}
	// A pre-release has lower precedence than the corresponding normal release.
	if len(a.Pre) == 0 && len(b.Pre) == 0 {
		return 0
	}
	if len(a.Pre) == 0 {
		return 1
	}
	if len(b.Pre) == 0 {
		return -1
	}
	for i := 0; i < len(a.Pre) && i < len(b.Pre); i++ {
		if c := comparePreID(a.Pre[i], b.Pre[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(a.Pre) < len(b.Pre):
		return -1
	case len(a.Pre) > len(b.Pre):
		return 1
	default:
		return 0
	}
}

// CompareVersions compares two version strings, each with an optional "v"
// prefix. Versions that cannot be parsed as semantic versions compare as
// equal (0) so an unexpected tag never triggers a false update notice.
func CompareVersions(a, b string) int {
	pa, oka := ParseSemVer(a)
	pb, okb := ParseSemVer(b)
	if !oka || !okb {
		return 0
	}
	return CompareSemVer(pa, pb)
}

func comparePreID(a, b string) int {
	an, aNum := parseNumericID(a)
	bn, bNum := parseNumericID(b)
	switch {
	case aNum && bNum:
		return cmpInt(an, bn)
	case aNum:
		return -1 // numeric identifiers have lower precedence than alphanumeric ones
	case bNum:
		return 1
	default:
		if a < b {
			return -1
		}
		if a > b {
			return 1
		}
		return 0
	}
}

func parseNumericID(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	return n, true
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

// FetchLatestRelease fetches the latest release metadata from a GitHub API
// endpoint. An empty endpoint uses DefaultReleaseAPIURL, an empty user agent
// uses "NetMode/<Version>", and a nil client uses a short-timeout default.
func FetchLatestRelease(ctx context.Context, endpoint, userAgent string, client *http.Client) (Release, error) {
	if strings.TrimSpace(endpoint) == "" {
		endpoint = DefaultReleaseAPIURL
	}
	if strings.TrimSpace(userAgent) == "" {
		userAgent = "NetMode/" + Version
	}
	if client == nil {
		client = &http.Client{Timeout: DefaultUpdateTimeout}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	resp, err := client.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("update check request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return Release{}, ErrNoRelease
	}
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return Release{}, fmt.Errorf("update check failed: GitHub API returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Release{}, fmt.Errorf("read update check response: %w", err)
	}
	var rel Release
	if err := json.Unmarshal(body, &rel); err != nil {
		return Release{}, fmt.Errorf("decode release JSON: %w", err)
	}
	rel.TagName = strings.TrimSpace(rel.TagName)
	rel.HTMLURL = strings.TrimSpace(rel.HTMLURL)
	if rel.TagName == "" {
		return Release{}, errors.New("release response has an empty tag_name")
	}
	return rel, nil
}

// UpdateChecker checks GitHub for a newer NetMode release.
type UpdateChecker struct {
	Endpoint       string
	CurrentVersion string
	Timeout        time.Duration
	Client         *http.Client
}

// NewUpdateChecker returns a checker configured for NetMode's GitHub releases.
func NewUpdateChecker(currentVersion string) *UpdateChecker {
	if strings.TrimSpace(currentVersion) == "" {
		currentVersion = Version
	}
	return &UpdateChecker{
		Endpoint:       DefaultReleaseAPIURL,
		CurrentVersion: currentVersion,
		Timeout:        DefaultUpdateTimeout,
	}
}

// Check fetches the latest release and reports whether it is newer than the
// current version. A repository without any published release returns
// ErrNoRelease.
func (c *UpdateChecker) Check(ctx context.Context) (UpdateInfo, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultUpdateTimeout
	}
	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	info := UpdateInfo{CurrentVersion: c.CurrentVersion}
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	rel, err := FetchLatestRelease(checkCtx, c.Endpoint, "NetMode/"+c.CurrentVersion, client)
	if err != nil {
		return info, err
	}
	info.LatestVersion = rel.TagName
	info.ReleaseURL = rel.HTMLURL
	info.UpdateAvailable = CompareVersions(rel.TagName, c.CurrentVersion) > 0
	return info, nil
}

// CheckForUpdate checks GitHub for the latest NetMode release using the
// default checker configuration. It is the shared entry point used by the CLI.
func CheckForUpdate(ctx context.Context, currentVersion string) (UpdateInfo, error) {
	return NewUpdateChecker(currentVersion).Check(ctx)
}

// AllowedReleaseURLPrefix is the only URL prefix NetMode will ever present as
// a download link or open in a browser. The CLI update prompt and the WPF
// desktop app's own update service enforce the same prefix.
const AllowedReleaseURLPrefix = "https://github.com/ohseobin/delistnet/"

// DefaultReleasesURL is the human-facing releases page.
const DefaultReleasesURL = "https://github.com/ohseobin/delistnet/releases"

// DefaultRepoURL is the project's GitHub repository page.
const DefaultRepoURL = "https://github.com/ohseobin/delistnet"

// IsAllowedReleaseURL reports whether raw is an HTTPS URL under NetMode's
// GitHub release area. Only such URLs may be opened in the default browser.
func IsAllowedReleaseURL(raw string) bool {
	if !strings.HasPrefix(raw, AllowedReleaseURLPrefix) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") || u.User != nil {
		return false
	}
	if !strings.HasPrefix(u.Path, "/ohseobin/delistnet/") {
		return false
	}
	// Reject path traversal so a crafted URL cannot escape the release area
	// after browser normalization.
	if strings.Contains(u.Path, "..") {
		return false
	}
	return true
}
