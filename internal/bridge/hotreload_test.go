package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/oh-my-webbridge/oh-my-webbridge/internal/config"
)

func TestHubAdblockGateAndFiltersPush(t *testing.T) {
	s := New(config.Config{Token: strings.Repeat("a", 64), Dir: t.TempDir()})
	adblockNotified := make(chan bool, 4)
	s.Hub.OnAdblock = func(enabled bool) { adblockNotified <- enabled }

	httpServer := httptest.NewServer(s.Handler())
	t.Cleanup(httpServer.Close)
	t.Cleanup(s.Hub.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(httpServer.URL, "http")+"/extension", &websocket.DialOptions{
		HTTPHeader:   http.Header{"Origin": []string{"chrome-extension://" + strings.Repeat("a", 32)}},
		Subprotocols: []string{"omw.v1", "omw-token." + s.Config.Token},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()

	disabled := false
	if err := wsjson.Write(ctx, c, Packet{Type: "hello", Protocol: Protocol, Adblock: &disabled}); err != nil {
		t.Fatal(err)
	}
	var hello Packet
	if err := wsjson.Read(ctx, c, &hello); err != nil {
		t.Fatal(err)
	}
	for !s.Hub.Connected() {
		time.Sleep(time.Millisecond)
	}

	incoming := make(chan Packet, 8)
	go func() {
		for {
			var pkt Packet
			if err := wsjson.Read(ctx, c, &pkt); err != nil {
				return
			}
			incoming <- pkt
		}
	}()

	payload := []byte("new-filters-binary")
	sum := sha256.Sum256(payload)
	wantSHA := hex.EncodeToString(sum[:])

	// With adblock disabled, SetFilters caches internally without pushing to the extension.
	s.Hub.SetFilters(wantSHA, payload)
	select {
	case unexpected := <-incoming:
		t.Fatalf("unexpected push while adblock disabled: %+v", unexpected)
	case <-time.After(80 * time.Millisecond):
	}

	// Enabling adblock from the extension triggers OnAdblock and pushes a notification frame.
	enabled := true
	if err := wsjson.Write(ctx, c, Packet{Type: "adblock_setting", Adblock: &enabled}); err != nil {
		t.Fatal(err)
	}
	if got := <-adblockNotified; !got {
		t.Fatal("expected OnAdblock(true)")
	}
	var pushed Packet
	select {
	case pushed = <-incoming:
	case <-ctx.Done():
		t.Fatal("timed out waiting for filters notification")
	}
	if pushed.Type != "filters" || pushed.FiltersSHA256 != wantSHA {
		t.Fatalf("unexpected packet: %+v", pushed)
	}

	// Unauthenticated request to /filters/payload is rejected.
	unauthReq, _ := http.NewRequest("GET", httpServer.URL+"/filters/payload", nil)
	unauthRes, err := httpServer.Client().Do(unauthReq)
	if err != nil {
		t.Fatal(err)
	}
	unauthRes.Body.Close()
	if unauthRes.StatusCode != 401 {
		t.Fatalf("unauthenticated /filters/payload status = %d, want 401", unauthRes.StatusCode)
	}

	// Authenticated extension request downloads the exact payload and checksum header.
	authReq, _ := http.NewRequest("GET", httpServer.URL+"/filters/payload", nil)
	authReq.Header.Set("Authorization", "Bearer "+s.Config.Token)
	authReq.Header.Set("Origin", "chrome-extension://"+strings.Repeat("a", 32))
	authRes, err := httpServer.Client().Do(authReq)
	if err != nil {
		t.Fatal(err)
	}
	defer authRes.Body.Close()
	if authRes.StatusCode != 200 || authRes.Header.Get("X-Checksum-Sha256") != wantSHA {
		t.Fatalf("payload response status=%d checksum=%s", authRes.StatusCode, authRes.Header.Get("X-Checksum-Sha256"))
	}
	gotBytes, err := io.ReadAll(authRes.Body)
	if err != nil || string(gotBytes) != string(payload) {
		t.Fatalf("payload mismatch: %v %q", err, gotBytes)
	}

	if err := wsjson.Write(ctx, c, Packet{Type: "filters_ack", FiltersSHA256: wantSHA}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		browsers := s.Hub.Browsers()
		if len(browsers) == 1 && browsers[0].FiltersSHA256 == wantSHA {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("FiltersSHA256 was not updated in Browsers(): %+v", s.Hub.Browsers())
}
