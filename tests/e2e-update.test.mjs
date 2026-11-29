// The daemon updates itself from a local release list: it installs a release
// without breaking changes and restarts on it, and every command reminds of a
// release with breaking changes or security fixes until omw update installs it.
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { createHash } from "node:crypto";
import { once } from "node:events";
import { copyFile, mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { promisify } from "node:util";
import { test } from "node:test";
import { zipSync } from "fflate";

const exec = promisify(execFile);
const windows = process.platform === "win32";
const exe = windows ? "omw.exe" : "omw";
const os = { darwin: "darwin", linux: "linux", win32: "windows" }[process.platform];
const arch = process.arch === "arm64" ? "arm64" : "amd64";
const current = (await readFile("internal/bridge/protocol.go", "utf8")).match(
  /const Version = "([^"]+)"/u,
)[1];

// Builds omw with another version through a go build overlay of protocol.go.
async function buildVersion(dir, version) {
  const protocol = (await readFile("internal/bridge/protocol.go", "utf8")).replace(
    /const Version = "[^"]+"/u,
    `const Version = "${version}"`,
  );
  const replacement = join(dir, `protocol-${version}.go`);
  await writeFile(replacement, protocol);
  const overlay = join(dir, `overlay-${version}.json`);
  await writeFile(
    overlay,
    JSON.stringify({ Replace: { [resolve("internal/bridge/protocol.go")]: replacement } }),
  );
  const out = join(dir, `omw-${version}${windows ? ".exe" : ""}`);
  await exec("go", ["build", "-overlay", overlay, "-o", out, "./cmd/omw"], {
    env: { ...process.env, CGO_ENABLED: "0" },
    timeout: 300000,
  });
  return readFile(out);
}

// Packs a binary as the release archive of this platform.
async function archive(dir, version, binary) {
  const name = `omw-${version}-${os}-${arch}.${windows ? "zip" : "tar.gz"}`;
  if (windows) await writeFile(join(dir, name), zipSync({ "bin/omw.exe": binary }));
  else {
    const stage = join(dir, `stage-${version}`);
    await mkdir(join(stage, "bin"), { recursive: true });
    await writeFile(join(stage, "bin", "omw"), binary, { mode: 0o755 });
    await exec("tar", ["-czf", join(dir, name), "-C", stage, "bin"]);
  }
  const data = await readFile(join(dir, name));
  return { name, sha: createHash("sha256").update(data).digest("hex") };
}

test(
  "the daemon updates itself and reminds of breaking and security releases",
  { timeout: 300000 },
  async (t) => {
    const dir = await mkdtemp(join(tmpdir(), "omw-update-"));
    const releases = join(dir, "releases");
    await mkdir(releases);
    const bin = join(dir, "bin");
    await mkdir(bin);
    const omw = join(bin, exe);
    await copyFile(resolve("dist", exe), omw);
    const patch = "9.9.9";
    const major = "10.0.0";
    const assets = {
      [patch]: await archive(releases, patch, await buildVersion(dir, patch)),
      [major]: await archive(releases, major, await buildVersion(dir, major)),
    };
    let listed = [{ version: patch, notes: "### Improvements and fixes\n" }];
    const server = createServer(async (req, res) => {
      const base = `http://127.0.0.1:${server.address().port}`;
      // The daemon reads the list in pages; every release fits on the first.
      if (new URL(req.url, base).pathname === "/releases") {
        res.setHeader("Content-Type", "application/json");
        res.end(
          JSON.stringify(
            listed.map(({ version, notes }) => ({
              tag_name: `v${version}`,
              body: notes,
              html_url: `${base}/notes/${version}`,
              assets: [
                {
                  name: assets[version].name,
                  browser_download_url: `${base}/${assets[version].name}`,
                },
                { name: "SHA256SUMS", browser_download_url: `${base}/SHA256SUMS-${version}` },
              ],
            })),
          ),
        );
        return;
      }
      const sums = /^\/SHA256SUMS-(.+)$/u.exec(req.url);
      if (sums) {
        res.end(`${assets[sums[1]].sha}  ${assets[sums[1]].name}\n`);
        return;
      }
      res.end(await readFile(join(releases, req.url.slice(1))));
    });
    server.listen(0, "127.0.0.1");
    await once(server, "listening");
    const env = {
      ...process.env,
      OMW_HOME: join(dir, "home"),
      OMW_UPDATE: "auto",
      OMW_UPDATE_URL: `http://127.0.0.1:${server.address().port}/releases`,
    };
    const run = (...args) => exec(omw, args, { env, timeout: 60000 });
    const daemonVersion = async () =>
      JSON.parse((await run("status").catch(() => ({ stdout: "{}" }))).stdout).version;
    t.after(async () => {
      await run("stop").catch(() => {});
      server.close();
      await rm(dir, { recursive: true, force: true, maxRetries: 20, retryDelay: 250 });
    });

    await run("start");
    assert.equal(await daemonVersion(), current);
    // The first check runs 30 seconds after the daemon starts.
    const deadline = Date.now() + 90000;
    while ((await daemonVersion()) !== patch && Date.now() < deadline) await delay(1000);
    assert.equal(
      await daemonVersion(),
      patch,
      await readFile(join(env.OMW_HOME, "daemon.log"), "utf8"),
    );
    assert.equal((await run("version")).stdout.trim(), patch);
    const state = JSON.parse(await readFile(join(env.OMW_HOME, "update.json"), "utf8"));
    assert.equal(state.installed, patch);

    // A breaking release is reported on every command, on stderr only.
    listed = [{ version: major, notes: "### Breaking changes\n" }, ...listed];
    await run("update", "--check");
    let reply = await run("version");
    assert.equal(reply.stdout.trim(), patch);
    assert.match(
      reply.stderr,
      new RegExp(`^==> Update available: oh-my-webbridge ${major} \\(this omw is ${patch}\\)`, "u"),
    );
    assert.doesNotMatch(reply.stderr, /⚠️/u);

    // A security release repeats its warning three times.
    listed[0].notes = '<!-- omw-release: {"breaking":true,"security":true} -->\n';
    await run("update", "--check");
    reply = await run("status");
    assert.equal(JSON.parse(reply.stdout).version, patch);
    const warning = `⚠️  SECURITY UPDATE: oh-my-webbridge ${major} fixes security issues. This omw is ${patch}.`;
    assert.deepEqual(reply.stderr.split("\n").slice(0, 3), [warning, warning, warning]);

    // omw update installs the breaking release and restarts the daemon.
    reply = await run("update");
    assert.match(reply.stdout, new RegExp(`the daemon runs ${major}`, "u"));
    assert.equal(await daemonVersion(), major);
    reply = await run("version");
    assert.equal(reply.stdout.trim(), major);
    assert.equal(reply.stderr, "");
  },
);
