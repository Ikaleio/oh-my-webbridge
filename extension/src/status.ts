// State that the background publishes for the toolbar icon, the popup and the
// app page. The background owns every write; the pages only read it, except
// for the token and preferences in chrome.storage.local.
import { channelVersion, generateChannelKey, validKey, type ChannelKeys } from "./channel.js";
import type { LanguageChoice } from "./i18n.js";

export const daemonOrigin = "http://127.0.0.1:17373";

// unpaired: no token is saved. offline: the daemon does not answer.
// rejected: the daemon answers but refuses this connection, for example a wrong
// token or another profile of the same browser holding the connection.
export type ConnectionState =
  | "unpaired"
  | "paused"
  | "connecting"
  | "offline"
  | "rejected"
  | "connected";
export type PeerVersions = {
  extension: string;
  daemon?: string;
  protocol?: number;
  compatibility: "same-release" | "compatible-skew" | "unknown-release" | "incompatible-protocol";
};
// The encryption of the daemon connection: the key fingerprints of an
// encrypted one, or the reason a handshake failed.
export type ChannelStatus = {
  encrypted: boolean;
  extensionKey?: string;
  daemonKey?: string;
  error?: string;
};
export type Connection = {
  state: ConnectionState;
  since: number;
  versions?: PeerVersions;
  channel?: ChannelStatus;
};

export function peerMessage(versions: PeerVersions) {
  switch (versions.compatibility) {
    case "same-release":
      return "peerSame";
    case "compatible-skew":
      return "peerSkew";
    case "unknown-release":
      return "peerUnknown";
    case "incompatible-protocol":
      if (versions.protocol === undefined) return "peerMatchReleases";
      return versions.protocol > 1 ? "peerUpdateExtension" : "peerUpdateDaemon";
  }
}

// A tab that a session owns or borrowed. `busy` is true while an action runs.
export type Control = { session: string; borrowed: boolean; busy: boolean };
export type Controls = Record<string, Control>;

export type Preferences = { activityLayer: boolean; language: LanguageChoice; adblock: boolean };
export const defaultPreferences: Preferences = {
  activityLayer: true,
  language: "auto",
  adblock: false,
};

export type Settings = {
  token?: string;
  paused?: boolean;
  preferences?: Partial<Preferences>;
  channel?: ChannelKeys;
};

export async function readConnection(): Promise<Connection> {
  const { connection } = (await chrome.storage.session.get("connection")) as {
    connection?: Connection;
  };
  return connection ?? { state: "connecting", since: Date.now() };
}

export async function readControls(): Promise<Controls> {
  const { controls } = (await chrome.storage.session.get("controls")) as { controls?: Controls };
  return controls ?? {};
}

export async function readPreferences(): Promise<Preferences> {
  const { preferences } = (await chrome.storage.local.get("preferences")) as Settings;
  return { ...defaultPreferences, ...preferences };
}

export const validToken = (token: string | undefined): token is string =>
  /^[a-f0-9]{64}$/u.test(token ?? "");

// Whether the daemon answers on its fixed address. Extension pages and the
// background may call it before they have a token.
export async function daemonRunning(signal?: AbortSignal): Promise<boolean> {
  try {
    const response = await fetch(`${daemonOrigin}/ping`, {
      cache: "no-store",
      signal: signal ?? AbortSignal.timeout(2000),
    });
    return response.ok;
  } catch {
    // A refused connection or timeout means no daemon is listening.
    return false;
  }
}

// Whether the daemon on /ping accepts encrypted connections (omw.v2).
export async function daemonOffersChannel(): Promise<boolean> {
  try {
    const response = await fetch(`${daemonOrigin}/ping`, {
      cache: "no-store",
      redirect: "error",
      signal: AbortSignal.timeout(2000),
    });
    if (!response.ok) return false;
    const status = (await response.json()) as { channel?: number } | null;
    return status?.channel === channelVersion;
  } catch {
    // No daemon, or a daemon whose /ping is not JSON.
    return false;
  }
}

// Older daemons report their version on /ping but omit it from the socket hello.
export async function readDaemonRelease(
  signal: AbortSignal,
  protocol: number,
): Promise<string | undefined> {
  try {
    const response = await fetch(`${daemonOrigin}/ping`, {
      cache: "no-store",
      credentials: "omit",
      redirect: "error",
      signal: AbortSignal.any([signal, AbortSignal.timeout(2000)]),
    });
    if (!response.ok) return undefined;
    const status = (await response.json()) as {
      name?: string;
      version?: string;
      protocol?: number;
    } | null;
    if (
      status?.name === "oh-my-webbridge" &&
      status.protocol === protocol &&
      typeof status.version === "string" &&
      /^[\w.+-]+$/u.test(status.version)
    )
      return status.version;
  } catch {
    // A failed lookup leaves the already-connected daemon's release unknown.
  }
  return undefined;
}

export type PairResult = { ok: true } | { ok: false; reason: "invalid" | "offline" };

// Redeems a code from `omw pair` with a new channel key and saves the token
// and the daemon's key it returns. A daemon without encryption returns only
// the token, and the connection then stays unencrypted.
export async function pair(code: string): Promise<PairResult> {
  const key = await generateChannelKey();
  let response: Response;
  try {
    response = await fetch(`${daemonOrigin}/pair`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ code, key: key.publicKey }),
      signal: AbortSignal.timeout(5000),
    });
  } catch {
    return { ok: false, reason: "offline" };
  }
  if (!response.ok) return { ok: false, reason: "invalid" };
  const { token, key: daemonKey } = (await response.json()) as { token?: string; key?: unknown };
  if (!validToken(token)) throw new Error("the daemon returned a malformed token");
  if (daemonKey !== undefined && !validKey(daemonKey))
    throw new Error("the daemon returned a malformed key");
  await saveToken(token, daemonKey === undefined ? undefined : { ...key, daemonKey });
  return { ok: true };
}

// Saves a token and the channel keys of its pairing. A token entered by hand
// has no keys; the extension enrolls one after it connects.
export async function saveToken(token: string, channel?: ChannelKeys): Promise<void> {
  // The keys change first: the token change reconnects and reads them.
  if (channel) await chrome.storage.local.set({ channel });
  else await chrome.storage.local.remove("channel");
  await chrome.storage.local.set({ token, paused: false });
}
