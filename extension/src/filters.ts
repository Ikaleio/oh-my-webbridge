import { FiltersEngine } from "@ghostery/adblocker";
import { fail, type Args } from "./protocol.js";

export type Preset = {
  name: "anti-ad" | "zen" | "none";
  environment: boolean;
  images: boolean;
  fonts: boolean;
  css: boolean;
  javascript: boolean;
};
export function presetConfig(args: Args = {}, previous?: Preset): Preset {
  const name = args.preset ?? previous?.name ?? "anti-ad";
  if (!["anti-ad", "zen", "none"].includes(name))
    fail("invalid_args", "preset: anti-ad, zen or none");
  for (const value of [args.environment, ...Object.values(args.zen ?? {})].filter(
    (value) => value !== undefined,
  ))
    if (typeof value !== "boolean") fail("invalid_args", "preset switches must be booleans");
  return {
    name,
    environment: args.environment ?? previous?.environment ?? false,
    // true means block this resource, with conservative Zen defaults.
    images: args.zen?.images ?? previous?.images ?? true,
    fonts: args.zen?.fonts ?? previous?.fonts ?? true,
    css: args.zen?.css ?? previous?.css ?? false,
    javascript: args.zen?.javascript ?? previous?.javascript ?? false,
  };
}

const cacheName = "omw-filters-v1";
const binCacheKey = "https://omw.local/filters.bin";
const metaCacheKey = "https://omw.local/filters.json";

type StoredMeta = { sha256: string };

async function sha256Hex(bytes: Uint8Array): Promise<string> {
  const digest = await crypto.subtle.digest("SHA-256", new Uint8Array(bytes));
  return Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, "0")).join("");
}

async function openFilterCache(): Promise<Cache | undefined> {
  if (typeof caches === "undefined") return undefined;
  try {
    return await caches.open(cacheName);
  } catch {
    return undefined;
  }
}

async function clearStoredFilters(): Promise<void> {
  const cache = await openFilterCache();
  if (!cache) return;
  await Promise.all([cache.delete(binCacheKey), cache.delete(metaCacheKey)]).catch(() => {});
}

async function readStoredMeta(): Promise<StoredMeta | undefined> {
  const cache = await openFilterCache();
  if (!cache) return undefined;
  const res = await cache.match(metaCacheKey);
  if (!res) return undefined;
  try {
    const meta = (await res.json()) as Partial<StoredMeta>;
    return typeof meta.sha256 === "string" && /^[0-9a-f]{64}$/u.test(meta.sha256)
      ? { sha256: meta.sha256 }
      : undefined;
  } catch {
    return undefined;
  }
}

async function readStoredFilters(): Promise<{ bytes: Uint8Array; sha256: string } | undefined> {
  const cache = await openFilterCache();
  if (!cache) return undefined;
  const meta = await readStoredMeta();
  const bin = await cache.match(binCacheKey);
  if (!meta || !bin) return undefined;
  const bytes = new Uint8Array(await bin.arrayBuffer());
  if (!bytes.length || (await sha256Hex(bytes)) !== meta.sha256) {
    await clearStoredFilters();
    return undefined;
  }
  return { bytes, sha256: meta.sha256 };
}

async function writeStoredFilters(bytes: Uint8Array, sha256: string): Promise<void> {
  const cache = await openFilterCache();
  if (!cache) return;
  await cache.put(
    binCacheKey,
    new Response(new Uint8Array(bytes), {
      headers: { "content-type": "application/octet-stream" },
    }),
  );
  await cache.put(
    metaCacheKey,
    new Response(JSON.stringify({ sha256 }), {
      headers: { "content-type": "application/json" },
    }),
  );
}

// One engine per background instance, loaded from hot-updated Cache storage
// or the bundled filters.bin on first use, and dropped 30 s after the last
// filtering tab lets it go.
let enginePromise: Promise<FiltersEngine> | undefined;
let idle: ReturnType<typeof setTimeout> | undefined;
let activeFiltersSha256: string | undefined;

async function fetchBundledFilters(): Promise<{ bytes: Uint8Array; sha256: string }> {
  const response = await fetch(chrome.runtime.getURL("filters.bin"));
  if (!response.ok) throw Error(`bundled filters: ${response.status}`);
  const bytes = new Uint8Array(await response.arrayBuffer());
  const sha256 = await sha256Hex(bytes);
  return { bytes, sha256 };
}

export function engine(): Promise<FiltersEngine> {
  enginePromise ??= (async () => {
    const stored = await readStoredFilters();
    if (stored) {
      try {
        const loaded = FiltersEngine.deserialize(stored.bytes);
        activeFiltersSha256 = stored.sha256;
        return loaded;
      } catch {
        await clearStoredFilters();
      }
    }
    const bundled = await fetchBundledFilters();
    activeFiltersSha256 = bundled.sha256;
    return FiltersEngine.deserialize(bundled.bytes);
  })();
  return enginePromise;
}

export async function currentFiltersSha256(): Promise<string> {
  if (activeFiltersSha256) return activeFiltersSha256;
  const meta = await readStoredMeta();
  if (meta) {
    activeFiltersSha256 = meta.sha256;
    return meta.sha256;
  }
  const bundled = await fetchBundledFilters();
  activeFiltersSha256 = bundled.sha256;
  return bundled.sha256;
}

export async function applyFiltersUpdate(
  bytes: Uint8Array,
  expectedSha256: string,
  onApplied?: () => Promise<void> | void,
): Promise<boolean> {
  if (!/^[0-9a-f]{64}$/u.test(expectedSha256))
    throw Error(`invalid filters sha256: ${expectedSha256}`);
  if (activeFiltersSha256 === expectedSha256) return false;
  const actual = await sha256Hex(bytes);
  if (actual !== expectedSha256)
    throw Error(`filters sha256 mismatch: got ${actual}, want ${expectedSha256}`);
  const next = FiltersEngine.deserialize(bytes);
  await writeStoredFilters(bytes, expectedSha256);
  activeFiltersSha256 = expectedSha256;
  enginePromise = Promise.resolve(next);
  await onApplied?.();
  return true;
}

// Lets the next engine() call load the lists again, after a failed load.
export function forgetEngine(): void {
  enginePromise = undefined;
}
export function releaseEngineWhenIdle(inUse: () => boolean): void {
  clearTimeout(idle);
  idle = setTimeout(() => {
    if (!inUse()) enginePromise = undefined;
  }, 30000);
}
