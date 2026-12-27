#!/bin/bash
# Opens the native window on a virtual screen and takes pictures. window.sh <picture folder>
# Needs python3-gi, xvfb, openbox, xdotool, imagemagick, dbus-daemon, curl.
cd "$(dirname "$0")/.."; export T=$(mktemp -d) PICS=${1:-/tmp}; mkdir -p $T/run "$T/Games/steamapps/common/Euro Truck Simulator 2/bin/linux_x64"; chmod 700 $T/run
touch "$T/Games/steamapps/common/Euro Truck Simulator 2/bin/linux_x64/eurotrucks2"
export HOME=$T XDG_RUNTIME_DIR=$T/run GSK_RENDERER=cairo GDK_BACKEND=x11 LIBGL_ALWAYS_SOFTWARE=1; unset XDG_CONFIG_HOME XDG_DATA_HOME XDG_CACHE_HOME
./install.sh >/dev/null
mkdir $T/bin; printf "#!/bin/sh\necho browser \$1 >> $T/browser\n" > $T/bin/xdg-open; chmod +x $T/bin/xdg-open; export PATH=$T/bin:$PATH
# A session bus without services, so that no keyring password dialog comes up.
echo "<busconfig><type>session</type><listen>unix:tmpdir=/tmp</listen><policy context=\"default\"><allow send_destination=\"*\" eavesdrop=\"true\"/><allow eavesdrop=\"true\"/><allow own=\"*\"/></policy></busconfig>" > $T/bus.conf
xvfb-run -a -s "-screen 0 1000x900x24" dbus-run-session --config-file=$T/bus.conf -- bash -c '
B=$HOME/.local/bin/trucksimgps-linux; pic(){ import -window root $PICS/$1.png; }; bad=0; ok(){ if eval "$2"; then echo "ok   $1"; else echo "FAIL $1"; bad=1; fi; }
post(){ curl -s -XPOST -H "X-Local: 1" "localhost:31377/local/$1"; }; state(){ curl -s -H "X-Local: 1" localhost:31377/local/state; }
openbox & sleep 1; $B run --window > $HOME/log 2>&1 </dev/null & P=$!; sleep 3.5; W=$(xdotool search --name "Truck Simulator Telemetry" | tail -1)
ok "window opens" "[ -n \"$W\" ]"; ok "class matches the menu entry" "xprop -id $W WM_CLASS | grep -q trucksimgps-linux"
xdotool windowsize $W 900 860 windowmove $W 50 10; sleep .5
curl -s -H "X-TSGPS-Device: $(printf "ab%.0s" $(seq 16))" -H "X-TSGPS-Device-Name: Pixel \\8	<b>ü" localhost:31377/api/ets2/telemetry >/dev/null; post pair >/dev/null; sleep 1.5; pic window1
$B run --window </dev/null >/dev/null 2>&1; ok "second start only shows the first" "[ $? = 0 ] && [ $(pgrep -fc "^trucksimgps-linux-window") = 1 ]"
click(){ xdotool mousemove $1 $2 click 1; sleep 1.3; }
click 783 217; ok "Approve button" "state | grep -q \"\\\"connected\\\":true\""
click 135 476; ok "Hide code button" "! state | grep -q qrSeconds"
click 160 232; ok "Show pairing code button" "state | grep -q qrSeconds"
click 592 302; click 592 330; ok "Install button" "state | grep -q \"\\\"installed\\\":true\""
pic window2; xdotool mousemove 500 700 click --repeat 15 5; sleep 1; pic window3
click 941 20; sleep 1; ok "closing the window stops the program" "! kill -0 $P 2>/dev/null"
${GIPYTHON:-python3} tests/portal.py & D=$!; sleep 1
$B run --window > $HOME/log2 2>&1 </dev/null & P=$!; sleep 2.5; U=$(pgrep -f "^trucksimgps-linux-window"); 
W=$(xdotool search --name "Truck Simulator Telemetry" | tail -1); xdotool windowsize $W 900 860 windowmove $W 50 10; sleep 1
# Brightness of the window background, 0 to 100
light(){ import -window root -crop 6x6+58+300 -colorspace gray -format "%[fx:int(mean*100)]" info:; }
choose(){ xdotool mousemove 885 81 click 1; sleep .8; xdotool key Home; for i in $(seq $1); do xdotool key Down; done; sleep .3; xdotool key Return; sleep 1.2; }
ok "dark desktop, dark window" "[ $(light) -lt 35 ]"; pic window-dark
choose 1; ok "own choice: light" "[ $(light) -gt 80 ] && grep -q light $HOME/.config/trucksim-gps-linux/appearance.txt"; pic window-light
kill -USR1 $D; sleep 1; choose 2; ok "own choice: dark on a light desktop" "[ $(light) -lt 35 ]"
choose 0; ok "back to the desktop, now light" "[ $(light) -gt 80 ]"
kill $D; sleep .3; ${GIPYTHON:-python3} tests/portal.py & D=$!; sleep 1; choose 1; choose 0
click 941 20; $B run --window > $HOME/log2 2>&1 </dev/null & P=$!; sleep 3; U=$(pgrep -f "^trucksimgps-linux-window")
W=$(xdotool search --name "Truck Simulator Telemetry" | tail -1); xdotool windowsize $W 900 860 windowmove $W 50 10; sleep 1
ok "dark desktop again" "[ $(light) -lt 35 ]"; kill -USR1 $D; sleep 1; ok "desktop switches to light while open" "[ $(light) -gt 80 ]"
choose 2; click 941 20; $B run --window > $HOME/log2 2>&1 </dev/null & P=$!; sleep 3; U=$(pgrep -f "^trucksimgps-linux-window")
W=$(xdotool search --name "Truck Simulator Telemetry" | tail -1); xdotool windowsize $W 900 860 windowmove $W 50 10; sleep 1
ok "choice is remembered" "[ $(light) -lt 35 ]"; kill $P $D; sleep 1; ok "the window goes with the program" "[ -n \"$U\" ] && ! pgrep -f ^trucksimgps-linux-window >/dev/null"
$B run --window > $HOME/log4 2>&1 </dev/null & P=$!; sleep 3; pkill -SEGV -f "^trucksimgps-linux-window"; sleep 1; ok "the server survives a window crash" "state | grep -q port"
$B run --window > $HOME/log5 2>&1 </dev/null & Q=$!; sleep 4; ok "starting again brings a new window" "! kill -0 $P 2>/dev/null && kill -0 $Q && [ $(pgrep -fc "^trucksimgps-linux-window") = 1 ]"; kill $Q; sleep 1
python3 -m http.server 31377 >/dev/null 2>&1 & O=$!; sleep 1; $B run --window > $HOME/log6 2>&1 </dev/null; ok "a port in use by another program is reported" "[ $? = 1 ] && grep -q \"Another program\" $HOME/log6"; kill $O; sleep .5; rm -f $HOME/browser
DISPLAY= $B run --window > $HOME/log3 2>&1 </dev/null & P=$!; sleep 2; ok "without a screen the browser page opens instead" "state | grep -q port && grep -q /local $HOME/browser"; grep native $HOME/log3; post quit >/dev/null; sleep 1; ok "stop button of the page" "! kill -0 $P 2>/dev/null"
cat $HOME/log; exit $bad'
R=$?; rm -rf $T; [ $R = 0 ] && echo "ALL PASSED" || echo FAILED; exit $R
