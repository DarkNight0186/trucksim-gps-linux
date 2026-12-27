#!/bin/sh
# Builds both game plugins and the server into dist/. Needs Go, a C and C++ compiler, GTK 4 development files, and for Proton clang + mingw-w64.
set -e
cd "$(dirname "$0")"
VERSION="${VERSION:-0.5.2}"
./plugin/build.sh "$PWD/server/plugins"
# The server embeds both plugins; without the Proton tools it is built with an empty one and says so when asked to install it.
[ -f server/plugins/trucksim-gps-telemetry.dll ] || : > server/plugins/trucksim-gps-telemetry.dll
mkdir -p server/window
${CC:-gcc} -O2 -Wall -Wno-unused-parameter -Wno-deprecated-declarations window/window.c -o server/window/window $(pkg-config --cflags --libs gtk4 gio-unix-2.0) -s
cd server
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.portVersion=$VERSION" -o ../dist/trucksimgps-linux .
echo "built dist/trucksimgps-linux"
