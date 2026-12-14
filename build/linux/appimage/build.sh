#!/usr/bin/env bash
set -euo pipefail

# AppImage type 2: pinned runtime followed by a SquashFS filesystem.
case "$1" in
  amd64) arch=x86_64; sha=2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d ;;
  arm64) arch=aarch64; sha=00cbdfcf917cc6c0ff6d3347d59e0ca1f7f45a6df1a428a0d6d8a78664d87444 ;;
  *) echo "Unsupported AppImage architecture: $1" >&2; exit 1 ;;
esac

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
curl -fsSL "https://github.com/AppImage/type2-runtime/releases/download/20251108/runtime-$arch" -o "$work/runtime"
echo "$sha  $work/runtime" | sha256sum -c -

app="$work/Loom.AppDir"
mkdir -p "$app/usr/bin"
cp bin/loom-distribution "$app/usr/bin/loom"
cp build/appicon.png "$app/loom.png"
cp build/linux/loom.desktop "$app/"
ln -s usr/bin/loom "$app/AppRun"
ln -s loom.png "$app/.DirIcon"
mksquashfs "$app" "$work/loom.squashfs" -root-owned -noappend -comp zstd
cat "$work/runtime" "$work/loom.squashfs" > bin/loom.AppImage
chmod +x bin/loom.AppImage
