#!/bin/sh
# Downloads the latest release of Truck Simulator Telemetry for TruckSim GPS on Linux and installs it for the current user.
# Run it again to update. Uninstall with: ... | sh -s -- --uninstall
main() {
  set -eu
  REPO="@REPO@"
  BASE="${TSGPS_BASE_URL:-https://github.com/$REPO/releases/latest/download}"
  FILE=trucksimgps-linux.tar.gz
  fail() { echo "$1" >&2; exit 1; }
  [ "$(id -u)" != 0 ] || [ -n "${TSGPS_ALLOW_ROOT:-}" ] || fail "Please run this as your normal user, without sudo."
  [ "$(uname -s)-$(uname -m)" = Linux-x86_64 ] || fail "This program needs 64-bit Linux on an Intel or AMD processor."
  if command -v curl >/dev/null; then fetch() { curl -fsSL --retry 3 -o "$2" "$1"; }
  elif command -v wget >/dev/null; then fetch() { wget -qO "$2" "$1"; }
  else fail "Please install curl or wget first."; fi
  TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT; trap 'exit 1' INT TERM
  echo "Downloading the latest version..."
  fetch "$BASE/$FILE" "$TMP/$FILE" && fetch "$BASE/$FILE.sha256" "$TMP/$FILE.sha256" || fail "The download failed. Nothing was changed."
  (cd "$TMP" && sha256sum -c "$FILE.sha256" >/dev/null 2>&1) || fail "The download is damaged. Nothing was changed. Please try again."
  tar xzf "$TMP/$FILE" -C "$TMP"
  "$TMP/trucksimgps-linux/install.sh" "$@"
}
# In a function, so that a download that breaks off halfway runs nothing.
main "$@"
