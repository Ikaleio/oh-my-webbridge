# Security Policy

## Supported versions

| Version   | Supported | Notes                                                           |
| --------- | --------- | --------------------------------------------------------------- |
| `0.6.x`   | Yes       | Active maintenance branch (`main`) and latest release           |
| `< 0.6.0` | No        | Update with `omw update` or download the latest release archive |

Auto-update skips breaking `major` releases by default while keeping compatible daemon updates current.

## Reporting a vulnerability

**GitHub Repository Private Vulnerability Reporting is the only accepted security reporting channel for oh-my-webbridge.**

- Open a private report via [GitHub Security Advisories](https://github.com/oh-my-webbridge/oh-my-webbridge/security/advisories/new).
- Do not open public GitHub Issues, Pull Requests, Discussions, or external messages for unpatched security vulnerabilities.
- We do not maintain an external PGP inbox or secondary security email channel.

Please include:

1. Affected component (`cmd/omw`, `internal/bridge`, `extension/src`, `sdk/`, `docs/`, or release workflows) and version/commit.
2. Clear reproduction steps or a minimal proof of concept.
3. Expected versus observed behavior and security impact (e.g., cross-origin access, daemon privilege escalation, hidden-DOM injection bypass).

Reports are triaged directly in the GitHub Advisory thread. Once a fix is verified, release fragments are tagged with `<!-- security -->` so `omw` prints an upgrade notice and GitHub publishes the coordinated advisory.

## Security model and scope

`oh-my-webbridge` isolates browser automation inside a user's local desktop profile with explicit boundaries:

- **Loopback HTTP/WebSocket control**: The Go daemon binds `127.0.0.1:17373`, enforces Bearer token authentication, and rejects requests carrying web `Origin` or unexpected `Host` headers.
- **Paired extension transport (`omw.v2`)**: The browser extension pairs via a one-time six-digit code (`omw pair`) and communicates over an authenticated, frame-bounded channel.
- **Tab scoping & visibility**: Automation runs in named session tab groups or explicitly borrowed tabs rather than detaching or exposing personal tabs, and displays an on-page activity frame, pointer, and amber toolbar badge while active.
- **Prompt-injection filtering**: `read_page` and `snapshot` strip hidden `aria-hidden`, `hidden`, `inert`, `opacity: 0`, `font-size: 0`, CSS-clipped, and negative off-screen elements.

Out of scope:

- Local processes already running under the same OS user account that can read user config files (`~/.config/oh-my-webbridge` / `%AppData%\oh-my-webbridge`).
- Intentional agent actions performed on sites the user explicitly authorized the session to automate, or upstream vulnerabilities in target websites or browser engines.
