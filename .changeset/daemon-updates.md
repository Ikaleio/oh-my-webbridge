---
"oh-my-webbridge": minor
---

# Keep the daemon up to date

The daemon checks GitHub for releases 30 seconds after it starts and every six hours. It installs releases without breaking changes on its own: it verifies the archive against `SHA256SUMS` and the digest GitHub reports, replaces its binary and restarts once no command is in flight. Releases with breaking changes are not installed automatically; every `omw` command prints a reminder on stderr until you run `omw update`. A release with security fixes repeats a ⚠️ warning three times.

`OMW_UPDATE=notify` (or `"update": "notify"` in `config.json`) turns automatic installs into reminders, and `OMW_UPDATE=off` stops the checks. `omw update` installs the newest release and restarts the daemon; `omw update --check` only reports it. `omw doctor` shows the mode and the last check. ([#77](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/77))
