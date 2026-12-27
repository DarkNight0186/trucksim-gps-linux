# Truck Simulator Telemetry for TruckSim GPS on Linux

![Logo](icons/trucksimgps-linux.png)

An unofficial Linux port of [TruckSim GPS PC Telemetry](https://github.com/TruckSim-GPS/trucksim-gps-server) 2.1.1.
It feeds the TruckSim GPS phone app from Euro Truck Simulator 2 or American Truck Simulator, running natively or through
Proton. It is not made or supported by the TruckSim GPS team: please do not send them bug reports about it.

**Status:** it works with the real TruckSim GPS app and the native Linux version of Euro Truck Simulator 2 from
Steam, including voice on the PC (reported by a user, December 2026). Proton and American Truck Simulator have not been tried
with the real games; Proton was tested with a stand-in game under Wine 9.

## Install and uninstall

**Install or update**

```sh
curl -fsSL https://github.com/DarkNight0186/trucksim-gps-linux/releases/latest/download/get.sh | sh
```

**Uninstall**

```sh
curl -fsSL https://github.com/DarkNight0186/trucksim-gps-linux/releases/latest/download/get.sh | sh -s -- --uninstall
```

No root is needed. Uninstalling removes the program, its voice cache and the game plugins, and keeps your settings in `~/.config/trucksim-gps-linux`; delete that folder to remove them too.

The install command downloads the latest release and runs its `install.sh`; you can also download `trucksimgps-linux.tar.gz` yourself, unpack it
and run `./install.sh`. This copies one program to `~/.local/bin`, adds a menu entry and puts the game plugin into every ETS2/ATS that Steam knows.
If it finds none, the program searches your home folder and mounted drives when it starts. The window shows the result,
installs the plugin, and takes a folder by hand.

## Use

1. Start **Truck Simulator Telemetry for TruckSim GPS on Linux**. Its window opens. Closing the window stops the
   program; you can minimise it while you drive.
2. Start the game and accept the notice about SDK features.
3. In the app, scan the code from the window (valid for 2 minutes), or enter the PC's address by hand and press **Approve** in
   the window. If the app gave up in the meantime, connect again.

For voice on the PC, link the phone first, then turn on PC playback in the app's voice settings. **Play a test sound** in the window
checks the speakers; the volume is under "Truck Simulator Telemetry for TruckSim GPS on Linux" in your sound settings.

Phone and PC must be on the same network. If the phone cannot connect, allow TCP port 31377 in the firewall.

## What differs from the Windows version

| Feature | Here |
|---|---|
| Live position, job, speed, limits, events | yes |
| Profiles, installed mods, saves, quick save from the app | yes |
| Pairing by QR code or address | yes, entirely inside your network |
| Pairing with the 6-character code | no, it needs the vendor's cloud |
| Connecting from another network (relay) | no, it needs the vendor's cloud |
| Voice prompts through the PC's speakers, with all effects | yes, through PipeWire or PulseAudio (`aplay` as fallback) |
| Switching the truck's infotainment page | not on native Linux; untested on Proton |
| TruckersMP players | built into the Proton plugin; untested |
| Automatic updates | no |

Game log and module checks work, but library versions are not reported. When a game update adds a new value type to save
files, this port skips the affected part instead of guessing its size.

Flatpak Steam keeps `/dev/shm` to itself. If the server sees the game but gets no data, try (untested):
`flatpak override --user --device=shm com.valvesoftware.Steam`

## How it works

The plugin (`plugin/`, C++) runs inside the game and writes to files in `/dev/shm`. The Windows build of the same plugin
reaches those files through Wine's `Z:` drive, so one server (`server/`, Go) serves both. The window (`window/`, C and GTK 4) is a small
program inside the server, which starts it and tells it what to show. It sends nothing to the internet.
Voice clips from the app are kept encrypted in `~/.cache/trucksim-gps-linux/voice` and deleted when you remove the device.

The list at the top right of the window switches between the desktop's appearance, light and dark.

## Without the window

The window needs GTK 4, which nearly every desktop has. Without it, or without a screen, the same controls are on a page at
http://localhost:31377/local, which only this PC can open. `trucksimgps-linux run` starts the program in a terminal without a
window, and `run --open` with the page.

## Security

- A device gets nothing until you show it a QR code or approve it on the control page. The original lets any device on the
  network read game data and link itself. Refused devices cannot ask again for an hour.
- Device keys are in `~/.config/trucksim-gps-linux/settings.json`, encrypted with a master key from your desktop's keyring
  (GNOME Keyring, KWallet or another Secret Service). Without a keyring they are stored unencrypted, readable only by you;
  the control page says which. As with Windows' own protection, this guards a copied or backed-up file, not against programs
  that already run under your account while the keyring is unlocked.
- Game data travels unencrypted inside your network, as in the original, and a device is recognised by an id that is sent
  along. Use it on networks you trust and do not forward the port on your router.

## Build

    ./build.sh

Needs Go 1.22+, a C and C++ compiler and the GTK 4 development files. `pip install ziglang` makes the plugin independent of your glibc version, and clang with
mingw-w64 builds the Proton plugin. Both plugin files must exist to build the server.
`./package.sh owner/repository` makes the files of a release. On GitHub, **Actions → Release → Run workflow** builds and
publishes one.
Tests: `cd server && go test .` and `tests/e2e.sh native|proton <upstream TelemetryV1.cs>`, `tests/voice.sh`, `tests/security.sh`,
`tests/window.sh`, `tests/close.py`.

## License

Server: GPL-3.0, like the original (`LICENSE`). Plugin: MIT, from
[trucksim-gps-plugin](https://github.com/TruckSim-GPS/trucksim-gps-plugin) and
[RenCloud/scs-sdk-plugin](https://github.com/RenCloud/scs-sdk-plugin) (`plugin/LICENSE`). The SCS SDK headers have their own
license (`plugin/scs_sdk/sdk_license.txt`). Save decoding follows SIIDecryptSharp (`server/LICENSE.SIIDecryptSharp`). Go libraries: `THIRD-PARTY.txt`.
