#!/usr/bin/env bash
# Builds runtime/runtime.tar.zst: the part of the official Firebird Linux
# release that minibird needs, plus the shared libraries the release expects
# from the system (libtommath, ICU), taken from the build host.
#
# Usage: scripts/fetch-runtime.sh [x64|arm64]
# Env:   FB_VERSION (default 5.0.3), FB_BUILD (default 1683)
set -euo pipefail

ARCH="${1:-x64}"
FB_VERSION="${FB_VERSION:-5.0.3}"
FB_BUILD="${FB_BUILD:-1683}"
case "$ARCH" in
  x64)   MULTIARCH=x86_64-linux-gnu ;;
  arm64) MULTIARCH=aarch64-linux-gnu ;;
  *) echo "unknown arch: $ARCH" >&2; exit 1 ;;
esac

HERE="$(cd "$(dirname "$0")/.." && pwd)"
WORK="$HERE/build/$ARCH"
NAME="Firebird-$FB_VERSION.$FB_BUILD-0-linux-$ARCH"
URL="https://github.com/FirebirdSQL/firebird/releases/download/v$FB_VERSION/$NAME.tar.gz"

rm -rf "$WORK"
mkdir -p "$WORK/dl" "$WORK/buildroot" "$WORK/root"

echo "Downloading $URL"
curl -fsSL -o "$WORK/dl/fb.tar.gz" "$URL"
tar xzf "$WORK/dl/fb.tar.gz" -C "$WORK/dl"
tar xzf "$WORK/dl/$NAME/buildroot.tar.gz" -C "$WORK/buildroot"
FB="$WORK/buildroot/opt/firebird"
R="$WORK/root"

mkdir -p "$R/bin"
for b in firebird isql gbak gfix gstat nbackup fbsvcmgr fbtracemgr fb_lock_print; do
  cp -a "$FB/bin/$b" "$R/bin/"
done
cp -a "$FB/lib" "$FB/plugins" "$FB/intl" "$FB/tzdata" "$R/"
cp -a "$FB/firebird.msg" "$FB/plugins.conf" "$FB/security5.fdb" \
      "$FB/IPLicense.txt" "$FB/IDPLicense.txt" "$R/"

# Libraries the release links against or loads but does not ship.
LIBDIR="/usr/lib/$MULTIARCH"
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

# Their licenses (Debian-style copyright files).
mkdir -p "$R/licenses"
for d in /usr/share/doc/libicu[0-9]* /usr/share/doc/libtommath1; do
  [ -f "$d/copyright" ] && cp "$d/copyright" "$R/licenses/$(basename "$d").txt"
done

echo "$FB_VERSION.$FB_BUILD" > "$HERE/runtime/VERSION"
(cd "$HERE" && go run ./tools/pack "$R" runtime/runtime.tar.zst)
echo "Runtime: $(du -h "$HERE/runtime/runtime.tar.zst" | cut -f1) for Firebird $FB_VERSION.$FB_BUILD ($ARCH)"
