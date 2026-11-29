---
"oh-my-webbridge": minor
---

# Install with one command

`curl -fsSL https://oh-my-webbridge.github.io/install.sh | bash` on macOS, Linux, WSL and Git Bash, or `irm https://oh-my-webbridge.github.io/install.ps1 | iex` in Windows PowerShell, downloads the latest release, checks it against `SHA256SUMS`, installs `omw`, starts the daemon and installs the agent skill for the agents it finds. Running it again upgrades in place. `--service` (`-Service`) starts the daemon at login, and `--version`, `--dir`, `--no-start` and `--no-skill` adjust the install.

macOS and Linux releases also come as `.tar.gz`, which needs only `tar` to extract. ([#72](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/72))
