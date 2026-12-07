package main

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oh-my-webbridge/oh-my-webbridge/internal/config"
)

func TestPrintResponseKeepsStdoutAndReportsFaultCode(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   string
	}{
		{502, `{"error":{"code":"tab_missing","message":"private detail"}}`, "HTTP 502 (tab_missing)"},
		{502, `{"error":{"code":"evaluation_failed","message":"private detail"}}`, "HTTP 502 (evaluation_failed)"},
		{502, `{"error":{"code":"evaluation_failed","message":"` + strings.Repeat("x", 8192) + `"}}`, "HTTP 502 (evaluation_failed)"},
		{502, `{"error":{"code":"unsafe\ncode"}}`, "HTTP 502"},
		{401, "unauthorized\n", "HTTP 401"},
		{502, strings.Repeat("x", 8192), "HTTP 502"},
		{200, `{"result":{}}`, ""},
	} {
		var out strings.Builder
		response := &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}
		err := printResponse(&out, response)
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || err.Error() != tc.want) {
			t.Errorf("HTTP %d: got %v, want %q", tc.status, err, tc.want)
		}
		if out.String() != tc.body {
			t.Errorf("HTTP %d: response body changed", tc.status)
		}
	}
}

func TestPrintResponseWithWarningsWritesWarningsBeforeBody(t *testing.T) {
	body := `{"id":"1","result":{"warnings":["unknown arg(s) for snapshot: interactiveOnly (supported: tabId, tab, interactive, compact, maxDepth, maxLines, maxChars, selector)"],"tree":"` + strings.Repeat("a", 80*1024) + `"}}`
	var out, warnOut strings.Builder
	response := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}
	if err := printResponseWithWarnings(&out, &warnOut, response); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warnOut.String(), "omw: warning: unknown arg(s) for snapshot: interactiveOnly") {
		t.Fatalf("warnings stderr = %q", warnOut.String())
	}
	if out.String() != body {
		t.Fatalf("stdout body changed (len %d vs %d)", out.Len(), len(body))
	}

	var cleanOut, cleanWarn strings.Builder
	cleanBody := `{"id":"2","result":{"tree":"\"warnings\":[\"ignored\"]"}}`
	cleanResp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(cleanBody))}
	if err := printResponseWithWarnings(&cleanOut, &cleanWarn, cleanResp); err != nil {
		t.Fatal(err)
	}
	if cleanWarn.Len() != 0 {
		t.Fatalf("expected no warning for normal tree text, got %q", cleanWarn.String())
	}
}

func TestParseServe(t *testing.T) {
	options, err := parseServe([]string{"--cdp", "ws://127.0.0.1:9222/devtools/browser/x", "--home", "relative"})
	if err != nil {
		t.Fatal(err)
	}
	if !options.cdpSet || options.cdp != "ws://127.0.0.1:9222/devtools/browser/x" || !filepath.IsAbs(options.home) || filepath.Base(options.home) != "relative" {
		t.Fatalf("options %+v", options)
	}
	if options, err = parseServe(nil); err != nil || options.cdpSet || options.home != "" {
		t.Fatalf("no flags: %+v, %v", options, err)
	}
	for _, args := range [][]string{{"--cdp", ""}, {"--cdp", "http://127.0.0.1:9222"}, {"extra"}, {"--port", "1"}} {
		if _, err := parseServe(args); err == nil {
			t.Errorf("%q: accepted", args)
		}
	}
}

func TestCallCommandFlags(t *testing.T) {
	cmd, err := callCommand([]string{"--timeout-ms", "5000", "repro", "wait", `{"url":"*nomatch*"}`}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Session != "repro" || cmd.Action != "wait" || cmd.TimeoutMS != 5000 || cmd.Browser != "" || string(cmd.Args) != `{"url":"*nomatch*"}` {
		t.Fatalf("timeout flag: %+v", cmd)
	}
	cmd, err = callCommand([]string{"--browser", "firefox", "--timeout-ms=200", "repro", "snapshot"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Browser != "firefox" || cmd.TimeoutMS != 200 || string(cmd.Args) != "{}" {
		t.Fatalf("both flags: %+v", cmd)
	}
	cmd, err = callCommand([]string{"repro", "snapshot"}, nil)
	if err != nil || cmd.TimeoutMS != 0 {
		t.Fatalf("default deadline: %+v %v", cmd, err)
	}
	cmd, err = callCommand([]string{"--", "-task", "click", "-"}, strings.NewReader(`{"selector":"#go"}`))
	if err != nil || cmd.Session != "-task" || string(cmd.Args) != `{"selector":"#go"}` {
		t.Fatalf("session after --: %+v %v", cmd, err)
	}
}

func TestCallCommandRejectsBadArguments(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--timeout-ms", "0", "repro", "wait"}, "--timeout-ms must be 1 to 120000"},
		{[]string{"--timeout-ms", "120001", "repro", "wait"}, "--timeout-ms must be 1 to 120000"},
		{[]string{"--timeout-ms", "soon", "repro", "wait"}, "usage: omw call"},
		{[]string{"--browser", "safari", "repro", "wait"}, "--browser must be chrome or firefox"},
		{[]string{"--browser", "", "repro", "wait"}, "--browser must be chrome or firefox"},
		{[]string{"--retries", "2", "repro", "wait"}, "usage: omw call"},
		{[]string{"repro"}, "usage: omw call"},
		{[]string{"repro", "wait", "[1]"}, "args must be a JSON object"},
	} {
		if _, err := callCommand(tc.args, nil); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: got %v, want %q", tc.args, err, tc.want)
		}
	}
}

// A native CDP endpoint from config.json is checked as --cdp is, before the
// daemon listens.
func TestServeRejectsAnInvalidCDPEndpoint(t *testing.T) {
	done := make(chan error, 1)
	go func() {
		done <- serve(config.Config{Address: config.Address, CDP: "http://127.0.0.1:9222/devtools/browser/x"})
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "requires an explicit ws:// or wss:// browser endpoint") {
			t.Fatalf("serve with an http:// cdp endpoint: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve started with an invalid cdp endpoint")
	}
}
