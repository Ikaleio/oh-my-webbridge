import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { execFile } from "node:child_process";
import {
  chmod,
  lstat,
  mkdir,
  mkdtemp,
  readFile,
  rm,
  stat,
  symlink,
  writeFile,
} from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { promisify } from "node:util";

const exec = promisify(execFile);

function hostTarget() {
  if (process.platform === "darwin") return "darwin";
  if (process.platform === "linux") return "linux";
  return null;
}

function hostArch() {
  if (process.arch === "x64") return "amd64";
  if (process.arch === "arm64") return "arm64";
  return null;
}

async function exists(path) {
  try {
    await lstat(path);
    return true;
  } catch {
    return false;
  }
}

async function createLocalRelease(t) {
  const target = hostTarget();
  const arch = hostArch();
  if (!target || !arch) return null;

  const { version } = JSON.parse(await readFile("package.json", "utf8"));
  const work = await mkdtemp(join(tmpdir(), "omw-skill-install-test-"));
  t.after(() => rm(work, { recursive: true, force: true }));

  const stage = join(work, "stage");
  const fromDir = join(work, "release");
  await mkdir(join(stage, "bin"), { recursive: true });
  await mkdir(fromDir, { recursive: true });

  const binPath = join(stage, "bin", "omw");
  await exec("go", ["build", "-o", binPath, "./cmd/omw"], { timeout: 60000 });

  const asset = `omw-${version}-${target}-${arch}.tar.gz`;
  const assetPath = join(fromDir, asset);
  await exec("tar", ["-czf", assetPath, "-C", stage, "bin"], { timeout: 30000 });

  const hash = createHash("sha256")
    .update(await readFile(assetPath))
    .digest("hex");
  await writeFile(join(fromDir, "SHA256SUMS"), `${hash}  ${asset}\n`);

  return { work, fromDir, version, binPath };
}

function cleanEnv(home, configHome, extra = {}) {
  const pathParts = ["/usr/bin", "/bin", "/usr/sbin", "/sbin"];
  return {
    ...process.env,
    HOME: home,
    OMW_HOME: configHome,
    PATH: pathParts.join(":"),
    CODEX_HOME: "",
    CLAUDE_CONFIG_DIR: "",
    ...extra,
  };
}

test("install.sh installs once into ~/.agents/skills and skips ~/.codex and stray ~/.claude", async (t) => {
  const release = await createLocalRelease(t);
  if (!release) {
    t.skip(`unsupported platform for install.sh test: ${process.platform}/${process.arch}`);
    return;
  }

  const caseDir = join(release.work, "case-codex-stray-claude");
  const home = join(caseDir, "home");
  const configHome = join(caseDir, "omw-home");
  const binDir = join(caseDir, "bin");
  await mkdir(join(home, ".codex"), { recursive: true });
  await mkdir(join(home, ".claude"), { recursive: true });

  const { stdout, stderr } = await exec(
    "bash",
    ["docs/public/install.sh", "--from", release.fromDir, "--dir", binDir, "--no-start"],
    {
      env: cleanEnv(home, configHome, { PATH: `${binDir}:/usr/bin:/bin:/usr/sbin:/sbin` }),
      timeout: 60000,
    },
  );

  assert.match(stdout, /\.agents\/skills\/oh-my-webbridge/);
  assert.doesNotMatch(stdout, /\.codex\/skills/);
  assert.doesNotMatch(stdout, /\.claude\/skills/);
  assert.equal(stderr.trim(), "");
  assert.equal((await stat(join(home, ".agents/skills/oh-my-webbridge/SKILL.md"))).isFile(), true);
  assert.equal(await exists(join(home, ".codex/skills/oh-my-webbridge")), false);
  assert.equal(await exists(join(home, ".claude/skills/oh-my-webbridge")), false);
});

test("install.sh removes unmodified legacy ~/.codex/skills duplicate and preserves custom files", async (t) => {
  const release = await createLocalRelease(t);
  if (!release) {
    t.skip(`unsupported platform for install.sh test: ${process.platform}/${process.arch}`);
    return;
  }

  const caseDir = join(release.work, "case-legacy-codex");
  const home = join(caseDir, "home");
  const configHome = join(caseDir, "omw-home");
  const binDir = join(caseDir, "bin");
  const customCodex = join(caseDir, "custom-codex");

  // Unmodified legacy ~/.codex/skills/oh-my-webbridge + symlinked CODEX_HOME copy.
  await mkdir(join(home, ".agents/skills"), { recursive: true });
  await mkdir(join(home, ".codex/skills/oh-my-webbridge/references"), { recursive: true });
  await writeFile(
    join(home, ".codex/skills/oh-my-webbridge/SKILL.md"),
    "---\nname: oh-my-webbridge\n---\nlegacy guide\n",
  );
  await writeFile(
    join(home, ".codex/skills/oh-my-webbridge/references/windows.mdx"),
    "legacy ref\n",
  );
  await writeFile(join(home, ".codex/skills/.oh-my-webbridge.lock"), "");
  await exec(release.binPath, ["install-skill", join(home, ".codex/skills")], {
    env: cleanEnv(home, configHome),
  }).catch(() => {});

  await mkdir(join(customCodex, "skills"), { recursive: true });
  await symlink(
    join(home, ".agents/skills/oh-my-webbridge"),
    join(customCodex, "skills/oh-my-webbridge"),
  );

  const first = await exec(
    "bash",
    ["docs/public/install.sh", "--from", release.fromDir, "--dir", binDir, "--no-start"],
    { env: cleanEnv(home, configHome, { CODEX_HOME: customCodex }), timeout: 60000 },
  );

  assert.match(first.stdout, /removed duplicate agent skill in .*\.codex\/skills\/oh-my-webbridge/);
  assert.match(first.stdout, /removed duplicate agent skill link in .*custom-codex\/skills/);
  assert.equal(await exists(join(home, ".codex/skills/oh-my-webbridge")), false);
  assert.equal(await exists(join(customCodex, "skills/oh-my-webbridge")), false);
  assert.equal((await stat(join(home, ".agents/skills/oh-my-webbridge/SKILL.md"))).isFile(), true);

  const tracked = JSON.parse(await readFile(join(configHome, "skills.json"), "utf8"));
  assert.equal(tracked.length, 1);
  assert.match(tracked[0].dir, /\.agents\/skills$/);

  // If custom files exist in ~/.codex/skills/oh-my-webbridge, keep them and warn.
  await mkdir(join(home, ".codex/skills/oh-my-webbridge"), { recursive: true });
  await writeFile(join(home, ".codex/skills/oh-my-webbridge/SKILL.md"), "oh-my-webbridge legacy\n");
  await writeFile(join(home, ".codex/skills/oh-my-webbridge/notes.md"), "user notes\n");

  const second = await exec(
    "bash",
    ["docs/public/install.sh", "--from", release.fromDir, "--dir", binDir, "--no-start"],
    { env: cleanEnv(home, configHome), timeout: 60000 },
  );
  assert.match(second.stderr, /warning: kept .*\.codex\/skills\/oh-my-webbridge/);
  assert.equal(
    await readFile(join(home, ".codex/skills/oh-my-webbridge/notes.md"), "utf8"),
    "user notes\n",
  );

  // Also preserve unrelated directory or custom empty subdirectory inside ~/.codex/skills/oh-my-webbridge.
  await rm(join(home, ".codex/skills/oh-my-webbridge/notes.md"));
  await mkdir(join(home, ".codex/skills/oh-my-webbridge/custom-dir"), { recursive: true });
  const third = await exec(
    "bash",
    ["docs/public/install.sh", "--from", release.fromDir, "--dir", binDir, "--no-start"],
    { env: cleanEnv(home, configHome), timeout: 60000 },
  );
  assert.match(third.stderr, /warning: kept .*\.codex\/skills\/oh-my-webbridge/);
  assert.equal(await exists(join(home, ".codex/skills/oh-my-webbridge/custom-dir")), true);
});

test("install.sh installs ~/.claude/skills when Claude Code is installed and handles symlinks", async (t) => {
  const release = await createLocalRelease(t);
  if (!release) {
    t.skip(`unsupported platform for install.sh test: ${process.platform}/${process.arch}`);
    return;
  }

  // Case A: Claude Code CLI binary present in ~/.local/bin/claude.
  const caseA = join(release.work, "case-claude-bin");
  const homeA = join(caseA, "home");
  const configA = join(caseA, "omw-home");
  const binA = join(caseA, "bin");
  await mkdir(join(homeA, ".local/bin"), { recursive: true });
  await writeFile(join(homeA, ".local/bin/claude"), "#!/bin/sh\nexit 0\n");
  await chmod(join(homeA, ".local/bin/claude"), 0o755);

  const runA = await exec(
    "bash",
    ["docs/public/install.sh", "--from", release.fromDir, "--dir", binA, "--no-start"],
    { env: cleanEnv(homeA, configA), timeout: 60000 },
  );
  assert.match(runA.stdout, /\.agents\/skills\/oh-my-webbridge/);
  assert.match(runA.stdout, /\.claude\/skills\/oh-my-webbridge/);
  assert.equal((await stat(join(homeA, ".claude/skills/oh-my-webbridge/SKILL.md"))).isFile(), true);

  // Case B: Claude Code IDE config (.claude.json + .claude) with symlinked ~/.claude/skills/oh-my-webbridge.
  const caseB = join(release.work, "case-claude-symlink");
  const homeB = join(caseB, "home");
  const configB = join(caseB, "omw-home");
  const binB = join(caseB, "bin");
  await mkdir(join(homeB, ".agents/skills"), { recursive: true });
  await mkdir(join(homeB, ".claude/skills"), { recursive: true });
  await writeFile(join(homeB, ".claude.json"), "{}\n");
  await symlink(
    join(homeB, ".agents/skills/oh-my-webbridge"),
    join(homeB, ".claude/skills/oh-my-webbridge"),
  );

  await exec(
    "bash",
    ["docs/public/install.sh", "--from", release.fromDir, "--dir", binB, "--no-start"],
    { env: cleanEnv(homeB, configB), timeout: 60000 },
  );
  assert.equal((await lstat(join(homeB, ".claude/skills/oh-my-webbridge"))).isSymbolicLink(), true);
  assert.equal((await stat(join(homeB, ".claude/skills/oh-my-webbridge/SKILL.md"))).isFile(), true);

  // Case C: Custom CLAUDE_CONFIG_DIR and broken symlink recovery in ~/.agents/skills/oh-my-webbridge.
  const caseC = join(release.work, "case-claude-config-dir-and-broken-link");
  const homeC = join(caseC, "home");
  const configC = join(caseC, "omw-home");
  const binC = join(caseC, "bin");
  const customClaude = join(caseC, "custom-claude");
  await mkdir(join(homeC, ".agents/skills"), { recursive: true });
  await symlink(join(caseC, "missing-target"), join(homeC, ".agents/skills/oh-my-webbridge"));
  await mkdir(customClaude, { recursive: true });
  await writeFile(join(customClaude, ".claude.json"), "{}\n");

  await exec(
    "bash",
    ["docs/public/install.sh", "--from", release.fromDir, "--dir", binC, "--no-start"],
    {
      env: cleanEnv(homeC, configC, { CLAUDE_CONFIG_DIR: customClaude }),
      timeout: 60000,
    },
  );
  assert.equal((await stat(join(homeC, ".agents/skills/oh-my-webbridge/SKILL.md"))).isFile(), true);
  assert.equal((await stat(join(customClaude, "skills/oh-my-webbridge/SKILL.md"))).isFile(), true);
  assert.equal(await exists(join(homeC, ".claude/skills/oh-my-webbridge")), false);
});
