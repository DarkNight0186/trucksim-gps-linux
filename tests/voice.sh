#!/bin/bash
# Voice test with a private sound server and a virtual speaker. Needs pulseaudio and its tools, python3 with numpy and cryptography.
cd "$(dirname "$0")/.."; T=$(mktemp -d); mkdir -p $T/run; chmod 700 $T/run
R="env -u XDG_CONFIG_HOME -u XDG_CACHE_HOME -u XDG_DATA_HOME HOME=$T XDG_RUNTIME_DIR=$T/run"
$R dist/trucksimgps-linux run > $T/server.log 2>&1 < /dev/null & P=$!
$R pulseaudio -n --daemonize=no --exit-idle-time=-1 -L module-native-protocol-unix -L "module-null-sink sink_name=null rate=44100" > /dev/null 2>&1 & Q=$!
sleep 2; $R timeout 100 python3 tests/voice.py; S=$?; kill $P $Q; wait 2>/dev/null; cat $T/server.log; rm -rf $T; exit $S
