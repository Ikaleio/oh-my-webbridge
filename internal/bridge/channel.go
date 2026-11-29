package bridge

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// The extension connection is encrypted under the WebSocket subprotocol
// omw.v2. Pairing exchanges static X25519 keys: the extension sends its
// public key with the pairing code (or to POST /enroll with the token) and
// receives the daemon's. Each connection then runs one handshake:
//
//	extension -> daemon  {"type":"handshake","version":1,"key":E_x,"static":S_x,"nonce":N_x}
//	daemon -> extension  {"type":"handshake","version":1,"key":E_d,"nonce":N_d}
//
// Both sides compute the four X25519 results of the Noise KK pattern (ee, es,
// se, ss) and derive two AES-256-GCM keys with HKDF-SHA256, salted with the
// token and bound to a hash of the whole handshake. Every later frame is a
// binary message: an 8-byte big-endian sequence number, then the sealed JSON
// frame. The nonce is a direction prefix and the sequence number, and each
// side accepts only the next sequence number, so a replayed, dropped,
// reordered or reflected frame closes the connection. Ephemeral keys make
// every connection's keys new, so frames of one connection fail on another.
const (
	ChannelSubprotocol = "omw.v2"
	legacySubprotocol  = "omw.v1"
	// ChannelVersion is the handshake version in the frames above.
	ChannelVersion = 1
	// ChannelSuite names the handshake and frame protocol for omw connection.
	ChannelSuite = "omw.v2: X25519 Noise KK handshake (ee, es, se, ss), HKDF-SHA256 with the token as salt, AES-256-GCM, per-direction sequence numbers"
	channelFile  = "channel.json"
	channelLabel = "omw-channel-1"
	// maxPeerKeys bounds the extension keys kept per browser, one per paired
	// browser profile; enrolling another drops the oldest.
	maxPeerKeys = 8
	// maxFrames bounds the frames sealed under one key; the connection closes
	// before the counter could repeat a nonce, and the next one has new keys.
	maxFrames = 1 << 32
	// frameOverhead is the sequence number and the GCM tag.
	frameOverhead = 8 + 16
)

var b64 = base64.RawURLEncoding

// ChannelKeys holds the daemon's static key and the extension keys enrolled
// for each browser, saved in channel.json in the configuration directory.
type ChannelKeys struct {
	mu      sync.Mutex
	path    string
	private *ecdh.PrivateKey
	peers   map[string][]string
}

type channelState struct {
	Private string              `json:"private"`
	Peers   map[string][]string `json:"peers,omitempty"`
}

// LoadChannel reads channel.json in dir and creates the daemon key on first
// use.
func LoadChannel(dir string) (*ChannelKeys, error) {
	k := &ChannelKeys{path: filepath.Join(dir, channelFile), peers: map[string][]string{}}
	data, err := os.ReadFile(k.path)
	if errors.Is(err, os.ErrNotExist) {
		if k.private, err = ecdh.X25519().GenerateKey(rand.Reader); err != nil {
			return nil, err
		}
		return k, k.save()
	}
	if err != nil {
		return nil, err
	}
	var state channelState
	if err = json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("read %s: %w", k.path, err)
	}
	raw, err := b64.DecodeString(state.Private)
	if err != nil {
		return nil, fmt.Errorf("read %s: private key: %w", k.path, err)
	}
	if k.private, err = ecdh.X25519().NewPrivateKey(raw); err != nil {
		return nil, fmt.Errorf("read %s: private key: %w", k.path, err)
	}
	for browser, keys := range state.Peers {
		for _, key := range keys {
			if _, err := parsePublic(key); err != nil {
				return nil, fmt.Errorf("read %s: %s key: %w", k.path, browser, err)
			}
		}
		k.peers[browser] = keys
	}
	return k, nil
}

// save writes channel.json; the caller holds k.mu or owns k.
func (k *ChannelKeys) save() error {
	data, err := json.MarshalIndent(channelState{Private: b64.EncodeToString(k.private.Bytes()), Peers: k.peers}, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(k.path), ".channel-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	if _, err = f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), k.path)
}

// Public is the daemon's static public key, base64url without padding.
func (k *ChannelKeys) Public() string { return b64.EncodeToString(k.private.PublicKey().Bytes()) }

// Enroll records the static public key of a browser's extension.
func (k *ChannelKeys) Enroll(browser, key string) error {
	if _, err := parsePublic(key); err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	keys := slices.DeleteFunc(slices.Clone(k.peers[browser]), func(known string) bool { return known == key })
	keys = append(keys, key)
	if len(keys) > maxPeerKeys {
		keys = keys[len(keys)-maxPeerKeys:]
	}
	k.peers[browser] = keys
	return k.save()
}

// enrolled reports whether key is an enrolled key of browser.
func (k *ChannelKeys) enrolled(browser, key string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Contains(k.peers[browser], key)
}

// Fingerprints lists the fingerprints of the enrolled keys per browser.
func (k *ChannelKeys) Fingerprints() map[string][]string {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := map[string][]string{}
	for browser, keys := range k.peers {
		for _, key := range keys {
			out[browser] = append(out[browser], Fingerprint(key))
		}
	}
	return out
}

// Fingerprint is the first 16 bytes of the SHA-256 of a public key in groups
// of four hex digits. The extension settings show the same value.
func Fingerprint(key string) string {
	raw, err := b64.DecodeString(key)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	digits := hex.EncodeToString(sum[:16])
	groups := make([]string, 0, 8)
	for i := 0; i < len(digits); i += 4 {
		groups = append(groups, digits[i:i+4])
	}
	return strings.Join(groups, " ")
}

func parsePublic(key string) (*ecdh.PublicKey, error) {
	raw, err := b64.DecodeString(key)
	if err != nil {
		return nil, errors.New("the key must be base64url without padding")
	}
	public, err := ecdh.X25519().NewPublicKey(raw)
	if err != nil {
		return nil, errors.New("the key must be an X25519 public key")
	}
	return public, nil
}

// handshake is the first frame in each direction, sent as JSON text.
type handshake struct {
	Type    string `json:"type"`
	Version int    `json:"version"`
	Key     string `json:"key"`
	Static  string `json:"static,omitempty"`
	Nonce   string `json:"nonce"`
	// Enroll asks the daemon to record a new extension key. The daemon then
	// sends its static key in Static, and records the extension key once the
	// first sealed frame opens, which proves that the extension holds the
	// token. An extension paired by token alone enrolls this way.
	Enroll bool `json:"enroll,omitempty"`
	// Reason explains a refused handshake before the daemon closes.
	Reason string `json:"reason,omitempty"`
}

// sealer seals and opens the frames of one connection. seal runs at the
// connection's write turn and open in its read loop, so each counter has one
// user.
type sealer struct {
	send, recv       cipher.AEAD
	sendDir, recvDir uint32
	sendSeq, recvSeq uint64
	// Peer is the fingerprint of the extension's static key.
	peer string
	// enroll holds the extension's static key until the first frame from
	// the extension opens and the daemon records the key.
	enroll string
}

const (
	toDaemon    uint32 = 1
	toExtension uint32 = 2
)

func (s *sealer) nonce(dir uint32, seq uint64) []byte {
	nonce := make([]byte, 12)
	binary.BigEndian.PutUint32(nonce, dir)
	binary.BigEndian.PutUint64(nonce[4:], seq)
	return nonce
}

func (s *sealer) seal(plain []byte) ([]byte, error) {
	if s.sendSeq >= maxFrames {
		return nil, errors.New("the connection sealed its last frame; reconnect for new keys")
	}
	frame := make([]byte, 8, 8+len(plain)+16)
	binary.BigEndian.PutUint64(frame, s.sendSeq)
	frame = s.send.Seal(frame, s.nonce(s.sendDir, s.sendSeq), plain, []byte(channelLabel))
	s.sendSeq++
	return frame, nil
}

func (s *sealer) open(frame []byte) ([]byte, error) {
	if len(frame) < frameOverhead {
		return nil, errors.New("short frame")
	}
	if seq := binary.BigEndian.Uint64(frame); seq != s.recvSeq {
		return nil, fmt.Errorf("frame %d out of sequence; expected %d", seq, s.recvSeq)
	}
	plain, err := s.recv.Open(nil, s.nonce(s.recvDir, s.recvSeq), frame[8:], []byte(channelLabel))
	if err != nil {
		return nil, errors.New("frame authentication failed")
	}
	s.recvSeq++
	return plain, nil
}

// deriveSealer derives the keys of one connection. Both sides pass the same
// four X25519 results and handshake values.
func deriveSealer(token, browser string, dh [4][]byte, client, server handshake, serverStatic string, extension bool) (*sealer, error) {
	transcript := sha256.New()
	for _, part := range []string{channelLabel, browser, client.Key, client.Static, client.Nonce, server.Key, server.Nonce, serverStatic} {
		var size [4]byte
		binary.BigEndian.PutUint32(size[:], uint32(len(part)))
		transcript.Write(size[:])
		transcript.Write([]byte(part))
	}
	ikm := slices.Concat(dh[0], dh[1], dh[2], dh[3])
	okm, err := hkdf.Key(sha256.New, ikm, []byte(token), channelLabel+" keys "+hex.EncodeToString(transcript.Sum(nil)), 64)
	if err != nil {
		return nil, err
	}
	toD, err := gcm(okm[:32])
	if err != nil {
		return nil, err
	}
	toX, err := gcm(okm[32:])
	if err != nil {
		return nil, err
	}
	s := &sealer{send: toX, recv: toD, sendDir: toExtension, recvDir: toDaemon, peer: Fingerprint(client.Static)}
	if extension {
		s.send, s.recv, s.sendDir, s.recvDir = toD, toX, toDaemon, toExtension
	}
	return s, nil
}

func gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// agree computes the X25519 results of the Noise KK pattern in the order
// ee, es, se, ss; a low-order public key fails.
func agree(private [4]*ecdh.PrivateKey, public [4]*ecdh.PublicKey) ([4][]byte, error) {
	var out [4][]byte
	for i := range private {
		secret, err := private[i].ECDH(public[i])
		if err != nil {
			return out, errors.New("key agreement failed: low-order public key")
		}
		out[i] = secret
	}
	return out, nil
}

func randomNonce() string {
	nonce := make([]byte, 16)
	rand.Read(nonce)
	return b64.EncodeToString(nonce)
}

// acceptChannel answers the extension's handshake on an omw.v2 connection
// and returns the connection's sealer. A refused handshake gets a reason
// frame before the caller closes the connection.
func acceptChannel(ctx context.Context, c *websocket.Conn, keys *ChannelKeys, token, browser string) (*sealer, error) {
	kind, data, err := c.Read(ctx)
	if err != nil {
		return nil, err
	}
	var client handshake
	if kind != websocket.MessageText || json.Unmarshal(data, &client) != nil || client.Type != "handshake" {
		return nil, errors.New("invalid handshake")
	}
	refuse := func(reason string) error {
		reply, _ := json.Marshal(handshake{Type: "handshake", Version: ChannelVersion, Reason: reason})
		_ = c.Write(ctx, websocket.MessageText, reply)
		return errors.New(reason)
	}
	if client.Version != ChannelVersion {
		return nil, refuse(fmt.Sprintf("channel version %d is not supported; the daemon supports %d", client.Version, ChannelVersion))
	}
	clientEph, err := parsePublic(client.Key)
	if err != nil {
		return nil, refuse("invalid ephemeral key: " + err.Error())
	}
	clientStatic, err := parsePublic(client.Static)
	if err != nil {
		return nil, refuse("invalid extension key: " + err.Error())
	}
	if nonce, err := b64.DecodeString(client.Nonce); err != nil || len(nonce) != 16 {
		return nil, refuse("invalid handshake nonce")
	}
	known := keys.enrolled(browser, client.Static)
	if !known && !client.Enroll {
		return nil, refuse("unpaired key: the daemon has no record of this extension key; pair again with omw pair")
	}
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	results, err := agree([4]*ecdh.PrivateKey{eph, keys.private, eph, keys.private}, [4]*ecdh.PublicKey{clientEph, clientEph, clientStatic, clientStatic})
	if err != nil {
		return nil, refuse(err.Error())
	}
	server := handshake{Type: "handshake", Version: ChannelVersion, Key: b64.EncodeToString(eph.PublicKey().Bytes()), Nonce: randomNonce()}
	if client.Enroll {
		server.Static = keys.Public()
	}
	reply, err := json.Marshal(server)
	if err != nil {
		return nil, err
	}
	if err = c.Write(ctx, websocket.MessageText, reply); err != nil {
		return nil, err
	}
	seal, err := deriveSealer(token, browser, results, client, server, keys.Public(), false)
	if err == nil && !known {
		seal.enroll = client.Static
	}
	return seal, err
}

// dialChannel runs the extension side of the handshake on c. Tests use it as
// the extension; the extensions implement the same steps in channel.ts. An
// empty daemonKey enrolls static and takes the daemon key from the reply.
func dialChannel(ctx context.Context, c *websocket.Conn, static *ecdh.PrivateKey, daemonKey, token, browser string) (*sealer, error) {
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	client := handshake{Type: "handshake", Version: ChannelVersion, Key: b64.EncodeToString(eph.PublicKey().Bytes()), Static: b64.EncodeToString(static.PublicKey().Bytes()), Nonce: randomNonce(), Enroll: daemonKey == ""}
	data, err := json.Marshal(client)
	if err != nil {
		return nil, err
	}
	if err = c.Write(ctx, websocket.MessageText, data); err != nil {
		return nil, err
	}
	_, data, err = c.Read(ctx)
	if err != nil {
		return nil, err
	}
	var server handshake
	if err = json.Unmarshal(data, &server); err != nil {
		return nil, err
	}
	if server.Reason != "" {
		return nil, errors.New(server.Reason)
	}
	if daemonKey == "" {
		daemonKey = server.Static
	}
	serverEph, err := parsePublic(server.Key)
	if err != nil {
		return nil, err
	}
	serverStatic, err := parsePublic(daemonKey)
	if err != nil {
		return nil, err
	}
	results, err := agree([4]*ecdh.PrivateKey{eph, eph, static, static}, [4]*ecdh.PublicKey{serverEph, serverStatic, serverEph, serverStatic})
	if err != nil {
		return nil, err
	}
	return deriveSealer(token, browser, results, client, server, daemonKey, true)
}

// handshakeTimeout bounds the handshake and the hello that follows it.
const handshakeTimeout = 5 * time.Second
