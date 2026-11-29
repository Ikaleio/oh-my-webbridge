package bridge

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/oh-my-webbridge/oh-my-webbridge/internal/config"
)

// channelServer is a daemon with channel keys and an extension key pair
// enrolled for Chrome.
func channelServer(t *testing.T) (*Server, *httptest.Server, *ecdh.PrivateKey) {
	t.Helper()
	s, server := newServer(t, config.Config{})
	keys, err := LoadChannel(s.Config.Dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Channel = keys
	static, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err = keys.Enroll(Chrome, b64.EncodeToString(static.PublicKey().Bytes())); err != nil {
		t.Fatal(err)
	}
	return s, server, static
}

func dialEncrypted(t *testing.T, server *httptest.Server, origin string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	c, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/extension", &websocket.DialOptions{HTTPHeader: header, Subprotocols: []string{ChannelSubprotocol}})
	if err == nil {
		t.Cleanup(func() { c.CloseNow() })
	}
	return c, res, err
}

// encryptedExtension connects as the Chrome extension over omw.v2 and
// exchanges hellos.
func encryptedExtension(t *testing.T, s *Server, server *httptest.Server, static *ecdh.PrivateKey) (*websocket.Conn, *sealer) {
	t.Helper()
	c, _, err := dialEncrypted(t, server, chromeExtension)
	if err != nil {
		t.Fatal(err)
	}
	if c.Subprotocol() != ChannelSubprotocol {
		t.Fatalf("negotiated %q", c.Subprotocol())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	seal, err := dialChannel(ctx, c, static, s.Channel.Public(), s.Config.Token, Chrome)
	if err != nil {
		t.Fatal(err)
	}
	writeSealed(t, c, seal, Packet{Type: "hello", Protocol: Protocol, ExtensionVersion: Version})
	if reply := readSealed(t, c, seal); reply.Type != "hello" || reply.DaemonVersion != Version || reply.Channel != 0 {
		t.Fatalf("hello reply %+v", reply)
	}
	return c, seal
}

func writeSealed(t *testing.T, c *websocket.Conn, seal *sealer, p Packet) []byte {
	t.Helper()
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	frame, err := seal.seal(data)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err = c.Write(ctx, websocket.MessageBinary, frame); err != nil {
		t.Fatal(err)
	}
	return frame
}

func readSealed(t *testing.T, c *websocket.Conn, seal *sealer) Packet {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	data, err := readFrame(ctx, c, seal)
	if err != nil {
		t.Fatal(err)
	}
	var p Packet
	if err = json.Unmarshal(data, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// closedWith reads until the daemon closes c and returns the close reason.
func closedWith(t *testing.T, c *websocket.Conn) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		if _, _, err := c.Read(ctx); err != nil {
			var closed websocket.CloseError
			if !errors.As(err, &closed) || closed.Code != websocket.StatusPolicyViolation {
				t.Fatalf("connection ended with %v", err)
			}
			return closed.Reason
		}
	}
}

func TestEncryptedConnectionCarriesCommands(t *testing.T) {
	s, server, static := channelServer(t)
	c, seal := encryptedExtension(t, s, server, static)
	done := make(chan Reply, 1)
	go func() {
		req, _ := http.NewRequest("POST", server.URL+"/command", strings.NewReader(`{"session":"research","action":"read_page"}`))
		req.Header.Set("Authorization", "Bearer "+s.Config.Token)
		var reply Reply
		if res, err := http.DefaultClient.Do(req); err == nil {
			_ = json.NewDecoder(res.Body).Decode(&reply)
			res.Body.Close()
		}
		done <- reply
	}()
	request := readSealed(t, c, seal)
	if request.Type != "request" || request.Command.Action != "read_page" {
		t.Fatalf("request %+v", request)
	}
	writeSealed(t, c, seal, Packet{Type: "response", ID: request.ID, Result: json.RawMessage(`{"text":"sealed"}`)})
	if reply := <-done; reply.Error != nil || string(reply.Result) != `{"text":"sealed"}` {
		t.Fatalf("reply %+v", reply)
	}
	b := s.Hub.Browsers()[0]
	if b.Channel != ChannelSubprotocol || b.ExtensionKey != Fingerprint(b64.EncodeToString(static.PublicKey().Bytes())) {
		t.Fatalf("status %+v", b)
	}
	// A ping is answered in the channel too.
	writeSealed(t, c, seal, Packet{Type: "ping"})
	if pong := readSealed(t, c, seal); pong.Type != "pong" {
		t.Fatalf("pong %+v", pong)
	}
}

func TestReplayedReorderedAndForgedFramesCloseTheConnection(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		attack       func(c *websocket.Conn, seal *sealer, sent []byte) []byte
	}{
		{"replay", "frame 0 out of sequence; expected 1", func(c *websocket.Conn, seal *sealer, sent []byte) []byte { return sent }},
		{"skip", "frame 2 out of sequence; expected 1", func(c *websocket.Conn, seal *sealer, sent []byte) []byte {
			seal.sendSeq++
			frame, _ := seal.seal([]byte(`{"type":"ping"}`))
			return frame
		}},
		{"tamper", "frame authentication failed", func(c *websocket.Conn, seal *sealer, sent []byte) []byte {
			frame, _ := seal.seal([]byte(`{"type":"ping"}`))
			frame[len(frame)-1] ^= 1
			return frame
		}},
		{"reflect", "frame authentication failed", func(c *websocket.Conn, seal *sealer, sent []byte) []byte {
			// A frame the daemon sealed, sent back with the expected number.
			frame, _ := (&sealer{send: seal.recv, sendDir: toExtension, sendSeq: 1}).seal([]byte(`{"type":"ping"}`))
			return frame
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, server, static := channelServer(t)
			c, _, err := dialEncrypted(t, server, chromeExtension)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			seal, err := dialChannel(ctx, c, static, s.Channel.Public(), s.Config.Token, Chrome)
			if err != nil {
				t.Fatal(err)
			}
			hello := writeSealed(t, c, seal, Packet{Type: "hello", Protocol: Protocol})
			readSealed(t, c, seal)
			if err = c.Write(ctx, websocket.MessageBinary, tc.attack(c, seal, hello)); err != nil {
				t.Fatal(err)
			}
			if reason := closedWith(t, c); reason != tc.reason {
				t.Fatalf("closed with %q, want %q", reason, tc.reason)
			}
		})
	}
}

func TestFramesOfOneConnectionFailOnAnother(t *testing.T) {
	s, server, static := channelServer(t)
	first, seal := encryptedExtension(t, s, server, static)
	captured, err := (&sealer{send: seal.send, sendDir: toDaemon, sendSeq: 1}).seal([]byte(`{"type":"ping"}`))
	if err != nil {
		t.Fatal(err)
	}
	disconnect(t, s, first, Chrome)
	second, _, err := dialEncrypted(t, server, chromeExtension)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err = dialChannel(ctx, second, static, s.Channel.Public(), s.Config.Token, Chrome); err != nil {
		t.Fatal(err)
	}
	// The first frame of the second connection is the captured one.
	captured[7] = 0
	if err = second.Write(ctx, websocket.MessageBinary, captured); err != nil {
		t.Fatal(err)
	}
	if reason := closedWith(t, second); reason != "invalid hello" {
		t.Fatalf("closed with %q", reason)
	}
}

func TestHandshakeRequiresAnEnrolledKeyTheTokenAndAnExtensionOrigin(t *testing.T) {
	s, server, static := channelServer(t)
	stranger, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := dialEncrypted(t, server, chromeExtension)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err = dialChannel(ctx, c, stranger, s.Channel.Public(), s.Config.Token, Chrome); err == nil || !strings.HasPrefix(err.Error(), "unpaired key") {
		t.Fatalf("unenrolled key: %v", err)
	}
	if reason := closedWith(t, c); !strings.HasPrefix(reason, "handshake failed: unpaired key") {
		t.Fatalf("closed with %q", reason)
	}
	if _, res, err := dialEncrypted(t, server, ""); err == nil || res == nil || res.StatusCode != 403 {
		t.Fatalf("upgrade without an extension origin: %v", err)
	}
	// The Chrome key does not open a Firefox connection.
	c, _, err = dialEncrypted(t, server, firefoxExtension)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = dialChannel(ctx, c, static, s.Channel.Public(), s.Config.Token, Firefox); err == nil || !strings.HasPrefix(err.Error(), "unpaired key") {
		t.Fatalf("Chrome key on Firefox: %v", err)
	}
	// A wrong token derives other keys: the hello fails to open.
	c, _, err = dialEncrypted(t, server, chromeExtension)
	if err != nil {
		t.Fatal(err)
	}
	seal, err := dialChannel(ctx, c, static, s.Channel.Public(), strings.Repeat("f", 64), Chrome)
	if err != nil {
		t.Fatal(err)
	}
	writeSealed(t, c, seal, Packet{Type: "hello", Protocol: Protocol})
	if reason := closedWith(t, c); reason != "invalid hello" {
		t.Fatalf("closed with %q", reason)
	}
}

func TestPairingAndEnrollmentExchangeKeys(t *testing.T) {
	s, server := pairingServer(t)
	keys, err := LoadChannel(s.Config.Dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Channel = keys
	var ping map[string]any
	if pairingCall(t, server, "GET", "/ping", "", "", "", &ping); ping["channel"] != float64(ChannelVersion) {
		t.Fatalf("ping %v", ping)
	}
	var started struct {
		Code string `json:"code"`
	}
	pairingCall(t, server, "POST", "/pairing", "", s.Config.Token, "", &started)
	static, _ := ecdh.X25519().GenerateKey(rand.Reader)
	key := b64.EncodeToString(static.PublicKey().Bytes())
	if code := pairingCall(t, server, "POST", "/pair", `{"code":"`+started.Code+`","key":"not a key"}`, "", extensionOrigin, nil); code != 400 {
		t.Fatalf("invalid key: HTTP %d", code)
	}
	var paired map[string]string
	if code := pairingCall(t, server, "POST", "/pair", `{"code":"`+started.Code+`","key":"`+key+`"}`, "", extensionOrigin, &paired); code != 200 {
		t.Fatalf("pair: HTTP %d", code)
	}
	if paired["token"] != s.Config.Token || paired["key"] != keys.Public() || !keys.enrolled(Chrome, key) {
		t.Fatalf("pair reply %v", paired)
	}
	reloaded, err := LoadChannel(s.Config.Dir)
	if err != nil || reloaded.Public() != keys.Public() || !reloaded.enrolled(Chrome, key) {
		t.Fatalf("channel.json did not keep the keys: %v", err)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(filepath.Join(s.Config.Dir, channelFile)); err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("channel.json mode %v, %v", info.Mode(), err)
		}
	}
	// Keys are enrolled by pairing or in the encrypted handshake only.
	if code := pairingCall(t, server, "POST", "/enroll", `{"key":"`+key+`"}`, s.Config.Token, firefoxExtension, nil); code == 200 {
		t.Fatal("an enroll endpoint answered")
	}
	for range maxPeerKeys + 2 {
		extra, _ := ecdh.X25519().GenerateKey(rand.Reader)
		if err := keys.Enroll(Chrome, b64.EncodeToString(extra.PublicKey().Bytes())); err != nil {
			t.Fatal(err)
		}
	}
	if got := keys.Fingerprints()[Chrome]; len(got) != maxPeerKeys || keys.enrolled(Chrome, key) {
		t.Fatalf("kept %d Chrome keys, oldest enrolled %v", len(got), keys.enrolled(Chrome, key))
	}
}

func TestHandshakeEnrollsAKeyOnceTheTokenIsProven(t *testing.T) {
	s, server, _ := channelServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	enroll := func(token string, hello bool) (*ecdh.PrivateKey, *websocket.Conn, *sealer) {
		static, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		c, _, err := dialEncrypted(t, server, firefoxExtension)
		if err != nil {
			t.Fatal(err)
		}
		seal, err := dialChannel(ctx, c, static, "", token, Firefox)
		if err != nil {
			t.Fatal(err)
		}
		if hello {
			writeSealed(t, c, seal, Packet{Type: "hello", Protocol: Protocol, Browser: Firefox})
		}
		return static, c, seal
	}
	key := func(static *ecdh.PrivateKey) string { return b64.EncodeToString(static.PublicKey().Bytes()) }
	// A wrong token fails the hello, and the key stays unknown.
	static, c, _ := enroll(strings.Repeat("f", 64), true)
	if reason := closedWith(t, c); reason != "invalid hello" || s.Channel.enrolled(Firefox, key(static)) {
		t.Fatalf("closed with %q, enrolled %v", reason, s.Channel.enrolled(Firefox, key(static)))
	}
	// A handshake without a hello records nothing.
	static, c, _ = enroll(s.Config.Token, false)
	c.CloseNow()
	time.Sleep(50 * time.Millisecond)
	if s.Channel.enrolled(Firefox, key(static)) {
		t.Fatal("enrolled a key before its hello")
	}
	// The token enrolls the key, and the daemon key in the reply matches.
	static, c, seal := enroll(s.Config.Token, true)
	if reply := readSealed(t, c, seal); reply.Type != "hello" || reply.Channel != 0 {
		t.Fatalf("hello reply %+v", reply)
	}
	if !s.Channel.enrolled(Firefox, key(static)) {
		t.Fatal("the key was not enrolled")
	}
	disconnect(t, s, c, Firefox)
	c, _, err := dialEncrypted(t, server, firefoxExtension)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = dialChannel(ctx, c, static, s.Channel.Public(), s.Config.Token, Firefox); err != nil {
		t.Fatalf("enrolled key: %v", err)
	}
}

func TestUnencryptedHelloOffersTheChannel(t *testing.T) {
	s, server, _ := channelServer(t)
	c, code := dial(t, s, server, chromeExtension)
	if c == nil {
		t.Fatalf("dial: HTTP %d", code)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := wsjson.Write(ctx, c, Packet{Type: "hello", Protocol: Protocol}); err != nil {
		t.Fatal(err)
	}
	var reply Packet
	if err := wsjson.Read(ctx, c, &reply); err != nil || reply.Channel != ChannelVersion {
		t.Fatalf("hello reply %+v, %v", reply, err)
	}
	if b := s.Hub.Browsers()[0]; b.Channel != legacySubprotocol || b.ExtensionKey != "" {
		t.Fatalf("status %+v", b)
	}
}

func TestFingerprintFormat(t *testing.T) {
	// SHA-256 of 32 zero bytes starts with 66687aadf862bd776c8fc18b8e9f8e20.
	if got := Fingerprint(b64.EncodeToString(make([]byte, 32))); got != "6668 7aad f862 bd77 6c8f c18b 8e9f 8e20" {
		t.Fatalf("fingerprint %q", got)
	}
}
