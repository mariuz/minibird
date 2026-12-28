#!/usr/bin/env bash
# Builds runtime/runtime.tar.zst: the part of the official Firebird release
# for a platform that minibird needs. On Linux the release expects libtommath
# and ICU from the system: they are taken from the build host. The macOS and
# Windows releases bring their own.
#
# Usage: scripts/fetch-runtime.sh <target>
#   targets: linux-x64 linux-arm64 macos-x64 macos-arm64 windows-x64
# Env:   FB_VERSION (default 5.0.4), FB_BUILD (default 1812)
#        FB_TARBALL: a Firebird package already downloaded (e.g. a snapshot,
#        Firebird-6.0.0.2542-9fe70ec-linux-x64.tar.gz), used instead; its
#        name gives the version
#        RUNTIME_OUT: the directory for runtime.tar.zst, its .sha256 and VERSION
#        (default runtime/, the one minibird embeds; minibird fetch takes
#        other engines' archives, e.g. FB_VERSION=4.0.6 FB_BUILD=3221)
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
OUT="$(mkdir -p "${RUNTIME_OUT:-$HERE/runtime}" && cd "${RUNTIME_OUT:-$HERE/runtime}" && pwd)"
WORK="$HERE/build/$TARGET-$FB_VERSION"
NAME="Firebird-$FB_VERSION.$FB_BUILD-0-$TARGET"
# Firebird 4 named its packages by architecture and had no macOS release.
case "$FB_VERSION" in
  4.*)
    case "$TARGET" in
      linux-x64)   NAME="Firebird-$FB_VERSION.$FB_BUILD-0.amd64" ;;
      linux-arm64) NAME="Firebird-$FB_VERSION.$FB_BUILD-0.arm64" ;;
      windows-x64) NAME="Firebird-$FB_VERSION.$FB_BUILD-0-x64" ;;
      *) echo "Firebird $FB_VERSION has no $TARGET release" >&2; exit 1 ;;
    esac ;;
esac
URL="https://github.com/FirebirdSQL/firebird/releases/download/v$FB_VERSION/$NAME.$EXT"
FULL_VERSION="$FB_VERSION.$FB_BUILD"
if [ -n "${FB_TARBALL:-}" ]; then
  NAME="$(basename "$FB_TARBALL" ".$EXT")"
  FULL_VERSION="$(echo "$NAME" | sed -n 's/^Firebird-\([0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\).*/\1/p')"
  [ -n "$FULL_VERSION" ] || { echo "can't read a version from $NAME" >&2; exit 1; }
fi
R="$WORK/root"
TOOLS="firebird isql gbak gfix gstat nbackup fbsvcmgr fbtracemgr fb_lock_print"

rm -rf "$WORK"
mkdir -p "$WORK/dl" "$WORK/x" "$R"
if [ -n "${FB_TARBALL:-}" ]; then
  echo "Using $FB_TARBALL"
  cp "$FB_TARBALL" "$WORK/dl/fb.$EXT"
else
  echo "Downloading $URL"
  curl -fsSL -o "$WORK/dl/fb.$EXT" "$URL"
fi

# Copies the tools a release has; the server, isql and gbak are required.
copy_tools() { # <from dir> <to dir> <suffix>
  for b in $TOOLS; do
    if [ -f "$1/$b$3" ]; then cp -a "$1/$b$3" "$2/"
    else case "$b" in firebird|isql|gbak) echo "missing $b$3" >&2; exit 1 ;; esac
    fi
  done
}

# Copies Firebird's license texts (IPL, IDPL) where the package has them;
# snapshots may have none: then a note says where they are.
copy_licenses() { # <from dir> <to dir>
  local n=0 f
  for f in "$1"/IPLicense.txt "$1"/IDPLicense.txt; do
    if [ -f "$f" ]; then cp "$f" "$2/"; n=$((n + 1)); fi
  done
  if [ "$n" = 0 ]; then
    mkdir -p "$2/licenses"
    printf '%s\n' "Firebird is under the Initial Developer's Public License and the InterBase" \
      "Public License: https://firebirdsql.org/en/licensing/" > "$2/licenses/Firebird-licenses.txt"
  fi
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
  cp -a "$FB"/security[0-9]*.fdb "$R/"
  cp -a "$FB/firebird.msg" "$FB/plugins.conf" "$R/"
  copy_licenses "$FB" "$R"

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
  # Firebird 4 was linked against libtommath.so.0; its installer links that
  # name to libtommath.so.1 where the system has only the newer one.
  case "$FB_VERSION" in 4.*)
    ln -s "$(basename "$(ls "$R/lib"/libtommath.so.1.* | head -1)")" "$R/lib/libtommath.so.0" ;;
  esac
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
  cp -a "$FB/firebird.msg" "$FB/plugins.conf" "$FB"/security[0-9]*.fdb "$R/"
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
  cp "$FB/firebird.msg" "$FB/plugins.conf" "$R/"
  copy_licenses "$FB" "$R"
  for f in "$FB"/*; do
    b="$(basename "$f" | tr '[:upper:]' '[:lower:]')"
    case "$b" in security[0-9]*.fdb) cp "$f" "$R/$b" ;; esac
  done
  ls "$R"/security[0-9]*.fdb >/dev/null 2>&1 || { echo "no security database in the release" >&2; exit 1; }
  ;;
esac

echo "$FULL_VERSION" > "$OUT/VERSION"
(cd "$HERE" && go run ./tools/pack "$R" "$OUT/runtime.tar.zst")
echo "Runtime: $(du -h "$OUT/runtime.tar.zst" | cut -f1) for Firebird $FULL_VERSION ($TARGET)"
