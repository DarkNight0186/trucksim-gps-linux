package main

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// appRequest is what the app asks for in the headers of a telemetry request.
type appRequest struct {
	deviceID     string
	hasQuickSave bool
	quickSave    uint32
	save         []savePath
	saveAfter    int64
	hasSaveSeen  bool
	saveSeen     int
	config       []string
	log          []string
	logSession   int
	logNext      int
	modules      []string
	profileType  string
	profileID    string
	files        []fileAsk

	hasEvents     bool
	eventsSession int64
	eventsSeq     uint32

	recipeSerial uint32
	recipe       []byte
	pressRequest uint32
	pressTarget  uint32
}

type fileAsk struct {
	name, template string
	patterns       []string
	session, next  int
}

var fileAskName = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

func splitList(value string, limit int) []string {
	var out []string
	for _, v := range strings.Split(value, ",") {
		if v = strings.TrimSpace(v); v != "" && len(out) < limit {
			out = append(out, v)
		}
	}
	return out
}

func unescape(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		return u
	}
	return s
}

// numberPair parses "12:34".
func numberPair(s string) (a, b uint64, ok bool) {
	x, y, found := strings.Cut(s, ":")
	a, err1 := strconv.ParseUint(x, 10, 63)
	b, err2 := strconv.ParseUint(y, 10, 32)
	return a, b, found && err1 == nil && err2 == nil
}

func parseAppRequest(deviceID string, h http.Header) *appRequest {
	q := &appRequest{deviceID: deviceID}
	get := func(name string) string { return h.Get("X-TSGPS-" + name) }
	if v, err := strconv.ParseUint(get("Quick-Save"), 10, 32); err == nil {
		q.hasQuickSave, q.quickSave = true, uint32(v)
	}
	if q.save = parseSavePaths(get("Save")); q.save != nil {
		if v, err := strconv.ParseUint(get("Save-After"), 10, 63); err == nil {
			q.saveAfter = int64(v)
		}
		if v, err := strconv.ParseUint(get("Save-Seen"), 10, 31); err == nil {
			q.hasSaveSeen, q.saveSeen = true, int(v)
		}
	}
	q.config = splitList(get("Config"), 32)
	for _, p := range splitList(get("Log"), 64) {
		if p = unescape(p); len(p) <= 256 && len(q.log) < maxPatterns {
			q.log = append(q.log, p)
		}
	}
	if a, b, ok := numberPair(get("Log-Seen")); ok {
		q.logSession, q.logNext = int(a), int(b)
	}
	for _, m := range splitList(get("Module"), 64) {
		if len(m) <= 64 && plainName(m) && len(q.modules) < 8 {
			q.modules = append(q.modules, m)
		}
	}
	if kind, id, ok := strings.Cut(get("Profile"), "/"); ok && (kind == "local" || kind == "steam") {
		if _, valid := decodeName(id); valid {
			q.profileType, q.profileID = kind, id
		}
	}
	for _, entry := range splitList(get("Files"), 64) {
		if f := parseFileAsk(entry); f != nil && len(q.files) < maxWatched && q.file(f.name) == nil {
			q.files = append(q.files, *f)
		}
	}
	for _, seen := range splitList(get("Files-Seen"), 64) {
		name, rest, _ := strings.Cut(seen, ":")
		if a, b, ok := numberPair(rest); ok {
			if f := q.file(name); f != nil {
				f.session, f.next = int(a), int(b)
			}
		}
	}
	if a, b, ok := numberPair(get("Events-Seen")); ok {
		q.hasEvents, q.eventsSession, q.eventsSeq = true, int64(a), uint32(b)
	}
	if serial, text, ok := strings.Cut(get("Infotainment-Recipe"), ":"); ok {
		v, err := strconv.ParseUint(serial, 10, 32)
		if recipe := unescape(text); err == nil && v != 0 && recipe != "" && len(recipe) <= infotainmentRecipe {
			q.recipeSerial, q.recipe = uint32(v), []byte(recipe)
		}
	}
	if a, b, ok := numberPair(get("Infotainment-Press")); ok && a != 0 && a <= 1<<32-1 {
		q.pressRequest, q.pressTarget = uint32(a), uint32(b)
	}
	return q
}

func (q *appRequest) file(name string) *fileAsk {
	for i := range q.files {
		if q.files[i].name == name {
			return &q.files[i]
		}
	}
	return nil
}

func parseFileAsk(entry string) *fileAsk {
	parts := strings.Split(entry, "|")
	for i := range parts {
		parts[i] = unescape(parts[i])
	}
	if len(parts) < 3 || len(parts) > 2+maxPatterns || !fileAskName.MatchString(parts[0]) || len(parts[1]) > 200 {
		return nil
	}
	if _, _, ok := splitTemplate(parts[1]); !ok {
		return nil
	}
	for _, p := range parts[2:] {
		if p == "" || len(p) > 256 {
			return nil
		}
	}
	return &fileAsk{name: parts[0], template: parts[1], patterns: parts[2:]}
}
