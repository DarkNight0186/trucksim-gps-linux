module trucksim-gps-linux

go 1.22

require (
	github.com/dlclark/regexp2 v1.11.5
	github.com/hajimehoshi/go-mp3 v0.3.4
	github.com/jfreymuth/pulse v0.1.3
	github.com/skip2/go-qrcode v0.0.0-20200617195104-da1b6568686e
)

require github.com/godbus/dbus/v5 v5.1.0

replace golang.org/x/sys => github.com/golang/sys v0.0.0-20220712014510-0a85c31ab51e
