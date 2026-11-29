// The extension side of the encrypted daemon connection (omw.v2) against an
// independent daemon side written with node:crypto from the description in
// internal/bridge/channel.go.
import assert from "node:assert/strict";
import {
  createCipheriv,
  createDecipheriv,
  createHash,
  createPublicKey,
  diffieHellman,
  generateKeyPairSync,
  hkdfSync,
  randomBytes,
} from "node:crypto";
import { test } from "node:test";
import { setImmediate, setTimeout as delay } from "node:timers/promises";
import { build } from "esbuild";
import manifest from "../package.json" with { type: "json" };
import {
  channelSubprotocol,
  fingerprint,
  generateChannelKey,
  startHandshake,
} from "../extension/src/channel.ts";

const label = "omw-channel-1";
const token = "c".repeat(64);
const publicRaw = (key) => key.export({ format: "jwk" }).x;
const publicKey = (raw) =>
  createPublicKey({ key: { kty: "OKP", crv: "X25519", x: raw }, format: "jwk" });

function nonce(dir, seq) {
  const bytes = Buffer.alloc(12);
  bytes.writeUInt32BE(dir, 0);
  bytes.writeBigUInt64BE(BigInt(seq), 4);
  return bytes;
}

// Answers a client handshake the way the daemon does and returns the reply
// and the daemon's frame functions.
function daemonHandshake(daemon, message, browser = "chrome") {
  const client = JSON.parse(message);
  const ephemeral = generateKeyPairSync("x25519");
  const server = {
    type: "handshake",
    version: 1,
    key: publicRaw(ephemeral.publicKey),
    nonce: randomBytes(16).toString("base64url"),
    ...(client.enroll ? { static: publicRaw(daemon.publicKey) } : {}),
  };
  const clientEphemeral = publicKey(client.key);
  const clientStatic = publicKey(client.static);
  const dh = (privateKey, key) => diffieHellman({ privateKey, publicKey: key });
  const ikm = Buffer.concat([
    dh(ephemeral.privateKey, clientEphemeral),
    dh(daemon.privateKey, clientEphemeral),
    dh(ephemeral.privateKey, clientStatic),
    dh(daemon.privateKey, clientStatic),
  ]);
  const transcript = createHash("sha256");
  for (const part of [
    label,
    browser,
    client.key,
    client.static,
    client.nonce,
    server.key,
    server.nonce,
    publicRaw(daemon.publicKey),
  ]) {
    const size = Buffer.alloc(4);
    size.writeUInt32BE(Buffer.byteLength(part));
    transcript.update(size).update(part);
  }
  const okm = Buffer.from(
    hkdfSync("sha256", ikm, token, `${label} keys ${transcript.digest("hex")}`, 64),
  );
  let sendSeq = 0;
  let recvSeq = 0;
  return {
    client,
    reply: JSON.stringify(server),
    seal(plain, seq = sendSeq++) {
      const cipher = createCipheriv("aes-256-gcm", okm.subarray(32), nonce(2, seq));
      cipher.setAAD(Buffer.from(label));
      const sealed = Buffer.concat([cipher.update(plain), cipher.final(), cipher.getAuthTag()]);
      const frame = Buffer.alloc(8 + sealed.length);
      frame.writeBigUInt64BE(BigInt(seq));
      sealed.copy(frame, 8);
      return frame.buffer.slice(frame.byteOffset, frame.byteOffset + frame.length);
    },
    open(frame) {
      const bytes = Buffer.from(frame);
      assert.equal(Number(bytes.readBigUInt64BE(0)), recvSeq, "frame sequence");
      const decipher = createDecipheriv("aes-256-gcm", okm.subarray(0, 32), nonce(1, recvSeq++));
      decipher.setAAD(Buffer.from(label));
      decipher.setAuthTag(bytes.subarray(bytes.length - 16));
      return Buffer.concat([
        decipher.update(bytes.subarray(8, bytes.length - 16)),
        decipher.final(),
      ]).toString();
    },
  };
}

async function pairedKeys() {
  const daemon = generateKeyPairSync("x25519");
  const keys = { ...(await generateChannelKey()), daemonKey: publicRaw(daemon.publicKey) };
  return { daemon, keys };
}

test("the extension and the daemon derive the same keys and refuse replayed or forged frames", async () => {
  const { daemon, keys } = await pairedKeys();
  const started = await startHandshake(keys);
  const peer = daemonHandshake(daemon, started.message);
  assert.equal(peer.client.static, keys.publicKey);
  assert.equal(JSON.stringify(started.message).includes(token), false);
  const { sealer, daemonKey } = await started.finish(peer.reply, token, "chrome");
  assert.equal(daemonKey, keys.daemonKey);
  assert.equal(JSON.parse(started.message).enroll, undefined);
  const hello = await sealer.seal('{"type":"hello"}');
  assert.equal(peer.open(hello), '{"type":"hello"}');
  assert.equal(peer.open(await sealer.seal("é ✓")), "é ✓");
  assert.equal(
    await sealer.open(peer.seal('{"type":"hello","protocol":1}')),
    '{"type":"hello","protocol":1}',
  );
  // A replayed frame, a skipped number, a forged byte and a reflected frame
  // all fail.
  const replayed = peer.seal("first", 0);
  await assert.rejects(sealer.open(replayed), /frame 0 out of sequence; expected 1/u);
  await assert.rejects(sealer.open(peer.seal("later", 5)), /frame 5 out of sequence; expected 1/u);
  const forged = new Uint8Array(peer.seal("forged", 1));
  forged[forged.length - 1] ^= 1;
  await assert.rejects(sealer.open(forged.buffer), /frame authentication failed/u);
  const reflected = await sealer.seal("reflected");
  const renumbered = new Uint8Array(reflected);
  new DataView(renumbered.buffer).setUint32(4, 2);
  await assert.rejects(sealer.open(renumbered.buffer), /frame authentication failed/u);
});

test("a wrong token, a wrong browser or another daemon key fails the first frame", async () => {
  const { daemon, keys } = await pairedKeys();
  for (const [name, tokenUsed, browser, daemonKey] of [
    ["token", "d".repeat(64), "chrome", keys.daemonKey],
    ["browser", token, "firefox", keys.daemonKey],
    ["daemon key", token, "chrome", publicRaw(generateKeyPairSync("x25519").publicKey)],
  ]) {
    const started = await startHandshake({ ...keys, daemonKey });
    const peer = daemonHandshake(daemon, started.message);
    const { sealer } = await started.finish(peer.reply, tokenUsed, browser);
    const frame = await sealer.seal("hello");
    assert.throws(() => peer.open(frame), /unable to authenticate|Unsupported state/u, name);
  }
  const started = await startHandshake(keys);
  await assert.rejects(
    started.finish(
      JSON.stringify({ type: "handshake", version: 1, reason: "unpaired key: pair again" }),
      token,
      "chrome",
    ),
    /unpaired key/u,
  );
});

test("an enrolling extension takes the daemon key from the handshake", async () => {
  const daemon = generateKeyPairSync("x25519");
  const key = await generateChannelKey();
  const started = await startHandshake(key);
  const peer = daemonHandshake(daemon, started.message);
  assert.equal(peer.client.enroll, true);
  assert.equal(peer.client.static, key.publicKey);
  const { sealer, daemonKey } = await started.finish(peer.reply, token, "chrome");
  assert.equal(daemonKey, publicRaw(daemon.publicKey));
  assert.equal(peer.open(await sealer.seal("hello")), "hello");
  // A reply without the daemon key does not complete the enrollment.
  const again = await startHandshake(key);
  const plain = JSON.parse(daemonHandshake(daemon, again.message).reply);
  delete plain.static;
  await assert.rejects(
    again.finish(JSON.stringify(plain), token, "chrome"),
    /invalid daemon handshake/u,
  );
});

test("fingerprints match the daemon's format", async () => {
  assert.equal(await fingerprint("A".repeat(43)), "6668 7aad f862 bd77 6c8f c18b 8e9f 8e20");
});

// Starts the Chrome worker with keys saved and a daemon connection whose
// other end is daemonHandshake.
// fetch answers the daemon's /ping; the default is a daemon without it.
async function worker(t, name, local, fetch = async () => new Response(null, { status: 404 })) {
  const noopEvent = () => ({ addListener() {} });
  const sockets = [];
  const writes = [];
  let changed;
  const originalChrome = globalThis.chrome;
  const originalSocket = globalThis.WebSocket;
  const originalFetch = globalThis.fetch;
  globalThis.fetch = fetch;
  let session = {};
  globalThis.chrome = {
    storage: {
      local: {
        get: async () => ({ ...local, checkForReleases: false }),
        set: async (value) => {
          writes.push(value);
          Object.assign(local, value);
        },
        remove: async (key) => delete local[key],
      },
      session: {
        get: async () => session,
        set: async (value) => {
          session = { ...session, ...value };
        },
      },
      onChanged: { addListener: (listener) => (changed = listener) },
    },
    action: { setBadgeText: async () => {}, setIcon: async () => {}, setTitle: async () => {} },
    i18n: { getUILanguage: () => "en" },
    debugger: {
      onEvent: noopEvent(),
      onDetach: noopEvent(),
      getTargets: async () => [],
      attach: async () => {},
      detach: async () => {},
      sendCommand: async () => ({}),
    },
    tabs: {
      get: async (id) => ({ id, url: "https://example.test/", status: "complete" }),
      query: async () => [{ id: 5, url: "https://example.test/", title: "Fixture" }],
      onRemoved: noopEvent(),
      onUpdated: noopEvent(),
    },
    tabGroups: { onRemoved: noopEvent() },
    alarms: { onAlarm: noopEvent(), create: async () => {} },
    runtime: { onStartup: noopEvent(), onInstalled: noopEvent() },
  };
  globalThis.WebSocket = class {
    static OPEN = 1;
    static CLOSED = 3;
    readyState = 0;
    bufferedAmount = 0;
    sent = [];
    closes = [];
    constructor(url, protocols) {
      this.protocols = protocols;
      sockets.push(this);
      queueMicrotask(() => {
        this.readyState = 1;
        this.onopen?.();
      });
    }
    send(data) {
      this.sent.push(data);
    }
    close(code, reason) {
      if (this.readyState === 3) return;
      this.closes.push({ code, reason });
      this.readyState = 3;
      this.onclose?.({ code, reason });
    }
  };
  t.after(async () => {
    local.paused = true;
    for (const socket of sockets) socket.close();
    changed?.({ paused: { newValue: true } }, "local");
    await delay(650);
    globalThis.chrome = originalChrome;
    globalThis.WebSocket = originalSocket;
    globalThis.fetch = originalFetch;
  });
  const result = await build({
    entryPoints: ["extension/src/worker.ts"],
    bundle: true,
    format: "esm",
    platform: "browser",
    write: false,
  });
  await import(
    `data:text/javascript;base64,${Buffer.from(result.outputFiles[0].text).toString("base64")}#${name}`
  );
  return { sockets, writes, session: () => session };
}

async function until(fn, label) {
  for (let i = 0; i < 400; i++) {
    const value = await fn();
    if (value) return value;
    await delay(5);
  }
  throw new Error(`timed out: ${label}`);
}

test("a paired extension connects encrypted and keeps the token off the socket", async (t) => {
  const { daemon, keys } = await pairedKeys();
  const { sockets, session } = await worker(t, "encrypted", { token, channel: keys });
  const socket = await until(() => sockets[0]?.sent.length && sockets[0], "handshake");
  assert.deepEqual(socket.protocols, [channelSubprotocol]);
  const peer = daemonHandshake(daemon, socket.sent[0]);
  socket.onmessage({ data: peer.reply });
  await until(() => socket.sent.length > 1, "sealed hello");
  assert.ok(socket.sent[1] instanceof Uint8Array);
  const hello = JSON.parse(peer.open(socket.sent[1]));
  assert.equal(hello.type, "hello");
  assert.equal(hello.extensionVersion, manifest.version);
  socket.onmessage({
    data: peer.seal(
      JSON.stringify({ type: "hello", protocol: 1, daemonVersion: manifest.version }),
    ),
  });
  const connection = await until(
    () => session().connection?.state === "connected" && session().connection,
    "connected",
  );
  assert.deepEqual(connection.channel, {
    encrypted: true,
    extensionKey: await fingerprint(keys.publicKey),
    daemonKey: await fingerprint(keys.daemonKey),
  });
  socket.onmessage({
    data: peer.seal(
      JSON.stringify({
        type: "request",
        id: "r1",
        command: { session: "s", action: "list_targets" },
        deadline: Date.now() + 60000,
      }),
    ),
  });
  await until(() => socket.sent.length > 2, "sealed response");
  const response = JSON.parse(peer.open(socket.sent[2]));
  assert.equal(response.id, "r1");
  assert.ok(Array.isArray(response.result), JSON.stringify(response));
  for (const frame of socket.sent) {
    const text = typeof frame === "string" ? frame : Buffer.from(frame).toString("latin1");
    assert.equal(text.includes(token), false);
  }
  // A replayed daemon frame closes the connection.
  socket.onmessage({ data: peer.seal(JSON.stringify({ type: "pong" }), 0) });
  await until(() => socket.closes.length, "closed");
  assert.deepEqual(socket.closes[0], { code: 4008, reason: "channel failure" });
});

const offering = (channel) => async (url, options) => {
  assert.equal(url, "http://127.0.0.1:17373/ping");
  assert.equal(options.headers, undefined);
  return channel()
    ? Response.json({ name: "oh-my-webbridge", version: manifest.version, protocol: 1, channel: 1 })
    : new Response(null, { status: 404 });
};

const tokenFree = (socket) => {
  assert.equal(socket.protocols.join(" ").includes(token), false);
  for (const frame of socket.sent) {
    const text = typeof frame === "string" ? frame : Buffer.from(frame).toString("latin1");
    assert.equal(text.includes(token), false);
  }
};

test("an extension paired by token alone enrolls a key in the encrypted handshake", async (t) => {
  const daemon = generateKeyPairSync("x25519");
  const { sockets, writes } = await worker(
    t,
    "enroll",
    { token },
    offering(() => true),
  );
  const socket = await until(() => sockets[0]?.sent.length && sockets[0], "handshake");
  assert.deepEqual(socket.protocols, [channelSubprotocol]);
  const peer = daemonHandshake(daemon, socket.sent[0]);
  assert.equal(peer.client.enroll, true);
  socket.onmessage({ data: peer.reply });
  await until(() => socket.sent.length > 1, "sealed hello");
  assert.equal(JSON.parse(peer.open(socket.sent[1])).type, "hello");
  assert.equal(
    writes.some((write) => write.channel),
    false,
    "keys wait for the daemon's hello",
  );
  socket.onmessage({
    data: peer.seal(
      JSON.stringify({ type: "hello", protocol: 1, daemonVersion: manifest.version }),
    ),
  });
  const saved = await until(() => writes.find((write) => write.channel)?.channel, "saved keys");
  assert.equal(saved.publicKey, peer.client.static);
  assert.equal(saved.daemonKey, publicRaw(daemon.publicKey));
  tokenFree(socket);
  // The saved keys pin the next connection.
  socket.close();
  const next = await until(() => sockets[1]?.sent.length && sockets[1], "reconnect");
  assert.deepEqual(next.protocols, [channelSubprotocol]);
  const pinned = JSON.parse(next.sent[0]);
  assert.equal(pinned.enroll, undefined);
  assert.equal(pinned.static, saved.publicKey);
  tokenFree(next);
});

test("an unencrypted connection whose daemon offers encryption reconnects to enroll", async (t) => {
  let offered = false;
  const { sockets } = await worker(
    t,
    "switch",
    { token },
    offering(() => offered),
  );
  const plain = await until(() => sockets[0]?.sent.length && sockets[0], "hello");
  assert.deepEqual(plain.protocols, ["omw.v1", `omw-token.${token}`]);
  offered = true;
  plain.onmessage({
    data: JSON.stringify({
      type: "hello",
      protocol: 1,
      daemonVersion: manifest.version,
      channel: 1,
    }),
  });
  await until(() => plain.closes.length, "switch");
  assert.deepEqual(plain.closes[0], { code: 1000, reason: "switching to an encrypted connection" });
  const encrypted = await until(() => sockets[1]?.sent.length && sockets[1], "reconnect");
  assert.deepEqual(encrypted.protocols, [channelSubprotocol]);
  assert.equal(JSON.parse(encrypted.sent[0]).enroll, true);
  tokenFree(encrypted);
  await setImmediate();
});
