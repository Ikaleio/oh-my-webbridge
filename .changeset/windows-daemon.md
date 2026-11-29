---
"oh-my-webbridge": minor
---

# Run the daemon on Windows

Releases include `omw-<version>-windows-amd64.zip` and `omw-<version>-windows-arm64.zip` with `bin/omw.exe`. `omw start` runs the daemon without a console window and keeps it running after the terminal or SSH session closes. `omw service install` adds a login entry under the user's Run key, which needs no administrator rights and opens no window, and starts the daemon at once.

`omw service uninstall` removes the login entry on macOS, Linux and Windows and stops the daemon. `omw serve --home DIR` selects the configuration directory like `OMW_HOME`. ([#70](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/70))
