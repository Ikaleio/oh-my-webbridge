## Why

<!-- Problem statement, bug root cause, or capability motivation. -->

## What changed

<!-- Concrete mechanism, scope limits, and affected files/components. -->

## Verification

<!-- Commands run and observed results (unit, race, e2e, docs build). -->

- [ ] `pnpm run check` and `pnpm run format:check`
- [ ] `pnpm test` and `go test -race ./...` and `go vet ./...`
- [ ] Added a `.changeset/*.md` fragment (required for published code, build, or release changes)
- [ ] Ran `pnpm run i18n` and `pnpm run i18n:check` (required for `docs/` or `extension/locales/` changes)
