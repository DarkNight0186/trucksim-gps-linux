package main

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

const voicePath = "/api/voice/"

type server struct {
	devices *deviceStore
	pairing *pairing
	voice   *voiceServer
	asks    *approvals
	search  *gameSearch
	window  *nativeWindow // nil without a window
	ready   atomic.Bool   // false while the keyring is being opened
	port    int
}

type reply struct {
	status      int
	contentType string
	body        []byte
}

func jsonReply(status int, v any) reply {
	b, err := json.Marshal(v)
	if err != nil {
		logf("cannot encode a reply: %v", err)
		return textReply(500, "Internal Server Error")
	}
	return reply{status, "application/json; charset=utf-8", b}
}

func errorReply(status int, code string) reply {
	return jsonReply(status, map[string]string{"error": code})
}

func textReply(status int, text string) reply { return reply{status, "text/plain", []byte(text)} }

func isLoopback(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func hostOnly(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.Trim(host, "[]")
}

// addressedByIP refuses host names: a browser tricked by DNS rebinding sends its own.
func addressedByIP(r *http.Request) bool {
	h := hostOnly(r.Host)
	return h == "localhost" || net.ParseIP(h) != nil
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if e := recover(); e != nil {
			logf("error handling %s: %v", r.URL.Path, e)
			http.Error(w, "Internal Server Error", 500)
		}
	}()
	limit := int64(64 << 10)
	if strings.HasPrefix(r.URL.Path, "/api/game/files") {
		limit = 512 << 10
	} else if strings.HasPrefix(r.URL.Path, voicePath) {
		limit = 4 << 20
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	out, pair := s.route(r)
	h := w.Header()
	h.Set("Content-Type", out.contentType)
	h.Set("Cache-Control", "no-cache")
	h.Set("Keep-Alive", "timeout=30")
	if pair != "" {
		h["X-TSGPS-Pair"] = []string{pair}
	}
	w.WriteHeader(out.status)
	w.Write(out.body)
}

// route returns the reply and the value of the X-TSGPS-Pair header.
func (s *server) route(r *http.Request) (reply, string) {
	path := strings.TrimRight(r.URL.Path, "/")
	if path == "" {
		if r.Method != "GET" {
			return textReply(405, "Method Not Allowed"), ""
		}
		return reply{200, "text/html; charset=utf-8", []byte(statusPage)}, ""
	}
	if path == "/logo.svg" && r.Method == "GET" {
		return reply{200, "image/svg+xml", []byte(logo)}, ""
	}
	if path == "/local" || strings.HasPrefix(path, "/local/") {
		return s.local(r, path), ""
	}
	if !s.ready.Load() {
		return errorReply(503, "starting"), ""
	}
	device := r.Header.Get("X-TSGPS-Device")
	if !isHexID(device, 32) {
		device = ""
	}
	if device == "" && !strings.HasPrefix(path, "/api/pair/") {
		return errorReply(403, "device_required"), ""
	}
	if device != "" && r.Header.Get("X-TSGPS-Pair") == "new" {
		s.devices.clearRemoved(device)
	}
	removed := device != "" && s.devices.isRemoved(device)
	if removed && path != "/api/pair/hello" && path != "/api/pair/complete" && path != "/api/pair/unlink" {
		return errorReply(403, "device_removed"), ""
	}
	name := r.Header.Get("X-TSGPS-Device-Name")
	if device != "" && !removed && !strings.HasPrefix(path, "/api/pair/") && !s.devices.allowed(device) {
		s.asks.ask(device, r, name)
		return errorReply(403, "approval_required"), ""
	}
	out, known := s.handle(r, path, device)
	if !known {
		return textReply(404, "404 Not Found"), ""
	}
	if device == "" {
		return out, ""
	}
	if removed {
		if s.devices.isRemoved(device) {
			return out, "removed"
		}
		return out, ""
	}
	if path == "/api/pair/unlink" || !s.devices.allowed(device) {
		return out, ""
	}
	if s.devices.key(device) != nil {
		s.devices.touch(device, name, methodDirect)
		return out, ""
	}
	s.devices.touch(device, name, methodManual)
	return out, "offer"
}

func (s *server) handle(r *http.Request, path, device string) (reply, bool) {
	if action, ok := strings.CutPrefix(path, voicePath); ok {
		if r.Method != "POST" {
			return textReply(405, "Method Not Allowed"), true
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return errorReply(400, "invalid_request"), true
		}
		return s.voice.handle(action, device, body)
	}
	method := map[string]string{
		"/api/ets2/telemetry": "GET POST", "/api/game/state": "GET", "/api/game/profiles": "GET", "/api/game/profile": "GET",
		"/api/game/files": "POST", "/api/truckersmp/players": "GET", "/api/pair/hello": "GET", "/api/pair/complete": "POST",
		"/api/pair/complete-lan": "POST", "/api/pair/warmup": "POST", "/api/pair/unlink": "POST",
	}[path]
	if method == "" {
		return reply{}, false
	}
	if !strings.Contains(" "+method+" ", " "+r.Method+" ") {
		return textReply(405, "Method Not Allowed"), true
	}
	switch path {
	case "/api/ets2/telemetry":
		return jsonReply(200, readTelemetry(parseAppRequest(device, r.Header))), true
	case "/api/truckersmp/players":
		return reply{200, "application/octet-stream", readTruckersPlayers()}, true
	case "/api/pair/hello":
		return jsonReply(200, s.identity(nil)), true
	case "/api/pair/warmup":
		// Relay connections through the vendor's cloud are not part of this port.
		if device == "" || s.devices.key(device) == nil {
			return errorReply(404, "not_linked"), true
		}
		return jsonReply(200, map[string]bool{"ready": false}), true
	case "/api/pair/complete", "/api/pair/complete-lan", "/api/pair/unlink":
		return s.pair(r, path), true
	}
	return s.game(r, path), true
}

type pcIdentity struct {
	DeviceKey     *string `json:"deviceKey"`
	PcID          string  `json:"pcId"`
	Name          string  `json:"name"`
	ServerVersion int     `json:"serverVersion"`
	Standby       bool    `json:"standby"`
	StandbyRenew  bool    `json:"standbyRenew"`
}

func (s *server) identity(key []byte) pcIdentity {
	id := pcIdentity{PcID: s.devices.file.PcID, Name: pcName(), ServerVersion: protocolVersion}
	if key != nil {
		id.DeviceKey = ptr(b64(key))
	}
	return id
}

func (s *server) pair(r *http.Request, path string) reply {
	var q struct{ DeviceID, DeviceName, Proof, Nonce string }
	b, err := io.ReadAll(r.Body)
	if err != nil || json.Unmarshal(b, &q) != nil || !isHexID(q.DeviceID, 32) {
		return errorReply(400, "invalid_request")
	}
	if path == "/api/pair/complete-lan" {
		// The approval counts for one link: a linked device that asks again needs a new one, or anyone who
		// overheard its id could take its place.
		s.asks.ask(q.DeviceID, r, q.DeviceName)
		if !s.asks.takeLink(r.Context(), q.DeviceID) {
			return errorReply(403, "approval_required")
		}
		key := s.devices.link(q.DeviceID, q.DeviceName)
		logf("%q linked by address", q.DeviceName)
		return jsonReply(200, s.identity(key))
	}
	if q.Proof == "" || q.Nonce == "" {
		return errorReply(400, "invalid_request")
	}
	if path == "/api/pair/unlink" {
		if !s.devices.unlink(q.DeviceID, q.Proof, q.Nonce) {
			return errorReply(404, "not_linked")
		}
		logf("a device unlinked itself")
		return jsonReply(200, struct{}{})
	}
	secret := s.pairing.complete(q.DeviceID, q.Proof, q.Nonce)
	if secret == nil {
		return errorReply(404, "no_session")
	}
	s.asks.forget(q.DeviceID)
	key := s.devices.link(q.DeviceID, q.DeviceName)
	logf("%q linked by QR code", q.DeviceName)
	plain, _ := json.Marshal(s.identity(key))
	env, err := sealEnvelope(secret, plain)
	if err != nil {
		return textReply(500, "Internal Server Error")
	}
	return jsonReply(200, map[string]string{"env": env})
}

// game serves profile data, which says more about the user than telemetry does.
func (s *server) game(r *http.Request, path string) reply {
	if !addressedByIP(r) {
		return textReply(403, "Forbidden")
	}
	query := r.URL.Query()
	key := query.Get("game")
	if key != "ets2" && key != "ats" {
		return textReply(400, "Missing or invalid 'game' parameter (expected ets2 or ats)")
	}
	paths := parseSavePaths(r.Header.Get("X-TSGPS-Profile-Keys"))
	switch path {
	case "/api/game/state":
		return jsonReply(200, struct {
			GameRunning bool    `json:"gameRunning"`
			Game        string  `json:"game"`
			Revision    int     `json:"revision"`
			SteamName   *string `json:"steamName"`
		}{game.runningAs(key), key, profiles.state(key, paths), steamName()})
	case "/api/game/profiles":
		return jsonReply(200, struct {
			Game     string           `json:"game"`
			Profiles []profileListing `json:"profiles"`
		}{key, listProfiles(key)})
	case "/api/game/files":
		var q struct{ Mod, Workshop []string }
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return textReply(400, "Bad Request")
		}
		json.Unmarshal(b, &q)
		return jsonReply(200, describeFiles(key, q.Mod, q.Workshop))
	}
	id, kind := query.Get("id"), query.Get("type")
	if _, ok := decodeName(id); !ok || kind != "local" && kind != "steam" || len(paths) == 0 {
		return textReply(400, "Missing or invalid 'id'/'type' parameters or keys")
	}
	return jsonReply(200, readProfile(key, id, kind, paths))
}

func (s *server) serve(l net.Listener) error {
	h := &http.Server{Handler: s, IdleTimeout: 30 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, MaxHeaderBytes: 64 << 10}
	if err := h.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
