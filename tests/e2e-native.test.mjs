// Drives Chrome through the native omw command on the platform that runs the
// test, Windows included: the daemon binary, pairing from the setup page and
// commands that take their JSON on stdin, the form recommended for every shell.
import assert from "node:assert/strict";
import { spawn, execFile } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, readFile, rm, stat } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { test } from "node:test";
import { chromium } from "playwright-core";
import { format, matchLanguage } from "../extension/src/i18n.ts";

const chrome = process.env.CHROME_BIN;
const omw = resolve(process.platform === "win32" ? "dist/omw.exe" : "dist/omw");

async function until(fn, label, timeout = 10000) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    const value = await fn();
    if (value) return value;
    await delay(100);
  }
  throw new Error(`timed out: ${label}`);
}

// Runs omw with args and writes input to its stdin.
function run(env, args, input = "") {
  return new Promise((done, fail) => {
    const child = execFile(omw, args, { env, timeout: 60000 }, (error, stdout, stderr) =>
      error ? fail(Object.assign(error, { stdout, stderr })) : done({ stdout, stderr }),
    );
    child.stdin.end(input);
  });
}

test("native omw drives Chrome on this platform", { skip: !chrome, timeout: 180000 }, async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "omw-native-"));
  const env = { ...process.env, OMW_HOME: join(dir, "home") };
  const fixture = createServer((req, res) => {
    res.setHeader("Content-Type", "text/html; charset=utf-8");
    res.end(
      "<!doctype html><title>Native fixture</title><h1>Native fixture</h1><button onclick=\"this.textContent='Pressed'\">Press</button>",
    );
  });
  fixture.listen(0, "127.0.0.1");
  await once(fixture, "listening");
  const url = `http://127.0.0.1:${fixture.address().port}/`;
  const daemon = spawn(omw, ["serve"], { env, stdio: ["ignore", "ignore", "pipe"] });
  let logs = "";
  daemon.stderr.on("data", (chunk) => (logs += chunk));
  let context;
  t.after(async () => {
    await Promise.race([context?.close().catch(() => {}), delay(5000)]);
    daemon.kill();
    fixture.close();
    await rm(dir, { recursive: true, force: true, maxRetries: 20, retryDelay: 250 });
  });
  await until(
    () =>
      run(env, ["status"]).then(
        () => true,
        () => false,
      ),
    `daemon ready: ${logs}`,
  );
  context = await chromium.launchPersistentContext(join(dir, "chrome"), {
    executablePath: chrome,
    headless: true,
    ignoreDefaultArgs: ["--disable-extensions"],
    args: [
      "--no-proxy-server",
      ...(process.platform === "linux" ? ["--no-sandbox"] : []),
      `--disable-extensions-except=${resolve("dist/extension")}`,
      `--load-extension=${resolve("dist/extension")}`,
    ],
  });
  const worker = context.serviceWorkers()[0] ?? (await context.waitForEvent("serviceworker"));
  const setup = await until(
    () => context.pages().find((page) => page.url().endsWith("/app.html")),
    "setup page after install",
  );
  const language = matchLanguage(await worker.evaluate(() => chrome.i18n.getUILanguage()));
  const message = (key) => format(language, key);
  // omw pair prints the code and waits until the extension redeems it.
  const pairing = spawn(omw, ["pair"], { env, stdio: ["ignore", "pipe", "pipe"] });
  let printed = "";
  pairing.stdout.on("data", (chunk) => (printed += chunk));
  const code = await until(() => /(\d{3}) (\d{3})/u.exec(printed), "pairing code");
  await setup
    .getByRole("textbox", { name: message("pairCodeLabel"), exact: true })
    .pressSequentially(code[1] + code[2]);
  const [exitCode] = await once(pairing, "exit");
  assert.equal(exitCode, 0, printed);
  assert.match(printed, /Paired with Chrome/u);
  await until(
    async () => JSON.parse((await run(env, ["status"])).stdout).extension_connected,
    "extension connected",
    35000,
  );
  // Pairing exchanged keys, so the connection is encrypted, and both ends
  // report the same key fingerprints.
  const { stdout: described } = await run(env, ["connection"]);
  const { channel } = JSON.parse(described);
  assert.equal(channel.connections.length, 1, described);
  assert.equal(channel.connections[0].channel, "omw.v2");
  assert.equal(channel.connections[0].encrypted, true);
  assert.deepEqual(channel.extension_keys.chrome, [channel.connections[0].extension_key]);
  const shown = await until(
    async () =>
      (await worker.evaluate(() => chrome.storage.session.get("connection"))).connection?.channel,
    "channel status",
  );
  assert.deepEqual(shown, {
    encrypted: true,
    extensionKey: channel.connections[0].extension_key,
    daemonKey: channel.daemon_key,
  });
  const call = async (action, args) =>
    JSON.parse((await run(env, ["call", "native", action, "-"], JSON.stringify(args))).stdout)
      .result;
  const nav = await call("navigate", { url });
  assert.equal(typeof nav.tabId, "number");
  const { tree } = await call("snapshot", {});
  assert.match(tree, /Native fixture/u);
  const button = tree.split("\n").find((line) => line.includes('button "Press"'));
  assert.ok(button, tree);
  await call("click", { selector: button.trim().split(" ")[0] });
  assert.equal(
    (await call("evaluate", { code: "document.querySelector('button').textContent" })).value,
    "Pressed",
  );
  // A path with a space and non-ASCII characters, as Windows profiles often have.
  const shot = join(dir, "screen shots é", "page.png");
  const saved = await call("screenshot", { path: shot });
  assert.equal(saved.path, shot);
  assert.ok((await stat(shot)).size > 0);
  assert.deepEqual([...(await readFile(shot)).subarray(1, 4)], [0x50, 0x4e, 0x47]);
  await call("close_session", {});
});
