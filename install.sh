#!/bin/sh
# Installs minibird, Firebird SQL as a single executable.
#
#   curl -fsSL https://raw.githubusercontent.com/mariuz/minibird/main/install.sh | sh
#
# Environment:
#   MINIBIRD_VERSION      release to install, e.g. v0.3.0 (default: the latest)
#   MINIBIRD_INSTALL_DIR  where to put the binary (default: ~/.local/bin, or
#                         /usr/local/bin when run as root)
#
# Works on Linux, macOS and Windows (Git Bash / MSYS2). It downloads the
# release binary for this system, checks it against the release's SHA256SUMS
# and installs it as "minibird". Later updates: "minibird update".
set -eu

REPO="mariuz/minibird"
VERSION="${MINIBIRD_VERSION:-latest}"

say() { printf '%s\n' "$*"; }
die() { printf 'minibird install: %s\n' "$*" >&2; exit 1; }

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=macos ;;
  MINGW* | MSYS* | CYGWIN*) os=windows ;;
  *) die "unsupported system: $(uname -s)" ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=x64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) die "unsupported CPU: $(uname -m)" ;;
esac
if [ "$os" = macos ] && [ "$arch" = x64 ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = 1 ]; then
  arch=arm64 # a shell running under Rosetta on Apple Silicon
fi
exe=""
if [ "$os" = windows ]; then
  if [ "$arch" = arm64 ]; then
    say "Windows on arm64: installing the x64 build, which Windows runs under emulation."
    arch=x64
  fi
  exe=".exe"
fi
asset="minibird-$os-$arch$exe"

if [ "$os" = linux ] && command -v ldd >/dev/null 2>&1; then
  glibc="$(ldd --version 2>&1 | head -n 1 | grep -oE '[0-9]+\.[0-9]+$' || true)"
  if [ -n "$glibc" ]; then
    major="${glibc%%.*}"
    minor="${glibc#*.}"
    if [ "$major" -lt 2 ] || { [ "$major" -eq 2 ] && [ "$minor" -lt 35 ]; }; then
      say "Warning: glibc $glibc found; minibird's Firebird needs 2.35 or newer."
    fi
  elif ldd --version 2>&1 | grep -qi musl; then
    say "Warning: musl libc found; minibird's Firebird needs glibc 2.35 or newer."
  fi
fi

if [ -n "${MINIBIRD_INSTALL_DIR:-}" ]; then
  dir="$MINIBIRD_INSTALL_DIR"
elif [ "$(id -u 2>/dev/null || echo 1)" = 0 ] && [ "$os" != windows ]; then
  dir=/usr/local/bin
else
  dir="$HOME/.local/bin"
fi

releases="${MINIBIRD_RELEASES_URL:-https://github.com/$REPO/releases}"
if [ "$VERSION" = latest ]; then
  base="$releases/latest/download"
else
  case "$VERSION" in v*) ;; *) VERSION="v$VERSION" ;; esac
  base="$releases/download/$VERSION"
fi

if command -v curl >/dev/null 2>&1; then
  get() { curl -fsSL --retry 3 -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
  get() { wget -q -O "$2" "$1"; }
else
  die "needs curl or wget"
fi

tmp="$(mktemp -d 2>/dev/null || mktemp -d -t minibird)"
trap 'rm -rf "$tmp"' EXIT INT TERM

say "Downloading $asset ($VERSION)"
get "$base/$asset" "$tmp/$asset" || die "download failed: $base/$asset"

if get "$base/SHA256SUMS" "$tmp/SHA256SUMS" 2>/dev/null; then
  want="$(awk -v f="$asset" '$2 == f || $2 == "*" f { print $1 }' "$tmp/SHA256SUMS")"
  [ -n "$want" ] || die "SHA256SUMS has no $asset"
  if command -v sha256sum >/dev/null 2>&1; then
    got="$(sha256sum "$tmp/$asset" | awk '{ print $1 }')"
  elif command -v shasum >/dev/null 2>&1; then
    got="$(shasum -a 256 "$tmp/$asset" | awk '{ print $1 }')"
  else
    got=""
    say "Warning: no sha256sum or shasum: checksum not checked"
  fi
  if [ -n "$got" ] && [ "$got" != "$want" ]; then
    die "checksum mismatch for $asset: got $got, want $want"
  fi
  [ -n "$got" ] && say "Checksum OK"
else
  say "Warning: the release has no SHA256SUMS: checksum not checked"
fi

chmod +x "$tmp/$asset"
if [ "$os" = macos ]; then
  xattr -d com.apple.quarantine "$tmp/$asset" 2>/dev/null || true
fi
"$tmp/$asset" version >/dev/null 2>&1 || die "the downloaded binary doesn't run on this system"

mkdir -p "$dir" || die "can't create $dir (set MINIBIRD_INSTALL_DIR, or run with sudo)"
target="$dir/minibird$exe"
mv -f "$tmp/$asset" "$target" 2>/dev/null || die "can't write $target (set MINIBIRD_INSTALL_DIR, or run with sudo)"
say "Installed $("$target" version) as $target"

case ":$PATH:" in
  *":$dir:"*) ;;
  *)
    say ""
    say "$dir is not on your PATH. Add it, for example:"
    say "  echo 'export PATH=\"$dir:\$PATH\"' >> ~/.profile"
    ;;
esac
