---
"oh-my-webbridge": patch
---

# Install one canonical skill per agent client

The install scripts (`install.sh` and `install.ps1`) now install the agent skill once into `~/.agents/skills` (used directly by Codex and other Agent Skills clients), remove unmodified legacy duplicates under `~/.codex/skills`, and install into `~/.claude/skills` only when Claude Code is installed rather than whenever a `~/.claude` directory exists. `omw install-skill` and daemon skill refresh on update also resolve symlinked skill targets before locking, migrate tracked `~/.codex/skills` entries to `~/.agents/skills`, clean up unmodified duplicates, and deduplicate canonical paths in `skills.json`.
