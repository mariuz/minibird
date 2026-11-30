#!/usr/bin/env bash
# Builds runtime/runtime.tar.zst: the part of the official Firebird release
# for a platform that minibird needs. On Linux the release expects libtommath
# and ICU from the system: they are taken from the build host. The macOS and
# Windows releases bring their own.
#
# Usage: scripts/fetch-runtime.sh <target>
#   targets: linux-x64 linux-arm64 macos-x64 macos-arm64 windows-x64
# Env:   FB_VERSION (default 5.0.4), FB_BUILD (default 1812)
set -euo pipefail

TARGET="${1:-linux-x64}"
case "$TARGET" in x64|arm64) TARGET="linux-$TARGET" ;; esac
FB_VERSION="${FB_VERSION:-5.0.4}"
FB_BUILD="${FB_BUILD:-1812}"
case "$TARGET" in
  linux-x64|linux-arm64) EXT=tar.gz ;;
  macos-x64|macos-arm64) EXT=pkg ;;
  windows-x64)           EXT=zip ;;
  *) echo "unknown target: $TARGET" >&2; exit 1 ;;
esac

HERE="$(cd "$(dirname "$0")/.." && pwd)"
WORK="$HERE/build/$TARGET"
NAME="Firebird-$FB_VERSION.$FB_BUILD-0-$TARGET"
URL="https://github.com/FirebirdSQL/firebird/releases/download/v$FB_VERSION/$NAME.$EXT"
R="$WORK/root"
TOOLS="firebird isql gbak gfix gstat nbackup fbsvcmgr fbtracemgr fb_lock_print"

rm -rf "$WORK"
mkdir -p "$WORK/dl" "$WORK/x" "$R"
echo "Downloading $URL"
curl -fsSL -o "$WORK/dl/fb.$EXT" "$URL"

# Copies the tools a release has; the server, isql and gbak are required.
copy_tools() { # <from dir> <to dir> <suffix>
  for b in $TOOLS; do
    if [ -f "$1/$b$3" ]; then cp -a "$1/$b$3" "$2/"
    else case "$b" in firebird|isql|gbak) echo "missing $b$3" >&2; exit 1 ;; esac
    fi
  done
}

py() { if command -v python3 >/dev/null; then python3 "$@"; else python "$@"; fi; }

case "$TARGET" in
linux-*)
  tar xzf "$WORK/dl/fb.$EXT" -C "$WORK/dl"
  tar xzf "$WORK/dl/$NAME/buildroot.tar.gz" -C "$WORK/x"
  FB="$WORK/x/opt/firebird"
  mkdir -p "$R/bin"
  copy_tools "$FB/bin" "$R/bin" ""
  cp -a "$FB/lib" "$FB/plugins" "$FB/intl" "$FB/tzdata" "$R/"
  cp -a "$FB/firebird.msg" "$FB/plugins.conf" "$FB/security5.fdb" \
        "$FB/IPLicense.txt" "$FB/IDPLicense.txt" "$R/"

  # Libraries the release links against or loads but does not ship.
  case "$TARGET" in
    linux-x64)   LIBDIR=/usr/lib/x86_64-linux-gnu ;;
    linux-arm64) LIBDIR=/usr/lib/aarch64-linux-gnu ;;
  esac
  copy_lib() {
    local found=0
    for f in "$LIBDIR"/$1; do
      [ -e "$f" ] || continue
      cp -a "$f" "$R/lib/"
      found=1
    done
    if [ "$found" = 0 ]; then
      echo "missing $LIBDIR/$1 (install libtommath1 and libicu)" >&2
      exit 1
    fi
  }
  copy_lib 'libtommath.so.1*'
  copy_lib 'libicuuc.so.[0-9]*'
  copy_lib 'libicui18n.so.[0-9]*'
  copy_lib 'libicudata.so.[0-9]*'
  mkdir -p "$R/licenses"
  for d in /usr/share/doc/libicu[0-9]* /usr/share/doc/libtommath1; do
    if [ -f "$d/copyright" ]; then cp "$d/copyright" "$R/licenses/$(basename "$d").txt"; fi
  done
  ;;
macos-*)
  if command -v pkgutil >/dev/null; then
    pkgutil --expand-full "$WORK/dl/fb.pkg" "$WORK/x/pkg"
  else
    # Elsewhere: 7-Zip reads the xar archive and the cpio payload in it.
    (cd "$WORK/x" && 7z x -y "$WORK/dl/fb.pkg" >/dev/null && mkdir -p pkg && cd pkg && 7z x -y ../Payload* >/dev/null)
  fi
  FB="$(find "$WORK/x/pkg" -type d -path '*Versions/A/Resources' | head -1)"
  [ -n "$FB" ] || { echo "no Firebird.framework Resources in the package" >&2; exit 1; }
  mkdir -p "$R/bin" "$R/plugins"
  copy_tools "$FB/bin" "$R/bin" ""
  cp -a "$FB/lib" "$FB/intl" "$FB/tzdata" "$R/"
  # The plugins without the sample encryption ones.
  for f in "$FB/plugins/"*; do
    case "$(basename "$f")" in *fbSample*) ;; *) cp -a "$f" "$R/plugins/" ;; esac
  done
  cp -a "$FB/firebird.msg" "$FB/plugins.conf" "$FB/security5.fdb" "$R/"
  # The libraries find each other through @rpath, which dyld can't resolve
  # when a program without Firebird's rpath loads libfbclient (Python's
  # ctypes, a Node addon): "no LC_RPATH's found". Point every @rpath
  # dependency at the file itself (@loader_path), then sign the changed
  # libraries again (ad hoc). Needs Apple's install_name_tool and codesign.
  if command -v install_name_tool >/dev/null && command -v codesign >/dev/null; then
    find "$R/lib" "$R/plugins" "$R/intl" -name '*.dylib' -type f | while read -r f; do
      rel="${f#"$R"/}"
      up=$(dirname "$rel" | sed 's#[^/][^/]*#..#g')
      changed=0
      for dep in $(otool -L "$f" | tail -n +2 | awk '{print $1}' | grep '^@rpath/'); do
        [ "$dep" = "$(otool -D "$f" | tail -n 1)" ] && continue # its own name
        install_name_tool -change "$dep" "@loader_path/$up/${dep#@rpath/}" "$f"
        changed=1
      done
      if [ "$changed" = 1 ]; then codesign --force --sign - "$f"; fi
    done
    if otool -L "$R/lib/libfbclient.dylib" | tail -n +2 | grep -q '@rpath/'; then
      echo "libfbclient.dylib still has @rpath dependencies:" >&2
      otool -L "$R/lib/libfbclient.dylib" >&2
      exit 1
    fi
  else
    echo "warning: no install_name_tool/codesign here: libfbclient keeps its @rpath dependencies" >&2
    echo "         (fine for minibird itself; programs loading MINIBIRD_CLIENT_LIB need a macOS-built runtime)" >&2
  fi
  mkdir -p "$R/licenses"
  cp -a "$FB/License.txt" "$R/licenses/Firebird-License.txt"
  if [ -d "$FB/doc/license" ]; then cp -a "$FB/doc/license/." "$R/licenses/"; fi
  ;;
windows-*)
  py -I -c 'import sys, zipfile; zipfile.ZipFile(sys.argv[1]).extractall(sys.argv[2])' "$WORK/dl/fb.zip" "$WORK/x"
  FB="$WORK/x"
  copy_tools "$FB" "$R" .exe
  cp "$FB/"*.dll "$R/"
  cp "$FB/"*.dat "$R/" 2>/dev/null || true
  cp -r "$FB/plugins" "$FB/intl" "$FB/tzdata" "$R/"
  cp "$FB/firebird.msg" "$FB/plugins.conf" "$FB/IPLicense.txt" "$FB/IDPLicense.txt" "$R/"
  for f in "$FB"/*; do
    case "$(basename "$f")" in [Ss][Ee][Cc][Uu][Rr][Ii][Tt][Yy]5.[Ff][Dd][Bb]) cp "$f" "$R/security5.fdb" ;; esac
  done
  [ -f "$R/security5.fdb" ] || { echo "no security5.fdb in the release" >&2; exit 1; }
  ;;
esac

echo "$FB_VERSION.$FB_BUILD" > "$HERE/runtime/VERSION"
(cd "$HERE" && go run ./tools/pack "$R" runtime/runtime.tar.zst)
echo "Runtime: $(du -h "$HERE/runtime/runtime.tar.zst" | cut -f1) for Firebird $FB_VERSION.$FB_BUILD ($TARGET)"
