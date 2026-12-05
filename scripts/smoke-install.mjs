// Runs the install scripts against the packaged release in dist/release, the
// way users run them: install, upgrade over a running daemon, then stop.
// Windows runs install.sh in Git Bash and install.ps1 in Windows PowerShell
// and PowerShell 7, the latter through "irm | iex" from a local server.
import { execFile } from "node:child_process";
import { createServer } from "node:http";
import { mkdtemp, readFile, rm, stat } from "node:fs/promises";
import { once } from "node:events";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { promisify } from "node:util";
const exec = promisify(execFile);
const version = JSON.parse(await readFile("package.json", "utf8")).version;
const windows = process.platform === "win32";
const release = resolve("dist/release");
const dir = await mkdtemp(join(tmpdir(), "omw-installer-"));
// On macOS and Linux a separate HOME receives the agent skill.
const env = {
  ...process.env,
  OMW_HOME: join(dir, "home"),
  ...(windows ? {} : { HOME: join(dir, "user") }),
};
const binaries = [];

async function check(bin, label) {
  const { stdout } = await exec(bin, ["version"], { env, timeout: 15000 });
  if (stdout.trim() !== version) throw Error(`${label}: installed version ${stdout.trim()}`);
  const status = await exec(bin, ["status"], { env, timeout: 15000 });
  if (!status.stdout.includes(`"version":"${version}"`))
    throw Error(`${label}: daemon not running`);
}

async function stop(bin) {
  await exec(bin, ["stop"], { env, timeout: 15000 }).catch(() => {});
  for (let attempt = 0; attempt < 50; attempt++) {
    if (
      await exec(bin, ["status"], { env, timeout: 5000 }).then(
        () => false,
        () => true,
      )
    )
      return;
    await new Promise((done) => setTimeout(done, 100));
  }
  throw Error(`${bin} kept running after omw stop`);
}

try {
  // install.sh: a fresh install, then an upgrade over the running daemon.
  const shDir = join(dir, "sh-bin");
  const bin = join(shDir, windows ? "omw.exe" : "omw");
  binaries.push(bin);
  const sh = ["docs/public/install.sh", "--from", release, "--dir", shDir];
  await exec("bash", [...sh, ...(windows ? ["--no-skill"] : [])], { env, timeout: 120000 });
  await check(bin, "install.sh");
  await exec("bash", [...sh, "--no-skill"], { env, timeout: 120000 });
  await check(bin, "install.sh upgrade");
  if (!windows && !(await stat(join(env.HOME, ".agents/skills/oh-my-webbridge/SKILL.md"))).isFile())
    throw Error("install.sh did not install the agent skill");
  if (
    !windows &&
    (await stat(join(env.HOME, ".codex/skills/oh-my-webbridge")).then(
      () => true,
      () => false,
    ))
  )
    throw Error("install.sh unexpectedly installed skill into ~/.codex/skills");
  await stop(bin);
  console.log(
    `install.sh installed and upgraded ${version} on ${process.platform}/${process.arch}`,
  );

  if (windows) {
    const psDir = join(dir, "ps-bin");
    const exe = join(psDir, "omw.exe");
    binaries.push(exe);
    const file = ["-NoProfile", "-ExecutionPolicy", "Bypass", "-File", "docs/public/install.ps1"];
    const args = ["-From", release, "-InstallDir", psDir, "-NoSkill"];
    await exec("powershell.exe", [...file, ...args], { env, timeout: 120000 });
    await check(exe, "install.ps1 in Windows PowerShell");
    // irm | iex cannot pass parameters; the environment carries them.
    const server = createServer(async (req, res) => {
      res.setHeader("Content-Type", "application/octet-stream");
      res.end(await readFile("docs/public/install.ps1"));
    });
    server.listen(0, "127.0.0.1");
    await once(server, "listening");
    try {
      await exec(
        "pwsh",
        [
          "-NoProfile",
          "-Command",
          `irm http://127.0.0.1:${server.address().port}/install.ps1 | iex`,
        ],
        {
          env: { ...env, OMW_INSTALL_FROM: release, OMW_INSTALL_DIR: psDir, OMW_VERSION: version },
          timeout: 120000,
        },
      );
    } finally {
      server.close();
    }
    await check(exe, "irm | iex upgrade in PowerShell 7");
    await stop(exe);
    console.log(`install.ps1 installed and upgraded ${version} on windows/${process.arch}`);
  }
} finally {
  for (const bin of binaries) await exec(bin, ["stop"], { env, timeout: 5000 }).catch(() => {});
  await rm(dir, { recursive: true, force: true, maxRetries: 20, retryDelay: 250 });
}
