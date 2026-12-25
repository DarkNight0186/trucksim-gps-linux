#!/bin/sh
# Builds everything and writes the files of a release to dist/release. Usage: VERSION=1.2.3 package.sh owner/repository
set -e
cd "$(dirname "$0")"
[ -n "$1" ] || { echo "usage: package.sh owner/repository" >&2; exit 2; }
./build.sh
OUT="$PWD/dist/release"; N=trucksimgps-linux; TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT
mkdir -p "$OUT" "$TMP/$N"
cp -r dist/$N install.sh README.md LICENSE THIRD-PARTY.txt icons "$TMP/$N/"
cp plugin/LICENSE "$TMP/$N/LICENSE.plugin"
cp server/LICENSE.SIIDecryptSharp plugin/scs_sdk/sdk_license.txt "$TMP/$N/"
tar czf "$OUT/$N.tar.gz" --owner=0 --group=0 -C "$TMP" $N
(cd "$OUT" && sha256sum $N.tar.gz > $N.tar.gz.sha256)
sed "s#@REPO@#$1#" get.sh > "$OUT/get.sh"
ls -l "$OUT"
