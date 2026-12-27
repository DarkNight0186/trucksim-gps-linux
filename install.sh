#!/bin/sh
# Installs for the current user only; no root needed. Uninstall with: ./install.sh --uninstall
set -e
cd "$(dirname "$0")"
BIN="$HOME/.local/bin"; DATA="${XDG_DATA_HOME:-$HOME/.local/share}"; APPS="$DATA/applications"; ICONS="$DATA/icons/hicolor"
# A copy that still runs would keep the port, and the new version could not start.
if pkill -u "$(id -u)" -f "^$BIN/trucksimgps-linux( run|\$)" 2>/dev/null; then echo "Stopped the running copy."; sleep 1; fi
if [ "$1" = "--uninstall" ]; then
  if [ -x "$BIN/trucksimgps-linux" ]; then "$BIN/trucksimgps-linux" remove || true; fi
  rm -f "$BIN/trucksimgps-linux" "$APPS/trucksimgps-linux.desktop" "$ICONS/scalable/apps/trucksimgps-linux.svg" "$ICONS/256x256/apps/trucksimgps-linux.png"
  # Voice clips and the data that game and server share; the app sends the clips again when needed.
  rm -rf "${XDG_CACHE_HOME:-$HOME/.cache}/trucksim-gps-linux"
  rm -f /dev/shm/TSGPSTelemetry /dev/shm/TSGPSBusJob /dev/shm/TSGPSEvents /dev/shm/TSGPSTruckersMP 2>/dev/null || true
  echo "Removed. Your settings stay in ${XDG_CONFIG_HOME:-$HOME/.config}/trucksim-gps-linux"
  exit 0
fi
SRC=trucksimgps-linux; [ -f "$SRC" ] || SRC=dist/trucksimgps-linux
mkdir -p "$BIN" "$APPS" "$ICONS/scalable/apps" "$ICONS/256x256/apps"
install -m 644 icons/trucksimgps-linux.svg "$ICONS/scalable/apps/"
install -m 644 icons/trucksimgps-linux.png "$ICONS/256x256/apps/"
install -m 755 "$SRC" "$BIN/trucksimgps-linux.new"
mv "$BIN/trucksimgps-linux.new" "$BIN/trucksimgps-linux"
cat > "$APPS/trucksimgps-linux.desktop" <<D
[Desktop Entry]
Type=Application
Name=Truck Simulator Telemetry for TruckSim GPS on Linux
GenericName=Truck simulator telemetry server
Comment=Sends live data from ETS2 and ATS to the TruckSim GPS app (unofficial)
Icon=trucksimgps-linux
Keywords=ETS2;ATS;Euro Truck Simulator;American Truck Simulator;GPS;Telemetry;
Exec="$BIN/trucksimgps-linux" run --window
Terminal=false
StartupWMClass=trucksimgps-linux
Categories=Game;Utility;
D
touch "$ICONS" # lets the desktop notice the new icon
CODE=0; "$BIN/trucksimgps-linux" setup 2>/dev/null || CODE=$?
[ $CODE = 3 ] && echo "Installed. Your games are searched when you start the program."
echo
echo "Start it from the application menu (Truck Simulator Telemetry for TruckSim GPS on Linux) or with: $BIN/trucksimgps-linux"
if command -v firewall-cmd >/dev/null; then
  echo "Only if the phone cannot connect, open the port:"
  echo "  sudo firewall-cmd --add-port=31377/tcp --permanent && sudo firewall-cmd --reload"
elif command -v ufw >/dev/null; then
  echo "Only if the phone cannot connect, open the port:  sudo ufw allow 31377/tcp"
fi
