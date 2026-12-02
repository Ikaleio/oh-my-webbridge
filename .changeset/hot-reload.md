---
"oh-my-webbridge": minor
---

# Hot reload for adblock filter lists, daemon updates and installed skills

- **Opt-in adblock filter hot reload:** Added an **Adblock filter updates** toggle in extension settings (disabled by default) and `adblock` config flag. Once enabled, the daemon downloads and verifies `filters.bin` updates and notifies connected Chrome and Firefox extensions to fetch `/filters/payload`, verify SHA-256 and `FiltersEngine.deserialize`, persist into Cache API, and swap the active filtering engine.
- **Immediate daemon update trigger:** Added `POST /update`, `omw update --daemon`, and Unix `SIGHUP` support so a running daemon can check and apply updates immediately and restart once idle without waiting six hours.
- **Automatic skill refresh on daemon startup:** `omw install-skill` now tracks installed directories in `skills.json`, and newer daemon builds refresh existing tracked skills automatically at startup (or via `omw install-skill --refresh`).
