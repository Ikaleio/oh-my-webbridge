import { execFile } from "node:child_process";
import { promisify } from "node:util";
import { mkdir, cp, rm, readFile, writeFile, readdir, stat } from "node:fs/promises";
import { resolve, join, relative, sep } from "node:path";
import { createHash } from "node:crypto";
import { zipSync } from "fflate";
import { packTarGz, packTarZst } from "./archive.mjs";
const exec = promisify(execFile);
const version = JSON.parse(await readFile("package.json", "utf8")).version;
if (!/^\d+\.\d+\.\d+$/u.test(version)) throw Error("expected stable semver");
const directory = resolve("dist/release");
await rm(directory, { recursive: true, force: true });
await mkdir(directory, { recursive: true });
const staging = resolve("dist/release-staging");
await rm(staging, { recursive: true, force: true });
await mkdir(staging, { recursive: true });
const goRoot = (await exec("go", ["env", "GOROOT"])).stdout.trim();
await mkdir(join(staging, "licenses"), { recursive: true });
// The Go modules compiled into omw, with the license file each one ships.
for (const [path, license, name] of [
  ["github.com/coder/websocket", "LICENSE.txt", "coder-websocket.txt"],
  ["github.com/gofrs/flock", "LICENSE", "gofrs-flock.txt"],
  ["golang.org/x/sys", "LICENSE", "golang-x-sys.txt"],
]) {
  const module = JSON.parse((await exec("go", ["mod", "download", "-json", path])).stdout);
  await cp(join(module.Dir, license), join(staging, "licenses", name));
}
await cp(join(goRoot, "LICENSE"), join(staging, "licenses", "go.txt"));
for (const file of ["README.md", "LICENSE", "NOTICE", "THIRD_PARTY.md"])
  await cp(file, join(staging, file));
// Zip entries use "/" separators on every platform and are sorted for a
// stable listing.
async function zipDirectory(source, target, entries = ["."]) {
  const files = {};
  for (const top of entries) {
    const path = join(source, top);
    const names = (await stat(path)).isDirectory()
      ? (await readdir(path, { recursive: true, withFileTypes: true }))
          .filter((e) => e.isFile())
          .map((e) => relative(source, join(e.parentPath, e.name)))
      : [top];
    for (const name of names) files[name.split(sep).join("/")] = await readFile(join(source, name));
  }
  const sorted = Object.fromEntries(Object.entries(files).sort(([a], [b]) => a.localeCompare(b)));
  await writeFile(target, zipSync(sorted));
}
const nativeEntries = ["bin", "licenses", "README.md", "LICENSE", "NOTICE", "THIRD_PARTY.md"];
// macOS and Linux archives hold bin/omw, as .tar.zst and as .tar.gz for the
// install script; Windows archives are zip files, which Windows extracts
// without extra tools, and hold bin/omw.exe.
for (const GOOS of ["darwin", "linux", "windows"])
  for (const GOARCH of ["arm64", "amd64"]) {
    await rm(join(staging, "bin"), { recursive: true, force: true });
    await mkdir(join(staging, "bin"), { recursive: true });
    const binary = GOOS === "windows" ? "omw.exe" : "omw";
    await exec(
      "go",
      [
        "build",
        "-trimpath",
        "-buildvcs=false",
        "-ldflags=-s -w",
        "-o",
        join(staging, "bin", binary),
        "./cmd/omw",
      ],
      { env: { ...process.env, CGO_ENABLED: "0", GOOS, GOARCH } },
    );
    const name = `omw-${version}-${GOOS}-${GOARCH}`;
    if (GOOS === "windows")
      await zipDirectory(staging, join(directory, `${name}.zip`), nativeEntries);
    else {
      await packTarZst(join(directory, `${name}.tar.zst`), staging, nativeEntries);
      await packTarGz(join(directory, `${name}.tar.gz`), staging, nativeEntries);
    }
  }
await rm(join(staging, "bin"), { recursive: true, force: true });
// The store packages keep manifest.json at the archive root, the layout the
// Chrome Web Store, Firefox and AMO signing read.
const zipExtension = (source, target) => zipDirectory(source, target);
const chrome = "dist/extension";
await packTarZst(join(directory, `omw-${version}-chrome-mv3.tar.zst`), chrome, ["."]);
await zipExtension(chrome, join(directory, `omw-${version}-chrome-mv3.zip`));
const firefox = "dist/extension-firefox";
await packTarZst(join(directory, `omw-${version}-firefox-mv3.tar.zst`), firefox, ["."]);
await zipExtension(firefox, join(directory, `omw-${version}-firefox-mv3-unsigned.xpi`));
const kit = join(staging, "agent-kit");
await mkdir(kit, { recursive: true });
await cp("dist/sdk.mjs", join(kit, "sdk.mjs"));
await exec("go", ["run", "./cmd/omw", "install-skill", join(kit, "skills")]);
await packTarZst(join(directory, `omw-${version}-agent-kit.tar.zst`), kit, ["."]);
const benchmark = process.env.OMW_RELEASE_BENCHMARK;
if (benchmark) {
  await cp(join(benchmark, "report.md"), join(directory, `omw-${version}-benchmark.md`));
  await packTarZst(join(directory, `omw-${version}-benchmark-raw.tar.zst`), benchmark, ["."]);
}
await writeFile(
  join(directory, "provenance.json"),
  JSON.stringify(
    {
      schema: 1,
      version,
      commit: (await exec("git", ["rev-parse", "HEAD"])).stdout.trim(),
      node: process.version,
      go: (await exec("go", ["version"])).stdout.trim(),
      archive: {
        format: "tar.zst",
        level: 3,
        threads: 1,
        zstd: (await exec("zstd", ["--version"])).stdout.trim(),
      },
      filterSources: JSON.parse(await readFile("third_party/filters/sources.lock.json", "utf8")),
      filterBuild: JSON.parse(await readFile("dist/extension/filter-report.json", "utf8")),
      benchmarkIncluded: Boolean(benchmark),
    },
    null,
    2,
  ) + "\n",
);
const sums = [];
for (const file of (await readdir(directory)).sort())
  sums.push(
    `${createHash("sha256")
      .update(await readFile(join(directory, file)))
      .digest("hex")}  ${file}`,
  );
await writeFile(join(directory, "SHA256SUMS"), sums.join("\n") + "\n");
await rm(staging, { recursive: true, force: true });
console.log(`Packaged ${version}: ${sums.length} checksummed files`);
