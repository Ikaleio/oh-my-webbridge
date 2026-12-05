# Contributing to oh-my-webbridge

Contributions are welcome. Keep the core architecture small: a single static Go daemon (`cmd/omw`, `internal/`), browser extensions for Chrome and Firefox (`extension/`), the TypeScript SDK (`sdk/`), and the documentation site (`docs/`).

> **Security issues:** Do not open public issues or pull requests for vulnerabilities. Report security findings solely through [GitHub Private Vulnerability Reporting](https://github.com/oh-my-webbridge/oh-my-webbridge/security/advisories/new) (see [SECURITY.md](SECURITY.md)).

## Prerequisites

- **Go**: `1.27.3` or newer (the only external Go dependency is `github.com/coder/websocket`)
- **Node.js**: `24` or newer
- **pnpm**: `11` (install workspace dependencies with `pnpm install`)
- **Optional for E2E & packaging**: `CHROME_BIN` (Chrome / Chrome for Testing binary), `FIREFOX_BIN`, `tar`, and `zstd`

Detailed layout, extension page structure, and release mechanics are documented in [Development](https://oh-my-webbridge.github.io/en/development/).

## Setup and local build

```sh
pnpm install --frozen-lockfile
pnpm run build
go build -trimpath -ldflags='-s -w' -o dist/omw ./cmd/omw
```

`pnpm run build` compiles the Chrome MV3 bundle (`dist/extension`), Firefox MV3 bundle (`dist/extension-firefox`), extension UI (`extension/ui`), filter presets, and `dist/sdk.mjs`. Load `dist/extension` as an unpacked Chrome extension or `dist/extension-firefox` as a temporary Firefox add-on via `about:debugging`.

## Engineering guidelines

- **Tab ownership**: Browser actions act on owned session tabs or an explicitly borrowed tab, never arbitrary unrelated personal tabs.
- **Bounded work**: Keep queues, replay buffers, and wait windows bounded. Surface explicit error/fallback outcomes rather than silently retrying side effects after an uncertain browser state.
- **Documentation & translations**:
  - English (`docs/content/docs/*.mdx`, `extension/locales/en.json`) and Traditional Chinese (`*.zh-tw.mdx`, `zh-TW.json`) are hand-edited sources.
  - Run `pnpm run i18n` to generate Simplified Chinese (`zh-cn`) and Hong Kong / Macau (`zh-hk`, `zh-mo`) variants and format the results. Do not edit generated files directly.
  - Keep existing heading anchors (`[#anchor]`) intact across translations.
- **Media assets**: Documentation screenshots, diagrams, and demo clips live on the orphan `assets` branch (checked out into `docs/public/media/` during Pages builds) and are excluded from `main`.

## Changesets

Version numbers and release notes come from fragment files under `.changeset/` (never commit messages):

1. Any PR modifying user-facing or published inputs (Go sources, extension workers/UI, SDK, `skills/`, build/release workflows, or manifests) must include a new `.changeset/<change-name>.md` fragment. Pure test or internal doc edits may omit one.
2. Follow [`.changeset/README.md`](.changeset/README.md): set `patch`, `minor`, or `major` in front matter, summarize the user-visible outcome under an H1 heading, and link the PR inline once opened.
3. For security fixes, include `<!-- security -->` on its own line in the fragment body.

## Verification before opening a PR

Run the full local validation suite:

```sh
pnpm run check
pnpm run format:check
pnpm test
go vet ./...
go test -race ./...
pnpm run i18n:check
pnpm run release:check
```

If your changes touch documentation pages or components, also verify the static site build:

```sh
pnpm --filter @oh-my-webbridge/docs build
```

When browser behavior changes, run the real browser suites locally if binaries are available:

```sh
CHROME_BIN=/absolute/path/to/chrome pnpm run test:e2e
FIREFOX_BIN=/absolute/path/to/firefox pnpm run test:e2e:firefox
```

## Pull request workflow

1. Branch from `main` using a descriptive branch name and Conventional Commits (`feat:`, `fix:`, `docs:`, `chore:`, etc.).
2. Describe **Why**, **What changed**, and **Verification** in the PR body. Include exact test counts and platform coverage (or note skipped suites).
3. Preserve pushed commit history during review; append follow-up commits rather than force-pushing over reviewed history.

## License

By contributing, you agree that your contributions are licensed under the [Apache License 2.0](LICENSE).
