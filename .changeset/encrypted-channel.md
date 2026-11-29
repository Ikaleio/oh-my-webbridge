---
"oh-my-webbridge": minor
---

# Encrypt the extension connection

The connection between the daemon and each browser extension is encrypted. Pairing exchanges X25519 keys, and every connection runs a Noise KK handshake whose keys come from HKDF-SHA256, salted with the token. Frames travel as AES-256-GCM ciphertext with a sequence number per direction, so a replayed, reordered or forged frame closes the connection, and the token no longer crosses the socket.

Extensions paired before this release enroll a key in the encrypted handshake on their next connection, without sending the token; no new pairing is needed. `omw connection` prints the daemon and extension key fingerprints and the encryption of each connection, and the extension settings show the same fingerprints. The daemon keeps its key in `channel.json` in the configuration directory. ([#79](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/79))
