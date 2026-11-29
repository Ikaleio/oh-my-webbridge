// Package update finds newer releases of the daemon, installs those without
// breaking changes in place and records what it found in update.json, which
// every omw command reads to remind the user of updates it cannot install.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// DefaultURL lists the published releases of the project, newest first.
const DefaultURL = "https://api.github.com/repos/oh-my-webbridge/oh-my-webbridge/releases?per_page=30"

// Release is one published release.
type Release struct {
	Version  string
	Breaking bool
	Security bool
	Notes    string
	Assets   map[string]Asset
}

// Asset is a release file and the SHA-256 digest that GitHub reports for it.
type Asset struct {
	URL    string
	Digest string
}

// Plan is the newest release after the running one. Breaking and Security
// cover every release between them, so a breaking or security release
// followed by an ordinary one still counts.
type Plan struct {
	Current  string
	Target   *Release
	Breaking bool
	Security bool
}

// The release notes start with a marker that the release script writes:
// <!-- omw-release: {"breaking":false,"security":true} -->. Notes without it
// are checked for the headings that group breaking changes and security fixes.
var (
	marker           = regexp.MustCompile(`<!--\s*omw-release:\s*(\{[^<>]*\})\s*-->`)
	breakingHeading  = regexp.MustCompile(`(?m)^#{2,4} Breaking changes\s*$`)
	securityHeading  = regexp.MustCompile(`(?m)^#{2,4} Security fixes\s*$`)
	stableTag        = regexp.MustCompile(`^v(\d+\.\d+\.\d+)$`)
	maxReleaseList   = int64(4 << 20)
	userAgentProduct = "oh-my-webbridge"
)

// Fetch reads the release list at url.
func Fetch(ctx context.Context, client *http.Client, url, current string) ([]Release, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", userAgentProduct+"/"+current)
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("release list: HTTP %d", res.StatusCode)
	}
	var list []struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Body       string `json:"body"`
		Page       string `json:"html_url"`
		Assets     []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxReleaseList)).Decode(&list); err != nil {
		return nil, fmt.Errorf("release list: %w", err)
	}
	var releases []Release
	for _, r := range list {
		match := stableTag.FindStringSubmatch(r.Tag)
		if r.Draft || r.Prerelease || match == nil {
			continue
		}
		release := Release{Version: match[1], Notes: r.Page, Assets: map[string]Asset{}}
		release.Breaking, release.Security = flags(r.Body)
		for _, a := range r.Assets {
			release.Assets[a.Name] = Asset{URL: a.URL, Digest: a.Digest}
		}
		releases = append(releases, release)
	}
	return releases, nil
}

// flags reads whether release notes contain breaking changes or security fixes.
func flags(notes string) (breaking, security bool) {
	if m := marker.FindStringSubmatch(notes); m != nil {
		var declared struct {
			Breaking bool `json:"breaking"`
			Security bool `json:"security"`
		}
		if json.Unmarshal([]byte(m[1]), &declared) == nil {
			return declared.Breaking, declared.Security
		}
	}
	return breakingHeading.MatchString(notes), securityHeading.MatchString(notes)
}

// Choose plans the update from current to the newest release in releases.
func Choose(current string, releases []Release) Plan {
	plan := Plan{Current: current}
	for i := range releases {
		r := &releases[i]
		if Compare(r.Version, current) <= 0 {
			continue
		}
		plan.Breaking = plan.Breaking || r.Breaking
		plan.Security = plan.Security || r.Security
		if plan.Target == nil || Compare(r.Version, plan.Target.Version) > 0 {
			plan.Target = r
		}
	}
	return plan
}

// Compare orders two X.Y.Z versions like strings.Compare. A version that does
// not parse sorts before every release.
func Compare(a, b string) int {
	pa, okA := parse(a)
	pb, okB := parse(b)
	switch {
	case !okA && !okB:
		return 0
	case !okA:
		return -1
	case !okB:
		return 1
	}
	for i := range pa {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func parse(version string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || p != strconv.Itoa(n) {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// client returns an HTTP client for release requests. It honors the proxy
// environment, unlike the loopback client of the CLI.
func client(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, TLSHandshakeTimeout: 15 * time.Second}}
}
