package update

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// pagedReleases serves the release list in pages like the GitHub API.
// pages[i] holds the tags of page i+1; every tag in breaking has breaking
// changes.
func pagedReleases(t *testing.T, pages func(page int) []string, breaking string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("per_page") != "100" {
			t.Errorf("per_page %q", r.URL.Query().Get("per_page"))
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		var list []map[string]any
		for _, tag := range pages(page) {
			body := ""
			if tag == breaking {
				body = `<!-- omw-release: {"breaking":true,"security":false} -->`
			}
			list = append(list, map[string]any{"tag_name": tag, "body": body, "html_url": "https://example.test/" + tag})
		}
		json.NewEncoder(w).Encode(list)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestFetchReadsPagesUntilTheRunningRelease(t *testing.T) {
	requested := 0
	server := pagedReleases(t, func(page int) []string {
		requested = max(requested, page)
		switch page {
		case 1:
			tags := make([]string, 100)
			for i := range tags {
				tags[i] = fmt.Sprintf("v1.0.%d", 100-i)
			}
			return tags
		case 2:
			return []string{"v0.4.0", "v0.3.2", "v0.3.1"}
		}
		t.Errorf("requested page %d", page)
		return nil
	}, "v0.4.0")
	releases, err := Fetch(context.Background(), http.DefaultClient, server.URL+"/releases", "0.3.2")
	if err != nil || len(releases) != 103 || requested != 2 {
		t.Fatalf("%d releases over %d pages, %v", len(releases), requested, err)
	}
	// The breaking release on the second page holds back the newest one.
	if plan := Choose("0.3.2", releases); plan.Target.Version != "1.0.100" || !plan.Breaking {
		t.Fatalf("plan %+v", plan)
	}
}

func TestFetchRefusesAnIncompleteReleaseList(t *testing.T) {
	server := pagedReleases(t, func(page int) []string {
		tags := make([]string, 100)
		for i := range tags {
			tags[i] = fmt.Sprintf("v%d.0.%d", 100-page, 100-i)
		}
		return tags
	}, "")
	_, err := Fetch(context.Background(), http.DefaultClient, server.URL+"/releases", "0.3.2")
	if err == nil || !strings.Contains(err.Error(), "more than 1000 releases after 0.3.2") {
		t.Fatalf("incomplete list: %v", err)
	}
}
