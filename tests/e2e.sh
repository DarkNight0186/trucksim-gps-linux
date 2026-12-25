#!/bin/bash
# End-to-end test in a throwaway home: e2e.sh native|proton <path to upstream TelemetryV1.cs>
# Needs g++, python3 with cryptography and opencv; for proton also mingw-w64 and wine.
cd "$(dirname "$0")"; MODE=$1; HERE=$PWD; B=$HERE/../dist/trucksimgps-linux; T=$(mktemp -d); export HOME=$T; unset XDG_DATA_HOME XDG_CONFIG_HOME
S=$HOME/.local/share/Steam; G="$S/steamapps/common/Euro Truck Simulator 2"; I=-I$HERE/../plugin/scs_sdk/include; PFX=$S/steamapps/compatdata/227300
mkdir -p "$G/bin/linux_x64" "$G/bin/win_x64" $HOME/.steam $S/config; ln -s $S $HOME/.steam/root
if [ $MODE = native ]; then g++ -std=c++17 -w $I fakegame.cpp -ldl -o "$G/bin/linux_x64/eurotrucks2"; D="$HOME/.local/share/Euro Truck Simulator 2"
else x86_64-w64-mingw32-g++ -std=c++17 -w -static $I fakegame.cpp -o "$G/bin/win_x64/eurotrucks2.exe"; D="$PFX/pfx/drive_c/users/steamuser/Documents/Euro Truck Simulator 2"; fi || exit 1
printf '"users"\n{\n "765"\n {\n "PersonaName" "Trucker \\"Jo\\""\n "MostRecent" "1"\n }\n}\n' > $S/config/loginusers.vdf
$B setup || exit 1; $B run > $T/server.log 2>&1 < /dev/null & SRV=$!
mkdir -p "$D/profiles/4A6F/save/autosave" "$D/mod"; echo modmod > "$D/mod/map.scs"
printf 'uset g_lang "de_de"\n' > "$D/profiles/4A6F/config.cfg"
printf 'SiiNunit\n{\nuser_profile : _nameless.1 {\n active_mods: 2\n active_mods[0]: "map|Map"\n active_mods[1]: "x|X"\n company_name: "Jo Trans"\n}\n\n}\n' > "$D/profiles/4A6F/profile.sii"
printf 'SiiNunit\n{\neconomy : _nameless.a {\n player: _nameless.b\n game_time: 77\n}\n\nplayer : _nameless.b {\n hq_city: berlin\n x: null\n}\n\n}\n' > "$D/profiles/4A6F/save/autosave/game.sii"
if [ $MODE = native ]; then cd "$G/bin/linux_x64"; ./eurotrucks2 16 > $T/game.log 2>&1 &
else export WINEPREFIX=$PFX/pfx STEAM_COMPAT_DATA_PATH=$PFX WINEDEBUG=-all; W="env -i PATH=$PATH HOME=$HOME WINEPREFIX=$WINEPREFIX STEAM_COMPAT_DATA_PATH=$PFX WINEDEBUG=-all ${WINE:-/usr/lib/wine/wine64}"; $W wineboot -i >/dev/null 2>&1; cd "$G/bin/win_x64"; $W eurotrucks2.exe 25 > $T/game.log 2>&1 & fi
for i in $(seq 60); do grep -q '^init' $T/game.log 2>/dev/null && break; sleep .25; done
printf '************ : log created on : %s\n00:00:00.000 : Euro Truck Simulator 2 init ver.1.54.2.6s (rev. abc)\n00:00:01.0 : [mod] mounted map.scs\n' "$(LC_ALL=C date '+%A %B %d %Y @ %H:%M:%S')" > "$D/game.log.txt"
sleep 3; python3 $HERE/phone.py "$2"; R=$?
echo "--- game"; tr -d '\r' < $T/game.log; echo "--- server"; cat $T/server.log; kill $SRV; wait 2>/dev/null; rm -rf $T; exit $R
