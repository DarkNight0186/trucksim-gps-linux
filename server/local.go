package main

import (
	_ "embed"
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"
)

//go:embed status.html
var statusPage string

//go:embed logo.svg
var logo string

//go:embed local.html
var localPage string

type localDevice struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Linked    bool      `json:"linked"`
	Connected bool      `json:"connected"`
	LastSeen  time.Time `json:"lastSeen"`
}

// local is the control page. Only this computer can open it, and only its own script can change anything:
// the custom header makes a browser ask first when another site tries, and the answer is no.
func (s *server) local(r *http.Request, path string) reply {
	if !isLoopback(r) || !addressedByIP(r) {
		return textReply(404, "404 Not Found")
	}
	if path == "/local" && r.Method == "GET" {
		return reply{200, "text/html; charset=utf-8", []byte(localPage)}
	}
	if r.Header.Get("X-Local") != "1" {
		return textReply(403, "Forbidden")
	}
	command := strings.TrimPrefix(path, "/local/")
	if r.Method == "GET" && command == "state" {
		return s.localReply("")
	}
	if r.Method != "POST" {
		return textReply(404, "404 Not Found")
	}
	query := r.URL.Query()
	if command == "show" {
		if s.window == nil {
			return textReply(409, "No window")
		}
		s.window.send("show", query.Get("token"))
		return s.localReply("")
	}
	if command == "quit" {
		logf("stopped from the control page")
		time.AfterFunc(300*time.Millisecond, func() { os.Exit(0) })
		return s.localReply("")
	}
	argument := query.Get("id")
	if command == "addgame" {
		argument = query.Get("path")
	}
	note, ok := s.act(command, argument)
	if !ok {
		return textReply(404, "404 Not Found")
	}
	if command == "sound" {
		return jsonReply(200, map[string]string{"sound": note})
	}
	return s.localReply(note)
}

// act does what a button of the window or of the control page asks for. The note is for the user.
func (s *server) act(command, argument string) (note string, ok bool) {
	switch command {
	case "pair":
		s.pairing.start()
	case "cancel":
		s.pairing.cancel()
	case "remove":
		s.asks.forget(argument)
		s.devices.remove(argument)
	case "approve":
		if p, ok := s.asks.decide(argument, true); ok {
			s.devices.approve(p.ID, p.Name)
			logf("%q approved", p.Name)
		}
	case "refuse":
		if p, ok := s.asks.decide(argument, false); ok {
			logf("%q refused", p.Name)
		}
	case "setup":
		if failures := installPlugins(findGames()); len(failures) > 0 {
			return "Could not install the plugin. " + strings.Join(failures, " "), true
		}
		return "Plugin installed. Restart the game if it is running.", true
	case "search":
		s.search.start()
	case "addgame":
		root := gameRootOf(argument)
		if root == "" {
			return "There is no ETS2 or ATS in this folder. Choose the folder that contains bin and base.scs.", true
		}
		if err := saveGame(root); err != nil {
			return "Could not remember the folder: " + err.Error(), true
		}
		return "Game added.", true
	case "sound":
		pcm, rate := testSound()
		if err := s.voice.audio.play(&s.voice.audio.effect, "", pcm, rate); err != nil {
			return "Cannot play sound: " + err.Error(), true
		}
		return "Playing. If you hear nothing, check the volume of " + appName + " in your sound settings.", true
	default:
		return "", false
	}
	return "", true
}

func (s *server) localReply(note string) reply {
	state := s.localState()
	if note != "" {
		state["note"] = note
	}
	return jsonReply(200, state)
}

func (s *server) localState() map[string]any {
	state := map[string]any{"version": buildVersion(), "name": pcName(), "port": s.port, "addresses": connectCandidates()}
	if g := game.info(); g != nil {
		r := sample()
		state["game"] = map[string]any{"key": g.key, "proton": g.proton, "version": game.version(), "telemetry": r.active()}
	}
	state["starting"] = !s.ready.Load()
	devices := []localDevice{}
	for _, d := range s.devices.list() {
		devices = append(devices, localDevice{d.DeviceID, d.Name, d.linked(), d.connected(), d.LastSeenAt})
	}
	state["devices"], state["pending"], state["keyring"] = devices, s.asks.list(), s.devices.hasKeyring()
	installs := []map[string]any{}
	for _, g := range findGames() {
		installs = append(installs, map[string]any{"key": g.key, "proton": g.proton, "installed": g.installed(), "folder": filepath.Dir(filepath.Dir(g.folder)),
			"flatpak": strings.Contains(g.folder, "/com.valvesoftware.Steam/")})
	}
	state["installs"], state["search"] = installs, s.search.state()
	if p := s.pairing.live(); p != nil {
		if png, err := qrcode.Encode(p.uri, qrcode.Medium, 600); err == nil {
			state["qr"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
			state["qrSeconds"] = int(time.Until(p.expires).Seconds())
		}
	}
	return state
}
