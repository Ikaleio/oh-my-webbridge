# Changelog

## [0.6.2](https://github.com/oh-my-webbridge/oh-my-webbridge/compare/v0.6.1...v0.6.2)

<!-- omw-release: {"breaking":false,"security":false} -->

### Improvements and fixes

#### Refresh bundled protection rules (2026-12-02 snapshot)

Update pinned official filter sources and their include closure. Existing installations change only after installing the reviewed release; runtime rule downloads remain disabled. Inspect the source hashes and browser smoke results before merging.

#### Tighten skill reference guidance and warn on unknown action args

Update `SKILL.md` to direct callers to `references/` before guessing action names or JSON keys, and surface upfront warnings in extension results, errors, and `omw call` stderr when unrecognized keys are passed in `args`. ([#111](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/111))

### Downloads

Choose the native archive for your operating system and CPU and verify it against `SHA256SUMS`. The install script downloads and verifies the archive for you: `curl -fsSL https://oh-my-webbridge.github.io/install.sh | bash` on macOS, Linux, WSL and Git Bash, or `irm https://oh-my-webbridge.github.io/install.ps1 | iex` in Windows PowerShell. Windows archives are `.zip` files that hold `bin/omw.exe`. macOS and Linux archives come as `.tar.gz` and as `.tar.zst` with zstd level 3. Load the extracted Chrome MV3 directory in Chrome. The agent kit includes the SDK and guide.

The release workflow submits `omw-0.6.2-chrome-mv3.zip` to the Chrome Web Store and the unsigned add-on to addons.mozilla.org; each store publishes the version after its review.

Firefox release builds install `omw-0.6.2-firefox-mv3-unsigned.xpi` permanently only after it is signed. For development, load the extracted Firefox MV3 directory as a temporary add-on in `about:debugging`. See [Firefox installation](https://oh-my-webbridge.github.io/en/firefox/#install).

Browser benchmarks report interface costs on a deterministic fixture; they do not establish real-site reliability. Platform acceptance and remaining differences are recorded in the repository.

## [0.6.1](https://github.com/oh-my-webbridge/oh-my-webbridge/compare/v0.6.0...v0.6.1)

<!-- omw-release: {"breaking":false,"security":false} -->

### Improvements and fixes

#### Install one canonical skill per agent client

The install scripts (`install.sh` and `install.ps1`) now install the agent skill once into `~/.agents/skills` (used directly by Codex and other Agent Skills clients), remove unmodified legacy duplicates under `~/.codex/skills`, and install into `~/.claude/skills` only when Claude Code is installed rather than whenever a `~/.claude` directory exists. `omw install-skill` and daemon skill refresh on update also resolve symlinked skill targets before locking, migrate tracked `~/.codex/skills` entries to `~/.agents/skills`, clean up unmodified duplicates, and deduplicate canonical paths in `skills.json`.

### Downloads

Choose the native archive for your operating system and CPU and verify it against `SHA256SUMS`. The install script downloads and verifies the archive for you: `curl -fsSL https://oh-my-webbridge.github.io/install.sh | bash` on macOS, Linux, WSL and Git Bash, or `irm https://oh-my-webbridge.github.io/install.ps1 | iex` in Windows PowerShell. Windows archives are `.zip` files that hold `bin/omw.exe`. macOS and Linux archives come as `.tar.gz` and as `.tar.zst` with zstd level 3. Load the extracted Chrome MV3 directory in Chrome. The agent kit includes the SDK and guide.

The release workflow submits `omw-0.6.1-chrome-mv3.zip` to the Chrome Web Store and the unsigned add-on to addons.mozilla.org; each store publishes the version after its review.

Firefox release builds install `omw-0.6.1-firefox-mv3-unsigned.xpi` permanently only after it is signed. For development, load the extracted Firefox MV3 directory as a temporary add-on in `about:debugging`. See [Firefox installation](https://oh-my-webbridge.github.io/en/firefox/#install).

Browser benchmarks report interface costs on a deterministic fixture; they do not establish real-site reliability. Platform acceptance and remaining differences are recorded in the repository.

## [0.6.0](https://github.com/oh-my-webbridge/oh-my-webbridge/compare/v0.5.0...v0.6.0)

<!-- omw-release: {"breaking":false,"security":true} -->

### Security fixes

#### Harden `read_page`, compact `snapshot`, cut action/overlay overhead, and add Track A/B/C benchmarks

<!-- security -->

`read_page` now walks rendered DOM and open Shadow DOM subtrees while stripping `aria-hidden="true"`, `hidden`, `inert`, `opacity: 0`, `font-size: 0`, `clip-path: inset(...)` / `clip: rect(0,0,0,0)` traps, clipped 1px boxes, and off-screen negative-coordinate elements across Chrome and Firefox without forcing geometry layout on static unclipped blocks (`0%` hidden canary exposure, [#100](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/100)). `snapshot` folds single-child `StaticText` containers in `compact: true` mode, uses short per-boot `@e` generation prefixes, accepts `maxLines` (`1..4000`) and `maxChars` (`256..192000`) budgets, and reuses tab metadata, cutting 2,000-row dense page wire tokens from 56,325 (`97.0%` recall) to 36,443 (`100.0%` row recall, [#101](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/101)). Activity-layer paints and `chrome.storage.session` writes deduplicate unchanged visual states (`1.79 ms` pooled Eval p50, `900.14 req/s` c16, [#102](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/102)), CSS/text/XPath locators and `fill` coalesce redundant CDP hops (`9.79 ms` Form p50, [#103](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/103)), and the Go daemon pools JSON reply buffers with explicit `Content-Length` headers and zero-allocation session validation (`17.36 MiB` peak PSS, [#104](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/104)).

The benchmark suite (`benchmarks/`) partitions 15 comparators into Track A (`agent-bridge`), Track B (`raw-engine`), and Track C (`compatibility-shim`), adds [Kimi Browser Extension](https://www.kimi.com/en/products/kimi-browser-extension), [OpenCode Browse](https://opencode.ai/product/browse), [Claude in Chrome](https://code.claude.com/docs/en/chrome) and [axiom.ai](https://axiom.ai/docs/developer-hub/api/), enforces `N >= 100` pooled sample gating for `p99` with hierarchical cross-round bootstrap 95% confidence intervals, samples Linux `/proc/<pid>/smaps_rollup` PSS/USS and `/proc/<pid>/stat` CPU ms/op, and includes layer-by-layer ablation (`benchmarks/ablation.mjs`), 6-panel 300-DPI matplotlib charts (`benchmarks/visualize.py`), and multi-turn closed-loop evaluation (`benchmarks/eval/`). ([#99](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/99))

#### Filter hidden CSS and ARIA prompt-injection traps in `read_page`

<!-- security -->

`read_page` now walks rendered DOM and open Shadow DOM subtrees in Chrome and Firefox while excluding `aria-hidden="true"`, `hidden`, `inert`, zero-opacity, zero-font-size, CSS-clipped (`clip-path: inset(...)` and `clip: rect(0,0,0,0)`), 1px overflow-clipped, and off-screen negative-coordinate elements without forcing layout geometry reads on static unclipped blocks. ([#100](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/100))

### New capabilities

#### Compact dense snapshots and add `maxLines` and `maxChars` budgets

`snapshot` with `compact: true` now folds single-text leaf containers (`paragraph`, `listitem`, `blockquote`, `caption`, `code`, `definition`, `term`, `time`, and `status`) onto one line, uses short per-boot `@e` generation prefixes instead of full Snowflake strings, accepts `maxLines` (`1..4000`) and `maxChars` (`256..192000`) output limits, and reuses the already-fetched tab metadata in Chrome. ([#101](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/101))

### Improvements and fixes

#### Coalesce selector resolution and target measurement in `onNode`, `point`, and `fill`

CSS, text, and XPath selectors now resolve directly to a remote `objectId` without bouncing through `DOM.describeNode` and `DOM.resolveNode`, pointer actions reuse that `objectId` for `DOM.getContentQuads`, and `fill` reports its own target rectangle inside the focus call instead of running two extra pre/post `onNode` measurements. ([#103](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/103))

#### Pool JSON reply buffers and replace session regex on `/command` hot path

The daemon now pools JSON response buffers with explicit `Content-Length` headers instead of chunked HTTP framing on every `/command` reply, avoids interface heap escapes when checking trailing JSON tokens, and validates session names with a zero-allocation ASCII/Unicode scan instead of a compiled regular expression. ([#104](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/104))

#### Deduplicate unchanged activity-layer paints and session storage writes

Concurrent and back-to-back non-element commands (`evaluate`, `read_page`, and `snapshot`) no longer re-inject the full activity-layer script or rewrite identical `controls` entries to `chrome.storage.session` when the tab's visual state has not changed within its lease window. ([#102](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/102))

#### Retry transient covered clicks and support `wait` `ms` and `timeoutMs`

Retries `elementFromPoint` within a bounded 300 ms window when an inline SPA reflow or transition briefly covers a click or hover target in Chrome and Firefox, caps `wait` steps to `args.timeoutMs` within the outer request deadline so slow waits report `wait_timeout` instead of `outcome_unknown`, and adds fixed-delay `wait` support via `args.ms`.

### Downloads

Choose the native archive for your operating system and CPU and verify it against `SHA256SUMS`. The install script downloads and verifies the archive for you: `curl -fsSL https://oh-my-webbridge.github.io/install.sh | bash` on macOS, Linux, WSL and Git Bash, or `irm https://oh-my-webbridge.github.io/install.ps1 | iex` in Windows PowerShell. Windows archives are `.zip` files that hold `bin/omw.exe`. macOS and Linux archives come as `.tar.gz` and as `.tar.zst` with zstd level 3. Load the extracted Chrome MV3 directory in Chrome. The agent kit includes the SDK and guide.

The release workflow submits `omw-0.6.0-chrome-mv3.zip` to the Chrome Web Store and the unsigned add-on to addons.mozilla.org; each store publishes the version after its review.

Firefox release builds install `omw-0.6.0-firefox-mv3-unsigned.xpi` permanently only after it is signed. For development, load the extracted Firefox MV3 directory as a temporary add-on in `about:debugging`. See [Firefox installation](https://oh-my-webbridge.github.io/en/firefox/#install).

Browser benchmarks report interface costs on a deterministic fixture; they do not establish real-site reliability. Platform acceptance and remaining differences are recorded in the repository.

## [0.5.0](https://github.com/oh-my-webbridge/oh-my-webbridge/compare/v0.4.1...v0.5.0)

<!-- omw-release: {"breaking":false,"security":false} -->

### New capabilities

#### Hot reload for adblock filter lists, daemon updates and installed skills

- **Opt-in adblock filter hot reload:** Added an **Adblock filter updates** toggle in extension settings (disabled by default) and `adblock` config flag. Once enabled, the daemon downloads and verifies `filters.bin` updates and notifies connected Chrome and Firefox extensions to fetch `/filters/payload`, verify SHA-256 and `FiltersEngine.deserialize`, persist into Cache API, and swap the active filtering engine.
- **Immediate daemon update trigger:** Added `POST /update`, `omw update --daemon`, and Unix `SIGHUP` support so a running daemon can check and apply updates immediately and restart once idle without waiting six hours.
- **Automatic skill refresh on daemon startup:** `omw install-skill` now tracks installed directories in `skills.json`, and newer daemon builds refresh existing tracked skills automatically at startup (or via `omw install-skill --refresh`).

#### Interact with controls on single-page apps

Locators prefer visible controls when labels repeat. Use `wait` with `idle: true` to wait for DOM and network activity to settle, and `snapshot` with `compact: true` to reduce repeated accessibility text in Chrome. Checked-state actions support ARIA toggles, and `select_option` can choose an option from a combobox. ([#92](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/92))

### Improvements and fixes

#### Check form actions before running a batch

A missing click target, fill value or wait condition now reports the failing step before earlier steps run. Chrome reports `restricted_tab` when it denies a debugger command after attachment. ([#92](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/92))

#### Keep element references when switching frames

Return to a frame to reuse references from its snapshot while the document and element are still present. Chrome allows a child frame's execution context to become ready within the command deadline. ([#92](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/92))

#### Retry toolbar indicator updates across Chrome worker restarts

Retries global toolbar icon updates once when Chrome reports a transient `No SW` state during extension service worker startup or teardown, and logs persisting `No SW` teardown errors as warnings.

#### Follow tab switches in batch idle waits and await combobox expansion

`batch` idle tracking now attaches to the active tab or frame across steps, `wait` with `idle` attaches its `MutationObserver` as soon as `documentElement` is ready, and Firefox `select_option` waits briefly for async ARIA combobox options after clicking.

### Downloads

Choose the native archive for your operating system and CPU and verify it against `SHA256SUMS`. The install script downloads and verifies the archive for you: `curl -fsSL https://oh-my-webbridge.github.io/install.sh | bash` on macOS, Linux, WSL and Git Bash, or `irm https://oh-my-webbridge.github.io/install.ps1 | iex` in Windows PowerShell. Windows archives are `.zip` files that hold `bin/omw.exe`. macOS and Linux archives come as `.tar.gz` and as `.tar.zst` with zstd level 3. Load the extracted Chrome MV3 directory in Chrome. The agent kit includes the SDK and guide.

The release workflow submits `omw-0.5.0-chrome-mv3.zip` to the Chrome Web Store and the unsigned add-on to addons.mozilla.org; each store publishes the version after its review.

Firefox release builds install `omw-0.5.0-firefox-mv3-unsigned.xpi` permanently only after it is signed. For development, load the extracted Firefox MV3 directory as a temporary add-on in `about:debugging`. See [Firefox installation](https://oh-my-webbridge.github.io/en/firefox/#install).

Browser benchmarks report interface costs on a deterministic fixture; they do not establish real-site reliability. Platform acceptance and remaining differences are recorded in the repository.

## [0.4.1](https://github.com/oh-my-webbridge/oh-my-webbridge/compare/v0.4.0...v0.4.1)

<!-- omw-release: {"breaking":false,"security":false} -->

### Improvements and fixes

#### Take turns refreshing the agent skill on every platform

`omw install-skill --refresh DIRECTORY` waits while another refresh of the same directory runs, through the lock file `DIRECTORY/.oh-my-webbridge.lock` beside the Skill, the same way on macOS, Linux and Windows. Native archives add the license texts of `github.com/gofrs/flock` and `golang.org/x/sys`, which the daemon includes for this lock. ([#82](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/82))

### Downloads

Choose the native archive for your operating system and CPU and verify it against `SHA256SUMS`. The install script downloads and verifies the archive for you: `curl -fsSL https://oh-my-webbridge.github.io/install.sh | bash` on macOS, Linux, WSL and Git Bash, or `irm https://oh-my-webbridge.github.io/install.ps1 | iex` in Windows PowerShell. Windows archives are `.zip` files that hold `bin/omw.exe`. macOS and Linux archives come as `.tar.gz` and as `.tar.zst` with zstd level 3. Load the extracted Chrome MV3 directory in Chrome. The agent kit includes the SDK and guide.

The release workflow submits `omw-0.4.1-chrome-mv3.zip` to the Chrome Web Store and the unsigned add-on to addons.mozilla.org; each store publishes the version after its review.

Firefox release builds install `omw-0.4.1-firefox-mv3-unsigned.xpi` permanently only after it is signed. For development, load the extracted Firefox MV3 directory as a temporary add-on in `about:debugging`. See [Firefox installation](https://oh-my-webbridge.github.io/en/firefox/#install).

Browser benchmarks report interface costs on a deterministic fixture; they do not establish real-site reliability. Platform acceptance and remaining differences are recorded in the repository.

## [0.4.0](https://github.com/oh-my-webbridge/oh-my-webbridge/compare/v0.3.1...v0.4.0)

<!-- omw-release: {"breaking":false,"security":false} -->

### New capabilities

#### Keep the daemon up to date

The daemon checks GitHub for releases 30 seconds after it starts and every six hours. It installs releases without breaking changes on its own: it verifies the archive against `SHA256SUMS` and the digest GitHub reports, replaces its binary and restarts once no command is in flight. Releases with breaking changes are not installed automatically; every `omw` command prints a reminder on stderr until you run `omw update`. A release with security fixes repeats a ⚠️ warning three times.

`OMW_UPDATE=notify` (or `"update": "notify"` in `config.json`) turns automatic installs into reminders, and `OMW_UPDATE=off` stops the checks. `omw update` installs the newest release and restarts the daemon; `omw update --check` only reports it. `omw doctor` shows the mode and the last check. ([#77](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/77))

#### Encrypt the extension connection

The connection between the daemon and each browser extension is encrypted. Pairing exchanges X25519 keys, and every connection runs a Noise KK handshake whose keys come from HKDF-SHA256, salted with the token. Frames travel as AES-256-GCM ciphertext with a sequence number per direction, so a replayed, reordered or forged frame closes the connection, and the token no longer crosses the socket.

Extensions paired before this release enroll a key in the encrypted handshake on their next connection, without sending the token; no new pairing is needed. `omw connection` prints the daemon and extension key fingerprints and the encryption of each connection, and the extension settings show the same fingerprints. The daemon keeps its key in `channel.json` in the configuration directory. ([#79](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/79))

#### Install with one command

`curl -fsSL https://oh-my-webbridge.github.io/install.sh | bash` on macOS, Linux, WSL and Git Bash, or `irm https://oh-my-webbridge.github.io/install.ps1 | iex` in Windows PowerShell, downloads the latest release, checks it against `SHA256SUMS`, installs `omw`, starts the daemon and installs the agent skill for the agents it finds. Running it again upgrades in place. `--service` (`-Service`) starts the daemon at login, and `--version`, `--dir`, `--no-start` and `--no-skill` adjust the install.

macOS and Linux releases also come as `.tar.gz`, which needs only `tar` to extract. ([#72](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/72))

#### Run the daemon on Windows

Releases include `omw-<version>-windows-amd64.zip` and `omw-<version>-windows-arm64.zip` with `bin/omw.exe`. `omw start` runs the daemon without a console window and keeps it running after the terminal or SSH session closes. `omw service install` adds a login entry under the user's Run key, which needs no administrator rights and opens no window, and starts the daemon at once.

`omw service uninstall` removes the login entry on macOS, Linux and Windows and stops the daemon. `omw serve --home DIR` selects the configuration directory like `OMW_HOME`. ([#70](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/70))

### Improvements and fixes

#### Refresh bundled protection rules (2026-11-24 snapshot)

Update pinned official filter sources and their include closure. Existing installations change only after installing the reviewed release; runtime rule downloads remain disabled. Inspect the source hashes and browser smoke results before merging.

#### Guide agents on Windows

The new Windows guide covers installation, the login entry and the shells agents use: WSL2 (recommended), Git Bash and Python 3, with JSON on stdin and path conversion for each. It warns against passing JSON arguments from PowerShell, which reach `omw` without their inner quotes. The agent skill carries a Windows section and the guide in its offline references. ([#74](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/74))

### Downloads

Choose the native archive for your operating system and CPU and verify it against `SHA256SUMS`. The install script downloads and verifies the archive for you: `curl -fsSL https://oh-my-webbridge.github.io/install.sh | bash` on macOS, Linux, WSL and Git Bash, or `irm https://oh-my-webbridge.github.io/install.ps1 | iex` in Windows PowerShell. Windows archives are `.zip` files that hold `bin/omw.exe`. macOS and Linux archives come as `.tar.gz` and as `.tar.zst` with zstd level 3. Load the extracted Chrome MV3 directory in Chrome. The agent kit includes the SDK and guide.

The release workflow submits `omw-0.4.0-chrome-mv3.zip` to the Chrome Web Store and the unsigned add-on to addons.mozilla.org; each store publishes the version after its review.

Firefox release builds install `omw-0.4.0-firefox-mv3-unsigned.xpi` permanently only after it is signed. For development, load the extracted Firefox MV3 directory as a temporary add-on in `about:debugging`. See [Firefox installation](https://oh-my-webbridge.github.io/en/firefox/#install).

Browser benchmarks report interface costs on a deterministic fixture; they do not establish real-site reliability. Platform acceptance and remaining differences are recorded in the repository.

## [0.3.1](https://github.com/oh-my-webbridge/oh-my-webbridge/compare/v0.3.0...v0.3.1)

### Improvements and fixes

#### Compare browser tools in two tables

The [comparison page](https://oh-my-webbridge.github.io/en/comparison/) starts with an overview of twelve tools and a capability table for the six closest ones.

#### Navigate browser tasks with the bundled agent skill

The skill shows how to open a page and get its text or interactive controls in one call. It covers browser and tab selection, checking the outcome of a failed action, and handing selected pages back to the user. It links directly to all seven release-matched offline references, including Firefox permissions, page presets and the native CDP connection for Playwright.

It also guides agents through superseded and loading records, shows how to check for a missing receipt and distinguishes batch validation errors from runtime failures after an earlier write.

### Downloads

Choose the native archive for macOS or Linux and your CPU. All release archives use `.tar.zst` with zstd level 3. Install zstd and verify `SHA256SUMS`, then extract with `zstd -dc archive.tar.zst | tar -xf - -C destination`. Load the extracted Chrome MV3 directory in Chrome. The agent kit includes the SDK and guide.

The release workflow submits `omw-0.3.1-chrome-mv3.zip` to the Chrome Web Store and the unsigned add-on to addons.mozilla.org; each store publishes the version after its review.

Firefox release builds install `omw-0.3.1-firefox-mv3-unsigned.xpi` permanently only after it is signed. For development, load the extracted Firefox MV3 directory as a temporary add-on in `about:debugging`. See [Firefox installation](https://oh-my-webbridge.github.io/en/firefox/#install).

Browser benchmarks report interface costs on a deterministic fixture; they do not establish real-site reliability. Platform acceptance and remaining differences are recorded in the repository.

## [0.3.0](https://github.com/oh-my-webbridge/oh-my-webbridge/compare/v0.2.2...v0.3.0)

### New capabilities

#### Borrow a designated background tab

Use `borrow_tab` with a full URL or tab ID to work in an existing page while keeping the user's focus. A borrowed page stays open when its session closes. ([#54](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/54))

#### Continue long page reads and inspect one accessibility subtree

Chrome and Firefox return completion and continuation fields with each page read. A snapshot can start at a selected element and issue references for just that subtree. ([#56](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/56))

#### Check for stable releases from the extension

Chrome and Firefox check the latest stable GitHub release and show when it is newer than the extension or daemon. You can turn off release checks in Settings. The popup also shows when the installed versions differ and can still connect. ([#57](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/57))

#### Read the installed action reference offline

The agent kit and `omw install-skill` include the matching CLI, SDK, browser, and error references. Run `omw install-skill --refresh DIRECTORY` after upgrading to refresh the bundled pages and keep your other files. Refresh checks for path conflicts before replacing files and restores the previous files if a replacement fails. ([#50](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/50))

#### Diagnose daemon and extension compatibility offline

Each browser reports its extension release separately from its engine version. Connection settings and CLI diagnostics identify compatible release differences, legacy peers, and incompatible wire protocols. ([#57](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/57))

#### Hand selected tabs back to the user

Choose which task pages to keep open or close with `release_tabs`. Kept task pages leave the session's tab group and can be claimed by another session. Commands continue in a remaining tab when the current tab is released. Partial cleanup reports individual failures for retry. ([#55](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/55))

### Improvements and fixes

#### Run benchmarks with updated browser comparators

The benchmark uses Playwright MCP 0.0.85, Chrome DevTools MCP 1.13.0, and Puppeteer 25.17.0. It starts the MCP servers through their npm executables and reports comparator versions from the dependency pins. ([#58](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/58))

#### Make browser action errors actionable

Batch validation names malformed steps, tab lookup errors identify the search scope, and explicit Chrome protected-page refusals return `restricted_tab`. ([#52](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/52))

#### Install the extension from either browser store

The installation guide links to the Chrome Web Store and Firefox Add-ons. The manual loading and self-distribution steps remain available under expandable sections.

#### Open Chrome task tabs in normal windows

New task tabs open in their group’s window or a normal Chrome window. New task windows explicitly use the normal window type, and Chrome creation and grouping failures name the failed operation. ([#53](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/53))

#### Report how far failed commands got

The daemon distinguishes commands cancelled before sending from commands that ended while waiting for a browser reply. The CLI includes the fault code in stderr and preserves the structured reply on stdout. ([#51](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/51))

#### Update dependencies for the extension build and browser tests

Refresh the packaged extension's build dependencies and run browser tests and benchmarks with Playwright Core 1.65.1. ([#59](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/59))

#### Update Fumadocs translations

The Simplified and Traditional Chinese documentation layouts use `@fumadocs/language` 0.2.19. ([#25](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/25))

#### Update the documentation MDX compiler

The documentation site compiles its pages with `fumadocs-mdx` 15.5.0. ([#26](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/26))

#### Update Next.js for the documentation site

The documentation site builds with Next.js 16.4.5, which includes upstream security fixes. ([#27](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/27))

#### Update extension animations

The extension uses Motion 14.10.1 for status and setup animations. This release includes fixes for exit animations. ([#28](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/28))

#### Refresh bundled protection rules (2026-11-10 snapshot)

Update pinned official filter sources and their include closure. Existing installations change only after installing the reviewed release; runtime rule downloads remain disabled. Inspect the source hashes and browser smoke results before merging.

### Downloads

Choose the native archive for macOS or Linux and your CPU. All release archives use `.tar.zst` with zstd level 3. Install zstd and verify `SHA256SUMS`, then extract with `zstd -dc archive.tar.zst | tar -xf - -C destination`. Load the extracted Chrome MV3 directory in Chrome. The agent kit includes the SDK and guide.

The release workflow submits `omw-0.3.0-chrome-mv3.zip` to the Chrome Web Store and the unsigned add-on to addons.mozilla.org; each store publishes the version after its review.

Firefox release builds install `omw-0.3.0-firefox-mv3-unsigned.xpi` permanently only after it is signed. For development, load the extracted Firefox MV3 directory as a temporary add-on in `about:debugging`. See [Firefox installation](https://oh-my-webbridge.github.io/en/firefox/#install).

Browser benchmarks report interface costs on a deterministic fixture; they do not establish real-site reliability. Platform acceptance and remaining differences are recorded in the repository.

## [0.2.2](https://github.com/oh-my-webbridge/oh-my-webbridge/compare/v0.2.1...v0.2.2)

### Improvements and fixes

#### Report each failure with the error code that describes it

Commands that fail report the code their documentation names, in Chrome and Firefox alike, so an agent can tell a retry from a check of the page.

- `wait` checks its condition at least once, also under a deadline of 500 ms or less. A check that is still running when the 500 ms reserve begins ends the wait with `wait_timeout`. An element that goes away during a check counts as not visible, and a document that has no body yet does not contain the text.
- A command for a tab that was closed fails with `tab_missing`. When the session's current tab closes other than by `close_tab`, the next page action without `tabId` fails with `no_tab`; after `close_tab`, the session continues in the tab it opened last, or else the tab it borrowed last. `close_session` finishes when one of its tabs has already closed; another failure keeps the session, so `close_session` can run again.
- A stale `@e` reference fails with `stale_ref`, and a selected frame that goes away during a command fails with `frame_unavailable`. In Chrome, a command cut off because the page navigated or the debugger detached fails with `outcome_unknown`.
- An element that refuses focus, a file or a value fails with `element_action_failed`, and an element without a box fails with `element_hidden`. A selector that does not parse, an unknown `get` property and an unknown `storage` cmd fail with `invalid_args`, and so do a URL, a download file name or a cookie that Firefox rejects. Page-script errors carry the exception message.
- In Firefox, a page action that meets a navigation of the tab fails with `outcome_unknown`, and `wait` keeps checking on the new page. Pages that Firefox protects from extensions return `restricted_tab`. An `evaluate` whose result cannot be returned, such as a DOM node, fails with `evaluation_failed` after the code ran.
- A failed `batch` step keeps its code, and the message starts with `batch step N of M (action):`.
- `outcome_unknown` messages name the cause: the deadline, `close_session`, a cancellation by the daemon or a closed connection. A command that `close_session` cancels while it waits in the queue says that it did not start.
- A screenshot or PDF `path` whose directory cannot be created or written, that appears while the artifact is saved, or that lies on a file system without hard links fails with `invalid_args`. An artifact over 100 MiB fails with `result_too_large`.
- A command for a browser that disconnects before the command is sent fails with `browser_offline`. An explicit `timeoutMs` outside 1 to 120000, including 0, fails with `invalid_request`, and the SDK rejects it before sending.
- `/json`, `/json/list` and `/devtools/page/{tabId}` answer with the HTTP status that `/command` uses for the error code. `omw serve` checks the `cdp` endpoint in `config.json` before it starts.

[PR #34](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/34)

#### Link the Firefox installation guide from the release notes

The Downloads section of each release's notes links the Firefox installation steps on the documentation site, [Firefox: Install](https://oh-my-webbridge.github.io/en/firefox/#install).

[PR #36](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/36)

#### Submit releases to addons.mozilla.org with the environment credentials

- The release workflow passes `AMO_JWT_ISSUER` and `AMO_JWT_SECRET` to the stores workflow, so the addons.mozilla.org job of a release reads them from the `addons-mozilla-org` environment. A release without them fails before it calls the store.
- A manual run of the stores workflow with a release tag, `gh workflow run stores.yml --ref main -f tag=v0.2.1`, submits that published GitHub Release from its tagged commit to the Chrome Web Store and addons.mozilla.org. Without a tag the run reads the status of each store.

[PR #33](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/33)

#### Report a wait that runs out of time, and set the deadline in omw call

- `wait` fails with `wait_timeout` (HTTP 408) when its condition has not held 500 ms before the request deadline. The page is unchanged, so the wait can be sent again with a longer deadline. A deadline reached during a poll had returned `browser_error` or `outcome_unknown` depending on timing.
- A command that the deadline or a cancellation stops while it waits between polls, for a frame selection or for a download returns `outcome_unknown` in Chrome. It had returned `browser_error` with the message `request cancelled` or `cancelled`.
- `omw call --timeout-ms N` sets the command deadline, 1 to 120000 milliseconds. Without the flag the deadline stays 30 seconds. Put `--` before a session name that starts with `-`.

[PR #32](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/32)

### Downloads

Choose the native archive for macOS or Linux and your CPU. All release archives use `.tar.zst` with zstd level 3. Install zstd and verify `SHA256SUMS`, then extract with `zstd -dc archive.tar.zst | tar -xf - -C destination`. Load the extracted Chrome MV3 directory in Chrome. The agent kit includes the SDK and guide.

The release workflow submits `omw-0.2.2-chrome-mv3.zip` to the Chrome Web Store and the unsigned add-on to addons.mozilla.org; each store publishes the version after its review.

Firefox release builds install `omw-0.2.2-firefox-mv3-unsigned.xpi` permanently only after it is signed. For development, load the extracted Firefox MV3 directory as a temporary add-on in `about:debugging`. See [Firefox installation](https://oh-my-webbridge.github.io/en/firefox/#install).

Browser benchmarks report interface costs on a deterministic fixture; they do not establish real-site reliability. Platform acceptance and remaining differences are recorded in the repository.

## [0.2.1](https://github.com/oh-my-webbridge/oh-my-webbridge/compare/v0.2.0...v0.2.1)

### Improvements and fixes

#### Submit each release to the Chrome Web Store and addons.mozilla.org

Each release has `omw-<version>-chrome-mv3.zip`, the package for the Chrome Web Store, next to the unsigned Firefox add-on. After the GitHub Release is published, the release workflow submits the Chrome package to the Chrome Web Store and the add-on with its source code to addons.mozilla.org. Each store publishes the version after its review.

[PR #19](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/19)

#### Report browser state after captures, released tabs and new debugger sessions

- Screenshots and PDFs leave out the activity layer for the whole capture. A capture that outlasted the 600 ms settle time after an action, or that overlapped the layer's 30-second renewal or a finished navigation, showed the session chip and the agent's pointer.
- A tab that a session released shows the current connection state in its toolbar icon and title. It kept the state from the moment of release until it navigated or closed.
- In Chrome, `upload` fails with `file_access_required` while "Allow access to file URLs" is off for the extension, which is the default for a Chrome Web Store installation. Turn it on in `chrome://extensions` to upload local files.
- In Chrome, a frame selection ends as lost when Chrome ends the tab's debugger session, for example after Cancel on the debugging bar or a restart of the extension's background. The next command fails once with `frame_unavailable` and later commands use the main frame; they ran in the main frame without a report.
- In Chrome, the next command on a task tab in a new debugger session applies the session's `emulate` settings again.
- In Chrome, a `network` recording stays with the frame selected at `start`. `detail` and `stop` reach it after another frame is selected.
- In Chrome, `find_tab`, `cdp_attach` and `list_targets` accept a tab whose first page is still loading.
- In Firefox, `cookies` and `download` use the cookie store of the tab, including the store of a container.
- In Firefox, `network` with `cmd: "start"` and `emulate` with `data` return `restricted_tab` without access to all websites, as `cookies` and `screenshot` do.
- In Firefox, a failed `download` keeps its own error when Firefox refuses to cancel the download.

[PR #29](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/29)

#### Publish a release when GitHub lists its new draft late

The release job waits up to 30 seconds for the release list to show the draft that it just created, before it uploads the assets. The 0.2.0 job had stopped when the list left out the new draft, and published the release on a rerun.

[PR #21](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/21)

### Downloads

Choose the native archive for macOS or Linux and your CPU. All release archives use `.tar.zst` with zstd level 3. Install zstd and verify `SHA256SUMS`, then extract with `zstd -dc archive.tar.zst | tar -xf - -C destination`. Load the extracted Chrome MV3 directory in Chrome. The agent kit includes the SDK and guide.

The release workflow submits `omw-0.2.1-chrome-mv3.zip` to the Chrome Web Store and the unsigned add-on to addons.mozilla.org; each store publishes the version after its review.

Firefox release builds install `omw-0.2.1-firefox-mv3-unsigned.xpi` permanently only after it is signed. For development, load the extracted Firefox MV3 directory as a temporary add-on in `about:debugging`. See [Firefox installation](https://github.com/oh-my-webbridge/oh-my-webbridge/blob/v0.2.1/docs/firefox.md#installation).

Browser benchmarks report interface costs on a deterministic fixture; they do not establish real-site reliability. Platform acceptance and remaining differences are recorded in the repository.

## [0.2.0](https://github.com/oh-my-webbridge/oh-my-webbridge/releases/tag/v0.2.0)

### New capabilities

#### Pair a browser with a code and show agent activity

omw is in developer preview and iterating rapidly. **THERE WILL BE COMPATIBILITY-BREAKING CHANGES.**

oh-my-webbridge is open source under the Apache License 2.0. Documentation is at [oh-my-webbridge.github.io](https://oh-my-webbridge.github.io) in English, Traditional Chinese (Taiwan, Hong Kong, Macau) and Simplified Chinese.

- Installing the extension opens a setup page. It waits for the daemon, then pairs the browser with the pairing code from `omw pair`. The daemon token can also be pasted under Settings, then Advanced, then Daemon token.
- The toolbar icon shows the connection state; its pointer turns amber on a tab an agent controls. While a session controls a tab, the page shows the session name, a soft edge glow during actions, a focus frame on the element being acted on and the agent's pointer with a tag that names the session. The pointer and its tag stay readable on light and dark pages. The favicon becomes the amber-pointer icon until the session releases the tab. In Settings, turn off "Show agent activity" under Pages.
- The popup shows the current tab's state and example prompts. The setup and settings pages share a side rail with navigation and a language menu.
- The extension interface is in English, Traditional Chinese (Taiwan, Hong Kong, Macau) and Simplified Chinese. It follows the browser language until another language is chosen in the language menu.
- The agent kit holds the SDK and the agent skill; the skill links to the online action reference.

#### Suggest prompts for the active tab in the popup

The popup holds one prompt that you can edit and copy, in place of four example tabs. It shows suggestions for the active tab in turn, a new one every six seconds: up to five that fit the page come first, then the ones for any page, out of 22. The popup picks them from the address and title of the tab and, on pages that the extension can access, from the page language, structured data, selected text and the number of tables, form fields, code blocks, videos, images and articles. These values stay in the popup. Each new suggestion fades in while two small stars flare at the corners of the prompt. The pointer or the focus on the prompt holds the current suggestion, and an edit keeps your text.

The Chrome extension asks for the `activeTab` and `scripting` permissions to read the page when you open the popup; the Firefox extension asks for `activeTab`.

[PR #18](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/18)

### Improvements and fixes

#### Find the user guide in every language from `llms.txt`

The `llms.txt` and `llms-full.txt` of each language are at `/md/<language code>/`, next to the Markdown copies of its pages; `/<language code>/llms.txt` and `/<language code>/llms-full.txt` are gone. `/llms.txt` lists the English pages. Every `llms.txt` starts with the site description and a `<tips>` block in English that links the index of each language and explains that a page keeps its path in every language. The agent skill links `/md/en/llms-full.txt`.

The Chinese pages call the site 使用手冊 (使用手册 in Simplified Chinese).

[PR #16](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/16)

#### Point agents at the Markdown copies of the documentation

`llms.txt` lists each documentation page by its Markdown copy at `/md/<language>/<page>/content.md`. Links between pages inside the Markdown copies and `llms-full.txt` lead to Markdown copies too, so an agent that follows them reads Markdown. The prompts that a page sends to an AI chat name its Markdown copy, and each page links it with `rel="alternate" type="text/markdown"` and links the `llms.txt` of its language with `rel="describedby"`.

[PR #14](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/14)

#### Name the agent skill in the example prompts

The example prompts in the popup and on the setup page start with `Use Skills: oh-my-webbridge` in English and `使用 Skills: oh-my-webbridge` in Chinese, which names the skill that the agent loads for the task.

#### Shorter IDs in replies and snapshots

The daemon and the extension issue 64-bit [Snowflake IDs](https://en.wikipedia.org/wiki/Snowflake_ID) in lowercase base 36, such as `uvwoyqsusjk`, in place of 32 hexadecimal characters: the `id` of each `/command` reply, the generation in snapshot references (`@e<generation>.<index>`), the names of screenshots and PDFs saved without a `path`, and the stream handle of `save_as_pdf`. Across the seven tokenizers in `benchmarks/ids`, a snapshot reference costs 8.1 tokens per line instead of 22.5. Clients that check IDs against 32 hexadecimal characters need to accept the new form.

[PR #17](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/17)

### Downloads

Choose the native archive for macOS or Linux and your CPU. All release archives use `.tar.zst` with zstd level 3. Install zstd and verify `SHA256SUMS`, then extract with `zstd -dc archive.tar.zst | tar -xf - -C destination`. Load the extracted Chrome MV3 directory in Chrome. The agent kit includes the SDK and guide.

Firefox release builds install `omw-0.2.0-firefox-mv3-unsigned.xpi` permanently only after it is signed. For development, load the extracted Firefox MV3 directory as a temporary add-on in `about:debugging`. See [Firefox installation](https://github.com/oh-my-webbridge/oh-my-webbridge/blob/v0.2.0/docs/firefox.md#installation).

Browser benchmarks report interface costs on a deterministic fixture; they do not establish real-site reliability. Platform acceptance and remaining differences are recorded in the repository.
