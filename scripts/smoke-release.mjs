import { readFile, mkdtemp, rm, writeFile, mkdir } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { execFile } from "node:child_process";
import { promisify } from "node:util";
import { unzipSync } from "fflate";
import { withTarZst } from "./archive.mjs";
import { firefoxAddonId, startFirefox } from "./firefox-bidi.mjs";
const exec = promisify(execFile);
const version = JSON.parse(await readFile("package.json", "utf8")).version;
const os = { darwin: "darwin", linux: "linux", win32: "windows" }[process.platform];
if (!os) throw Error(`no native release for ${process.platform}`);
const arch = process.arch === "arm64" ? "arm64" : "amd64";
const dir = await mkdtemp(join(tmpdir(), "omw-install-"));
const options = { env: { ...process.env, OMW_HOME: join(dir, "home") }, timeout: 15000 };
let installed;
let firefox;
try {
  if (os === "windows") {
    const entries = unzipSync(
      await readFile(resolve(`dist/release/omw-${version}-${os}-${arch}.zip`)),
    );
    for (const [name, data] of Object.entries(entries)) {
      if (name.endsWith("/")) continue;
      await mkdir(dirname(join(dir, name)), { recursive: true });
      await writeFile(join(dir, name), data);
    }
  } else
    await withTarZst(resolve(`dist/release/omw-${version}-${os}-${arch}.tar.zst`), (tar) =>
      exec("tar", ["-xf", tar, "-C", dir]),
    );
  const bin = join(dir, os === "windows" ? "bin/omw.exe" : "bin/omw");
  installed = bin;
  const result = await exec(bin, ["version"], options);
  if (!result.stdout.includes(version)) throw Error(`wrong native version: ${result.stdout}`);
  await exec(bin, ["start"], options);
  const status = await exec(bin, ["status"], options);
  if (!status.stdout.includes(version)) throw Error("installed daemon status failed");
  await exec(bin, ["stop"], options);
  console.log(`Native install/start/status/stop passed: ${os}/${arch} ${version}`);
  if (os === "windows") {
    // The Run key entry starts the daemon now and at the next login.
    await exec(bin, ["service", "install"], options);
    const entry = await exec(
      "reg",
      ["query", "HKCU\\Software\\Microsoft\\Windows\\CurrentVersion\\Run", "/v", "oh-my-webbridge"],
      options,
    );
    // The entry is REG_SZ with resolved paths; the executable can differ from
    // the 8.3 form of the temporary directory.
    if (
      !/REG_SZ\s+"[^"]+\\System32\\conhost\.exe" --headless ".+\\bin\\omw\.exe" serve --home "/u.test(
        entry.stdout,
      )
    )
      throw Error(`unexpected Run key entry: ${entry.stdout}`);
    const running = await exec(bin, ["status"], options);
    if (!running.stdout.includes(version)) throw Error("service install did not start the daemon");
    await exec(bin, ["service", "uninstall"], options);
    let stopped = false;
    for (let attempt = 0; attempt < 50 && !stopped; attempt++) {
      stopped = await exec(bin, ["status"], options).then(
        () => false,
        () => true,
      );
      if (!stopped) await new Promise((done) => setTimeout(done, 100));
    }
    if (!stopped) throw Error("service uninstall left the daemon running");
    console.log(`Windows login entry install/uninstall passed: ${arch}`);
    // Firefox release builds are checked on macOS and Linux; the add-on is
    // the same file on every platform.
  } else {
    // Release Firefox installs unsigned add-ons only temporarily, which is what
    // this checks: the packaged .xpi installs and its pages load this version.
    firefox = await startFirefox({ dir: join(dir, "firefox") });
    const addon = await firefox.installExtension({
      type: "archivePath",
      path: resolve(`dist/release/omw-${version}-firefox-mv3-unsigned.xpi`),
    });
    if (addon !== firefoxAddonId)
      throw Error(`installed add-on ${addon}, expected ${firefoxAddonId}`);
    const page = await firefox.openExtensionPage("popup.html");
    const loaded = await firefox.evaluate(page, "chrome.runtime.getManifest().version");
    if (loaded !== version)
      throw Error(`Firefox loaded add-on version ${loaded}, expected ${version}`);
    console.log(`Firefox ${firefox.version} installed the unsigned add-on ${version}`);
  }
} finally {
  if (firefox) console.log(`Firefox: ${await firefox.close()}`);
  if (installed) await exec(installed, ["stop"], { ...options, timeout: 5000 }).catch(() => {});
  // A daemon that is still exiting can hold its executable open on Windows.
  await rm(dir, { recursive: true, force: true, maxRetries: 20, retryDelay: 250 });
}
