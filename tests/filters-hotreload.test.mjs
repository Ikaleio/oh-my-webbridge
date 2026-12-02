import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { test } from "node:test";
import { FiltersEngine, Request } from "@ghostery/adblocker";
import { build } from "esbuild";
import { firefoxApi } from "./fixtures/firefox-api.mjs";

async function loadFilters(t, suffix) {
  const result = await build({
    stdin: {
      contents: `export * from "./extension/src/filters.ts"; export { defaultPreferences } from "./extension/src/status.ts";`,
      resolveDir: process.cwd(),
    },
    bundle: true,
    format: "esm",
    platform: "node",
    write: false,
  });
  return import(
    `data:text/javascript;base64,${Buffer.from(result.outputFiles[0].text).toString("base64")}#${t.name}-${suffix}`
  );
}

function sha256(bytes) {
  return createHash("sha256").update(bytes).digest("hex");
}

function mockCacheStorage() {
  const stores = new Map();
  return {
    async open(name) {
      let store = stores.get(name);
      if (!store) {
        store = new Map();
        stores.set(name, store);
      }
      return {
        async match(key) {
          const entry = store.get(key);
          return entry ? entry.clone() : undefined;
        },
        async put(key, response) {
          store.set(key, response.clone());
        },
        async delete(key) {
          return store.delete(key);
        },
      };
    },
  };
}

test("adblock hot-reload preference defaults to false", async (t) => {
  const mod = await loadFilters(t, "default-pref");
  assert.equal(mod.defaultPreferences.adblock, false);
});

test("applyFiltersUpdate verifies checksum and deserialization before persisting and hot-reloading", async (t) => {
  const origCaches = globalThis.caches;
  const origChrome = globalThis.chrome;
  const origFetch = globalThis.fetch;
  t.after(() => {
    globalThis.caches = origCaches;
    globalThis.chrome = origChrome;
    globalThis.fetch = origFetch;
  });

  const cachesMock = mockCacheStorage();
  globalThis.caches = cachesMock;

  const initialEngine = FiltersEngine.parse("||initial.example^");
  const initialBytes = initialEngine.serialize();
  globalThis.chrome = { runtime: { getURL: (path) => `chrome-extension://id/${path}` } };
  globalThis.fetch = async () => new Response(new Uint8Array(initialBytes), { status: 200 });

  const mod = await loadFilters(t, "apply");
  const first = await mod.engine();
  assert.equal(
    first.match(Request.fromRawDetails({ url: "https://initial.example/ad.js", type: "script" }))
      .match,
    true,
  );
  assert.equal(
    first.match(Request.fromRawDetails({ url: "https://updated.example/ad.js", type: "script" }))
      .match,
    false,
  );

  const updatedEngine = FiltersEngine.parse("||updated.example^");
  const updatedBytes = updatedEngine.serialize();
  const updatedHash = sha256(updatedBytes);

  // Mismatched checksum is rejected without touching the active engine.
  await assert.rejects(mod.applyFiltersUpdate(updatedBytes, "0".repeat(64)), /sha256 mismatch/);

  // Corrupt payload with valid checksum fails deserialization without touching the active engine.
  const corrupt = new Uint8Array([1, 2, 3, 4, 5]);
  await assert.rejects(mod.applyFiltersUpdate(corrupt, sha256(corrupt)));
  assert.equal(
    (await mod.engine()).match(
      Request.fromRawDetails({ url: "https://initial.example/ad.js", type: "script" }),
    ).match,
    true,
  );

  // Valid payload updates cache, engine(), and invokes onApplied.
  let applied = 0;
  const changed = await mod.applyFiltersUpdate(updatedBytes, updatedHash, () => {
    applied++;
  });
  assert.equal(changed, true);
  assert.equal(applied, 1);
  assert.equal(await mod.currentFiltersSha256(), updatedHash);
  const active = await mod.engine();
  assert.equal(
    active.match(Request.fromRawDetails({ url: "https://updated.example/ad.js", type: "script" }))
      .match,
    true,
  );

  // A fresh module instance boots from Cache API without calling bundled fetch().
  globalThis.fetch = async () => {
    throw new Error("should not fetch bundled filters when Cache API holds verified payload");
  };
  const modReloaded = await loadFilters(t, "reload");
  assert.equal(await modReloaded.currentFiltersSha256(), updatedHash);
  const reloaded = await modReloaded.engine();
  assert.equal(
    reloaded.match(Request.fromRawDetails({ url: "https://updated.example/ad.js", type: "script" }))
      .match,
    true,
  );
});

test("Firefox refreshActivePresets swaps the live engine on active filtering tabs", async (t) => {
  const origCaches = globalThis.caches;
  const origChrome = globalThis.chrome;
  const origFetch = globalThis.fetch;
  const origSetTimeout = globalThis.setTimeout;
  t.after(() => {
    globalThis.caches = origCaches;
    globalThis.chrome = origChrome;
    globalThis.fetch = origFetch;
    globalThis.setTimeout = origSetTimeout;
  });

  globalThis.caches = mockCacheStorage();
  globalThis.setTimeout = (...args) => origSetTimeout(...args).unref();
  const api = firefoxApi();
  globalThis.chrome = api.chrome;

  const v1 = FiltersEngine.parse("||ad-v1.example^").serialize();
  const v2 = FiltersEngine.parse("||ad-v2.example^").serialize();
  globalThis.fetch = async () => new Response(new Uint8Array(v1), { status: 200 });

  const result = await build({
    stdin: {
      contents: `export * from "./extension/src/filters.ts"; export * from "./extension/src/firefox/presets.ts";`,
      resolveDir: process.cwd(),
    },
    bundle: true,
    format: "esm",
    platform: "node",
    write: false,
  });
  const mod = await import(
    `data:text/javascript;base64,${Buffer.from(result.outputFiles[0].text).toString("base64")}#${t.name}`
  );

  await mod.configurePreset(5, {
    name: "anti-ad",
    environment: false,
    images: true,
    fonts: true,
    css: false,
    javascript: false,
  });
  const sendRequest = (url) =>
    api.chrome.webRequest.onBeforeRequest.emit({
      requestId: "req-1",
      tabId: 5,
      url,
      documentUrl: "https://site.example/",
      type: "script",
    });

  assert.deepEqual(sendRequest("https://ad-v2.example/tracker.js"), [undefined]);

  await mod.applyFiltersUpdate(v2, sha256(v2), mod.refreshActivePresets);
  assert.deepEqual(sendRequest("https://ad-v2.example/tracker.js"), [{ cancel: true }]);
});
