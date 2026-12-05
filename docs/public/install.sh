#!/usr/bin/env bash
# Installs the oh-my-webbridge daemon (omw) from a GitHub release.
#
#   curl -fsSL https://oh-my-webbridge.github.io/install.sh | bash
#   curl -fsSL https://oh-my-webbridge.github.io/install.sh | bash -s -- --service
#
# macOS and Linux get bin/omw. Git Bash on Windows and WSL get the Windows
# omw.exe, because the browser runs on Windows; WSL links ~/.local/bin/omw to
# it. Every download is checked against the release's SHA256SUMS.
set -euo pipefail

REPO="oh-my-webbridge/oh-my-webbridge"
VERSION="${OMW_VERSION:-}"
INSTALL_DIR="${OMW_INSTALL_DIR:-}"
FROM="${OMW_INSTALL_FROM:-}"
TARGET=""
START=1
SERVICE=0
SKILL=1

if [ -t 1 ]; then
  BOLD=$'\033[1m' GREEN=$'\033[32m' YELLOW=$'\033[33m' RED=$'\033[31m' RESET=$'\033[0m'
else
  BOLD="" GREEN="" YELLOW="" RED="" RESET=""
fi
step() { printf '%s==>%s %s\n' "$BOLD" "$RESET" "$*"; }
ok() { printf '%sok%s  %s\n' "$GREEN" "$RESET" "$*"; }
warn() { printf '%swarning:%s %s\n' "$YELLOW" "$RESET" "$*" >&2; }
die() {
  printf '%serror:%s %s\n' "$RED" "$RESET" "$*" >&2
  exit 1
}

usage() {
  cat <<'EOF'
Install the oh-my-webbridge daemon (omw).

  curl -fsSL https://oh-my-webbridge.github.io/install.sh | bash
  curl -fsSL https://oh-my-webbridge.github.io/install.sh | bash -s -- [options]

Options:
  --version X.Y.Z   Install this release instead of the latest one (OMW_VERSION).
  --dir DIR         Install the binary into DIR (OMW_INSTALL_DIR). Defaults:
                    ~/.local/bin on macOS and Linux, and
                    %LOCALAPPDATA%\Programs\oh-my-webbridge for Windows.
  --service         Start the daemon at login with "omw service install".
  --no-start        Do not start the daemon.
  --no-skill        Do not install the agent skill.
  --target T        linux, darwin or windows. Default: this system; WSL
                    installs the Windows binary for the browser on Windows.
  --from DIR|URL    Read release files from a directory or base URL instead of
                    the GitHub release (OMW_INSTALL_FROM).
  -h, --help        Show this help.

An existing installation is replaced in place: a running daemon is stopped,
the binary is swapped and the daemon starts again.
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --version) VERSION="${2:?--version needs a value}"; shift 2 ;;
    --version=*) VERSION="${1#*=}"; shift ;;
    --dir) INSTALL_DIR="${2:?--dir needs a value}"; shift 2 ;;
    --dir=*) INSTALL_DIR="${1#*=}"; shift ;;
    --from) FROM="${2:?--from needs a value}"; shift 2 ;;
    --from=*) FROM="${1#*=}"; shift ;;
    --target) TARGET="${2:?--target needs a value}"; shift 2 ;;
    --target=*) TARGET="${1#*=}"; shift ;;
    --service) SERVICE=1; shift ;;
    --no-start) START=0; shift ;;
    --no-skill) SKILL=0; shift ;;
    -h | --help) usage; exit 0 ;;
    *) usage >&2; die "unknown option: $1" ;;
  esac
done
VERSION="${VERSION#v}"

for tool in curl tar uname mktemp; do
  command -v "$tool" >/dev/null 2>&1 || die "$tool is required"
done

# ---- platform --------------------------------------------------------------

KERNEL="$(uname -s)"
WSL=0
case "$KERNEL" in
  Darwin) HOST=darwin ;;
  Linux)
    HOST=linux
    if [ -n "${WSL_DISTRO_NAME:-}" ] || grep -qi microsoft /proc/sys/kernel/osrelease 2>/dev/null; then WSL=1; fi
    ;;
  MINGW* | MSYS* | CYGWIN*) HOST=windows ;;
  *) die "unsupported system: $KERNEL" ;;
esac
if [ -z "$TARGET" ]; then
  TARGET="$HOST"
  if [ "$WSL" = 1 ]; then TARGET=windows; fi
fi
case "$TARGET" in
  linux | darwin | windows) ;;
  *) die "--target must be linux, darwin or windows" ;;
esac
if [ "$TARGET" = windows ] && [ "$HOST" = linux ] && [ "$WSL" = 0 ]; then
  die "the Windows binary can only be installed from Windows, Git Bash or WSL"
fi

case "$(uname -m)" in
  x86_64 | amd64) ARCH=amd64 ;;
  arm64 | aarch64) ARCH=arm64 ;;
  *) die "unsupported CPU: $(uname -m)" ;;
esac
# Git Bash on Windows on Arm can run as an x64 process; ask Windows instead.
if [ "$TARGET" = windows ]; then
  case "${PROCESSOR_ARCHITEW6432:-${PROCESSOR_ARCHITECTURE:-}}" in
    ARM64) ARCH=arm64 ;;
    AMD64) ARCH=amd64 ;;
  esac
fi

# windows_path converts a path of this shell to a Windows path; win_to_unix
# goes the other way.
windows_path() {
  if [ "$WSL" = 1 ]; then wslpath -w "$1"; elif command -v cygpath >/dev/null 2>&1; then cygpath -w "$1"; else printf '%s\n' "$1"; fi
}
unix_path() {
  if [ "$WSL" = 1 ]; then wslpath -u "$1"; elif command -v cygpath >/dev/null 2>&1; then cygpath -u "$1"; else printf '%s\n' "$1"; fi
}
# windows_env reads a variable of the Windows environment.
windows_env() {
  if [ "$WSL" = 1 ]; then
    (cd /mnt/c 2>/dev/null || cd /; cmd.exe /d /c "if defined $1 echo %$1%" 2>/dev/null) | tr -d '\r'
  else
    printenv "$1" 2>/dev/null || true
  fi
}

if [ "$TARGET" = windows ]; then
  BINARY=omw.exe
  ARCHIVE_EXT=zip
  if [ -z "$INSTALL_DIR" ]; then
    LOCALAPPDATA_WIN="$(windows_env LOCALAPPDATA)"
    [ -n "$LOCALAPPDATA_WIN" ] || die "LOCALAPPDATA is not set; pass --dir"
    INSTALL_DIR="$(unix_path "$LOCALAPPDATA_WIN")/Programs/oh-my-webbridge"
  fi
else
  BINARY=omw
  ARCHIVE_EXT=tar.gz
  INSTALL_DIR="${INSTALL_DIR:-$HOME/.local/bin}"
fi
if [ "$WSL" = 1 ]; then ok "platform: $TARGET/$ARCH (from WSL)"; else ok "platform: $TARGET/$ARCH"; fi

# ---- release ---------------------------------------------------------------

if [ -z "$VERSION" ] && [ -z "$FROM" ]; then
  step "finding the latest release"
  latest="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest")" ||
    die "cannot reach github.com"
  VERSION="${latest##*/v}"
fi
WORK="$(mktemp -d "${TMPDIR:-/tmp}/omw-install.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT

# fetch copies one release file into $WORK. GitHub downloads stay on HTTPS;
# a --from URL is used as given.
fetch() {
  if [ -n "$FROM" ] && [ -d "$FROM" ]; then
    cp "$FROM/$1" "$WORK/$1" || die "$FROM/$1 is missing"
  elif [ -n "$FROM" ]; then
    curl -fsSL --retry 3 --connect-timeout 15 -o "$WORK/$1" "$FROM/$1" || die "download failed: $FROM/$1"
  else
    curl -fsSL --proto '=https' --retry 3 --connect-timeout 15 -o "$WORK/$1" \
      "https://github.com/$REPO/releases/download/v$VERSION/$1" || die "download failed: $1 of release $VERSION"
  fi
}
if [ -z "$VERSION" ]; then
  fetch SHA256SUMS
  VERSION="$(sed -n "s/^[0-9a-f]\{64\}  omw-\([0-9][0-9.]*\)-$TARGET-$ARCH\.$ARCHIVE_EXT$/\1/p" "$WORK/SHA256SUMS" | head -n 1)"
  [ -n "$VERSION" ] || die "no $TARGET/$ARCH archive is listed in SHA256SUMS"
fi
case "$VERSION" in
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) die "unexpected release version: $VERSION" ;;
esac
ASSET="omw-$VERSION-$TARGET-$ARCH.$ARCHIVE_EXT"
step "downloading oh-my-webbridge $VERSION ($ASSET)"
[ -f "$WORK/SHA256SUMS" ] || fetch SHA256SUMS
fetch "$ASSET"

expected="$(awk -v name="$ASSET" '$2 == name { print $1 }' "$WORK/SHA256SUMS")"
[ -n "$expected" ] || die "$ASSET is not listed in SHA256SUMS"
if command -v sha256sum >/dev/null 2>&1; then
  actual="$(sha256sum "$WORK/$ASSET" | awk '{ print $1 }')"
elif command -v shasum >/dev/null 2>&1; then
  actual="$(shasum -a 256 "$WORK/$ASSET" | awk '{ print $1 }')"
else
  die "sha256sum or shasum is required to verify the download"
fi
[ "$actual" = "$expected" ] || die "checksum mismatch for $ASSET"
ok "checksum verified"

mkdir -p "$WORK/unpacked"
if [ "$ARCHIVE_EXT" = zip ]; then
  if command -v unzip >/dev/null 2>&1; then
    unzip -q "$WORK/$ASSET" -d "$WORK/unpacked"
  elif command -v bsdtar >/dev/null 2>&1; then
    bsdtar -xf "$WORK/$ASSET" -C "$WORK/unpacked"
  elif command -v python3 >/dev/null 2>&1; then
    python3 -m zipfile -e "$WORK/$ASSET" "$WORK/unpacked"
  elif [ "$WSL" = 1 ] && command -v tar.exe >/dev/null 2>&1; then
    tar.exe -xf "$(wslpath -w "$WORK/$ASSET")" -C "$(wslpath -w "$WORK/unpacked")"
  else
    die "unzip, bsdtar or python3 is required to extract $ASSET"
  fi
else
  tar -xzf "$WORK/$ASSET" -C "$WORK/unpacked"
fi
[ -f "$WORK/unpacked/bin/$BINARY" ] || die "$ASSET has no bin/$BINARY"

# ---- install ---------------------------------------------------------------

mkdir -p "$INSTALL_DIR"
DEST="$INSTALL_DIR/$BINARY"
# A running daemon is stopped first: Windows cannot replace a running
# executable, and a restarted daemon then runs the new release.
if [ -x "$DEST" ] && "$DEST" status >/dev/null 2>&1; then
  step "stopping the running daemon"
  "$DEST" stop >/dev/null 2>&1 || true
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    "$DEST" status >/dev/null 2>&1 || break
    sleep 0.5
  done
fi
cp "$WORK/unpacked/bin/$BINARY" "$WORK/$BINARY.new"
chmod 755 "$WORK/$BINARY.new"
installed=0
for _ in 1 2 3 4 5 6 7 8 9 10; do
  if mv -f "$WORK/$BINARY.new" "$DEST" 2>/dev/null; then installed=1; break; fi
  sleep 0.5
done
[ "$installed" = 1 ] || die "cannot replace $DEST; stop the program that uses it and run the installer again"
"$DEST" version >/dev/null || die "$DEST does not run on this system"
ok "installed $DEST ($("$DEST" version))"

if [ "$WSL" = 1 ] && [ "$TARGET" = windows ]; then
  mkdir -p "$HOME/.local/bin"
  ln -sf "$DEST" "$HOME/.local/bin/omw"
  ok "linked ~/.local/bin/omw to the Windows binary"
fi

# The Windows user Path receives the install directory, so new terminals,
# WSL sessions and Python find omw.exe.
if [ "$TARGET" = windows ]; then
  entry="$(windows_path "$INSTALL_DIR")"
  # shellcheck disable=SC2016 # PowerShell expands these variables.
  if path_result="$(OMW_PATH_ENTRY="$entry" WSLENV="${WSLENV:+$WSLENV:}OMW_PATH_ENTRY" \
    powershell.exe -NoProfile -NonInteractive -Command '
      $ErrorActionPreference = "Stop"
      $entry = $env:OMW_PATH_ENTRY
      $path = [Environment]::GetEnvironmentVariable("Path", "User")
      $parts = @(if ($path) { $path -split ";" | Where-Object { $_ } })
      if ($parts -notcontains $entry) {
        [Environment]::SetEnvironmentVariable("Path", (($parts + $entry) -join ";"), "User")
        "added"
      }' 2>&1)"; then
    case "$path_result" in
      *added*) ok "added $entry to the Windows user Path" ;;
    esac
  else
    warn "could not add $entry to the Windows user Path: $(printf '%s' "$path_result" | tr -d '\r' | tail -n 1)"
    warn "add it under Settings > System > About > Advanced system settings > Environment Variables"
  fi
fi

# ---- start -----------------------------------------------------------------

login_entry() {
  case "$TARGET" in
    darwin) [ -f "$HOME/Library/LaunchAgents/app.oh-my-webbridge.plist" ] ;;
    linux) [ -f "${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user/oh-my-webbridge.service" ] ;;
    windows) MSYS_NO_PATHCONV=1 reg.exe query 'HKCU\Software\Microsoft\Windows\CurrentVersion\Run' /v oh-my-webbridge >/dev/null 2>&1 ;;
  esac
}
if [ "$SERVICE" = 1 ] || { [ "$START" = 1 ] && login_entry; }; then
  step "registering the login entry"
  "$DEST" service install
elif [ "$START" = 1 ]; then
  step "starting the daemon"
  "$DEST" start
fi

# ---- skill -----------------------------------------------------------------

claude_config_dir() {
  local dir="${CLAUDE_CONFIG_DIR:-$HOME/.claude}"
  if [ "$TARGET" = windows ] && [ "$WSL" = 0 ] && [ -n "${CLAUDE_CONFIG_DIR:-}" ]; then
    dir="$(unix_path "$CLAUDE_CONFIG_DIR")"
  fi
  printf '%s\n' "$dir"
}

has_claude_code() {
  local claude_dir
  claude_dir="$(claude_config_dir)"
  if command -v claude >/dev/null 2>&1; then return 0; fi
  for bin in \
    "$HOME/.local/bin/claude" \
    "$HOME/.local/bin/claude.exe" \
    "$claude_dir/local/claude" \
    "$claude_dir/local/claude.exe" \
    "$HOME/.claude/local/claude" \
    "$HOME/.claude/local/claude.exe" \
    "$HOME/.bun/bin/claude" \
    "$HOME/.bun/bin/claude.exe" \
    "$HOME/.npm-global/bin/claude" \
    "$HOME/.npm-global/bin/claude.cmd"; do
    [ -x "$bin" ] && return 0
  done
  if [ "$TARGET" = windows ] && [ "$WSL" = 0 ]; then
    local win_local win_appdata win_profile
    win_local="$(windows_env LOCALAPPDATA)"
    win_appdata="$(windows_env APPDATA)"
    win_profile="$(windows_env USERPROFILE)"
    for win_bin in \
      "${win_local:+$(unix_path "$win_local")/Programs/claude/claude.exe}" \
      "${win_appdata:+$(unix_path "$win_appdata")/npm/claude.cmd}" \
      "${win_profile:+$(unix_path "$win_profile")/.local/bin/claude.exe}" \
      "${win_profile:+$(unix_path "$win_profile")/.claude/local/claude.exe}" \
      "${win_profile:+$(unix_path "$win_profile")/.bun/bin/claude.exe}"; do
      [ -n "$win_bin" ] && [ -e "$win_bin" ] && return 0
    done
  fi
  if [ -d "$claude_dir" ] && { [ -f "$HOME/.claude.json" ] || [ -f "$claude_dir/.claude.json" ]; }; then return 0; fi
  for ext in \
    "$HOME/.vscode/extensions"/anthropic.claude-code-* \
    "$HOME/.vscode-insiders/extensions"/anthropic.claude-code-* \
    "$HOME/.cursor/extensions"/anthropic.claude-code-* \
    "$HOME/.windsurf/extensions"/anthropic.claude-code-*; do
    [ -e "$ext" ] && return 0
  done
  return 1
}

same_dir() {
  [ -d "$1" ] && [ -d "$2" ] || return 1
  [ "$(cd "$1" 2>/dev/null && pwd -P)" = "$(cd "$2" 2>/dev/null && pwd -P)" ]
}

cleanup_legacy_codex_skill() {
  local codex_skills="$1"
  local codex_skill="$codex_skills/oh-my-webbridge"
  if [ -L "$codex_skill" ]; then
    rm -f "$codex_skill"
    rm -f "$codex_skills/.oh-my-webbridge.lock"
    ok "removed duplicate agent skill link in $codex_skill (Codex reads $HOME/.agents/skills)"
    return 0
  fi
  [ -d "$codex_skill" ] || return 0
  local extra extra_dirs
  extra="$(find "$codex_skill" \( -type f -o -type l \) \
    ! -path "$codex_skill/SKILL.md" \
    ! -path "$codex_skill/references/*.mdx" \
    ! -name '.DS_Store' ! -name 'Thumbs.db' 2>/dev/null | head -n 1)"
  extra_dirs="$(find "$codex_skill" -mindepth 1 -type d \
    ! -path "$codex_skill/references" \
    ! -path "$codex_skill/references/*" 2>/dev/null | head -n 1)"
  if [ -f "$codex_skill/SKILL.md" ] && grep -q 'oh-my-webbridge' "$codex_skill/SKILL.md" 2>/dev/null && [ -z "$extra" ] && [ -z "$extra_dirs" ]; then
    rm -rf "$codex_skill"
    rm -f "$codex_skills/.oh-my-webbridge.lock"
    ok "removed duplicate agent skill in $codex_skill (Codex reads $HOME/.agents/skills)"
    return 0
  fi
  warn "kept $codex_skill because it has custom files; remove it so Codex does not list oh-my-webbridge twice"
  return 1
}

if [ "$SKILL" = 1 ]; then
  canonical_dir="$HOME/.agents/skills"
  dirs=("$canonical_dir")
  if has_claude_code; then
    dirs+=("$(claude_config_dir)/skills")
  fi
  canonical_ok=0
  for dir in "${dirs[@]}"; do
    if [ "$dir" != "$canonical_dir" ] && same_dir "$dir/oh-my-webbridge" "$canonical_dir/oh-my-webbridge"; then
      continue
    fi
    if [ -L "$dir/oh-my-webbridge" ] && [ ! -e "$dir/oh-my-webbridge" ]; then
      rm -f "$dir/oh-my-webbridge"
    fi
    target="$dir"
    [ "$TARGET" = windows ] && target="$(windows_path "$dir")"
    # macOS bash 3.2 treats an empty array as unset under set -u.
    refresh=""
    [ -d "$dir/oh-my-webbridge" ] && refresh=--refresh
    if "$DEST" install-skill ${refresh:+"$refresh"} "$target" >/dev/null; then
      ok "agent skill in $dir/oh-my-webbridge"
      [ "$dir" = "$canonical_dir" ] && canonical_ok=1
    else
      warn "could not install the agent skill into $dir"
    fi
  done
  if [ "$canonical_ok" = 1 ]; then
    pruned=0
    for codex_home in "$HOME/.codex" "${CODEX_HOME:-}"; do
      [ -n "$codex_home" ] || continue
      if [ "$TARGET" = windows ] && [ "$WSL" = 0 ] && [ "$codex_home" != "$HOME/.codex" ]; then
        codex_home="$(unix_path "$codex_home")"
      fi
      codex_skills="$codex_home/skills"
      if [ -e "$codex_skills/oh-my-webbridge" ] || [ -L "$codex_skills/oh-my-webbridge" ]; then
        if ! same_dir "$codex_skills" "$canonical_dir"; then
          if cleanup_legacy_codex_skill "$codex_skills"; then
            pruned=1
          fi
        fi
      fi
    done
    [ "$pruned" = 1 ] && { "$DEST" install-skill --refresh >/dev/null 2>&1 || true; }
  fi
fi

# ---- next steps ------------------------------------------------------------

case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *)
    if [ "$TARGET" != windows ]; then
      warn "$INSTALL_DIR is not on PATH; add it in your shell profile:"
      # shellcheck disable=SC2016 # $PATH is for the user's profile.
      printf '    export PATH="%s:$PATH"\n' "$INSTALL_DIR" >&2
    fi
    ;;
esac
cat <<EOF

${GREEN}oh-my-webbridge $VERSION is installed.${RESET}

Next:
  1. Add the extension: https://chromewebstore.google.com/detail/gfhmonnkmdapbocacedanaplhgkofebi
     or https://addons.mozilla.org/firefox/addon/oh-my-webbridge/
  2. Run "omw pair" and type the code into the extension's setup page.
  3. Check with "omw doctor".
EOF
if [ "$TARGET" = windows ]; then
  cat <<'EOF'

Agents on Windows: run omw from WSL2 or Git Bash, or call it from a Python
script with the JSON arguments on stdin ("omw call SESSION ACTION -").
Do not pass JSON through PowerShell arguments. Guide:
https://oh-my-webbridge.github.io/en/windows/
EOF
fi
