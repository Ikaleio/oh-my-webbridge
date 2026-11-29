package main

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/oh-my-webbridge/oh-my-webbridge/internal/bridge"
	"github.com/oh-my-webbridge/oh-my-webbridge/internal/config"
)

// connection prints the extension endpoint, the token and the channel keys
// as JSON on stdout, and one line per key and connection on stderr. The
// daemon key and the extension key fingerprints match the ones in the
// extension settings. Connections are listed when the daemon is running.
func connection(c config.Config, stdout, stderr io.Writer) error {
	keys, err := bridge.LoadChannel(c.Dir)
	if err != nil {
		return err
	}
	daemonKey := bridge.Fingerprint(keys.Public())
	enrolled := keys.Fingerprints()
	type live struct {
		Browser      string `json:"browser"`
		Channel      string `json:"channel"`
		Encrypted    bool   `json:"encrypted"`
		ExtensionKey string `json:"extension_key,omitempty"`
	}
	connections := []live{}
	if res, err := clientRequest(c, "GET", "/status", nil); err == nil {
		var report struct {
			Browsers []bridge.BrowserStatus `json:"browsers"`
		}
		if decode(res, &report) == nil {
			for _, b := range report.Browsers {
				if b.Connected {
					connections = append(connections, live{b.Browser, b.Channel, b.Channel == bridge.ChannelSubprotocol, b.ExtensionKey})
				}
			}
		}
	}
	if err = json.NewEncoder(stdout).Encode(map[string]any{
		"endpoint": "ws://" + c.Address + "/extension",
		"token":    c.Token,
		"protocol": bridge.Protocol,
		"channel": map[string]any{
			"suite":          bridge.ChannelSuite,
			"version":        bridge.ChannelVersion,
			"daemon_key":     daemonKey,
			"extension_keys": enrolled,
			"connections":    connections,
		},
	}); err != nil {
		return err
	}
	fmt.Fprintln(stderr, "daemon key:", daemonKey)
	for _, browser := range []string{bridge.Chrome, bridge.Firefox} {
		for _, key := range enrolled[browser] {
			fmt.Fprintf(stderr, "%s extension key: %s\n", browser, key)
		}
	}
	for _, l := range connections {
		if l.Encrypted {
			fmt.Fprintf(stderr, "%s: encrypted (%s), extension key %s\n", l.Browser, l.Channel, l.ExtensionKey)
		} else {
			fmt.Fprintf(stderr, "%s: not encrypted (%s); update the extension, or pair it again with omw pair\n", l.Browser, l.Channel)
		}
	}
	return nil
}
