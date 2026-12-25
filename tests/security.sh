#!/bin/bash
# Security test with a private session bus and GNOME Keyring. Needs dbus-daemon, gnome-keyring, libsecret-tools, python3.
cd "$(dirname "$0")/.."; T=$(mktemp -d); mkdir -p $T/run; chmod 700 $T/run
env -u XDG_CONFIG_HOME -u XDG_CACHE_HOME -u XDG_DATA_HOME HOME=$T XDG_RUNTIME_DIR=$T/run timeout -k 5 120 dbus-run-session -- python3 -u tests/security.py; S=$?
echo "--- server"; cat $T/log; rm -rf $T; exit $S
