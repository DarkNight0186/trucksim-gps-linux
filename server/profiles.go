package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const maxDescribed = 4096

type profileFolder struct {
	id, name, kind    string
	sii, configLocal  string
	siiAt, configAt   *int64
	valuesKey, values string
}

func writtenAt(path string) *int64 {
	if path == "" {
		return nil
	}
	s, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return ptr(s.ModTime().UnixMilli())
}

func sameTime(a, b *int64) bool { return a == b || a != nil && b != nil && *a == *b }

// decodeName turns the hex folder name of a profile into its display name.
func decodeName(id string) (string, bool) {
	b, err := hex.DecodeString(id)
	if err != nil || len(b) == 0 {
		return "", false
	}
	if !utf8.Valid(b) {
		return strings.ToValidUTF8(string(b), "\uFFFD"), true
	}
	return string(b), true
}

func existing(parts ...string) string {
	p := filepath.Join(parts...)
	if s, err := os.Stat(p); err != nil || s.IsDir() {
		return ""
	}
	return p
}

func subfolders(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if s, err := os.Stat(filepath.Join(dir, e.Name())); err == nil && s.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

func steamProfileRoots(key string) (out []string) {
	for _, root := range steamRoots() {
		found, _ := filepath.Glob(filepath.Join(root, "userdata/*", gameApps[key], "remote/profiles"))
		out = append(out, found...)
	}
	return
}

func scanProfiles(key string) []*profileFolder {
	documents := documentsRoot(key)
	var out []*profileFolder
	add := func(kind, id, sii, config string) {
		if name, ok := decodeName(id); ok && (sii != "" || config != "") {
			out = append(out, &profileFolder{id: id, name: name, kind: kind, sii: sii, configLocal: config, siiAt: writtenAt(sii), configAt: writtenAt(config)})
		}
	}
	for _, id := range subfolders(filepath.Join(documents, "profiles")) {
		add("local", id, existing(documents, "profiles", id, "profile.sii"), existing(documents, "profiles", id, "config_local.cfg"))
	}
	roots := steamProfileRoots(key)
	ids := subfolders(filepath.Join(documents, "steam_profiles"))
	for _, r := range roots {
		ids = append(ids, subfolders(r)...)
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[strings.ToLower(id)] {
			continue
		}
		seen[strings.ToLower(id)] = true
		sii := ""
		for _, r := range roots {
			if sii = existing(r, id, "profile.sii"); sii != "" {
				break
			}
		}
		add("steam", id, sii, existing(documents, "steam_profiles", id, "config_local.cfg"))
	}
	return out
}

// profileWatch polls the profiles of the running game and counts a revision for every change.
type profileWatch struct {
	mu       sync.Mutex
	revision map[string]int
	known    map[string]map[string]*profileFolder
	keys     []savePath
	configs  struct {
		path   string
		at     time.Time
		values map[string]string
	}
}

var profiles = &profileWatch{revision: map[string]int{}, known: map[string]map[string]*profileFolder{}}

func (w *profileWatch) state(key string, keys []savePath) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(keys) > 0 {
		w.keys = keys
	}
	return w.revision[key]
}

func (w *profileWatch) dir(key, kind, id string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if p := w.known[key][kind+"/"+id]; p != nil && p.sii != "" {
		return filepath.Dir(p.sii)
	}
	return ""
}

func watchGame() {
	pid := 0
	for ; ; time.Sleep(time.Second) {
		g := game.info()
		if g == nil {
			pid = 0
			continue
		}
		if g.pid != pid {
			pid = g.pid
			gameLog.reset()
			gameFiles.reset()
		}
		guard("the game's profiles", func() { profiles.poll(g.key) })
		guard("the game log", func() {
			if game.version() == nil {
				readLogVersion(g)
			}
			gameLog.poll(g)
		})
		guard("a mod's log", func() { gameFiles.poll(g) })
	}
}

func (w *profileWatch) poll(key string) {
	found := scanProfiles(key)
	w.mu.Lock()
	known, keys := w.known[key], w.keys
	w.mu.Unlock()
	// A folder that is briefly unreadable must not count as every profile deleted.
	if len(found) == 0 && len(known) > 0 {
		return
	}
	keysText := pathsText(keys)
	current, changed := map[string]*profileFolder{}, len(known) == 0 && len(found) > 0
	for _, p := range found {
		name := p.kind + "/" + p.id
		current[name] = p
		old := known[name]
		if old != nil && sameTime(p.siiAt, old.siiAt) && old.valuesKey == keysText {
			p.values, p.valuesKey = old.values, old.valuesKey
		} else if len(keys) > 0 && p.sii != "" {
			values, err := readSii(p.sii, keys)
			if err != nil {
				logOnce(p.sii, "cannot read %s: %v", p.sii, err)
				if old != nil {
					p.siiAt, p.values, p.valuesKey = old.siiAt, old.values, old.valuesKey
				}
			} else {
				text, _ := json.Marshal(values)
				p.values, p.valuesKey = string(text), keysText
			}
		} else {
			p.valuesKey = keysText
		}
		if old == nil {
			changed = changed || len(known) > 0
			continue
		}
		siiChanged := !sameTime(p.siiAt, old.siiAt) && (len(keys) == 0 || old.valuesKey != keysText || p.values != old.values)
		changed = changed || siiChanged || !sameTime(p.configAt, old.configAt)
	}
	for name := range known {
		changed = changed || current[name] == nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.known[key] = current
	if changed {
		w.revision[key]++
	}
}

var configLine = regexp.MustCompile(`^\s*uset\s+(\S+)\s+"([^"]*)"`)

func (w *profileWatch) configFor(names []string, profileDir string) map[string]*string {
	out := map[string]*string{}
	var values map[string]string
	if profileDir != "" {
		values = w.config(filepath.Join(profileDir, "config.cfg"))
	}
	for _, n := range names {
		out[n] = nil
		if v, ok := values[n]; ok {
			out[n] = &v
		}
	}
	return out
}

func (w *profileWatch) config(path string) map[string]string {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if c := &w.configs; c.path == path && c.at.Equal(info.ModTime()) {
		return c.values
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	values := map[string]string{}
	for s := bufio.NewScanner(bytes.NewReader(b)); s.Scan(); {
		if m := configLine.FindStringSubmatch(s.Text()); m != nil {
			values[m[1]] = m[2]
		}
	}
	w.configs.path, w.configs.at, w.configs.values = path, info.ModTime(), values
	return values
}

type profileListing struct {
	ID                    string `json:"id"`
	Name                  string `json:"name"`
	Type                  string `json:"type"`
	ProfileSiiWritten     *int64 `json:"profileSiiWritten"`
	ConfigLocalCfgWritten *int64 `json:"configLocalCfgWritten"`
}

func listProfiles(key string) []profileListing {
	out := []profileListing{}
	for _, p := range scanProfiles(key) {
		out = append(out, profileListing{p.id, p.name, p.kind, p.siiAt, p.configAt})
	}
	return out
}

type profileValues struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Type   string         `json:"type"`
	Values map[string]any `json:"values"`
	Error  *string        `json:"error"`
}

func readProfile(key, id, kind string, paths []savePath) profileValues {
	name, _ := decodeName(id)
	out := profileValues{ID: id, Name: name, Type: kind}
	path := ""
	if kind == "local" {
		path = existing(documentsRoot(key), "profiles", id, "profile.sii")
	} else {
		for _, r := range steamProfileRoots(key) {
			if path = existing(r, id, "profile.sii"); path != "" {
				break
			}
		}
	}
	if path == "" {
		out.Error = ptr("profile_sii_missing")
		return out
	}
	values, err := readSii(path, paths)
	if err != nil {
		logf("cannot read %s: %v", path, err)
		out.Error = ptr("read_failed")
		return out
	}
	out.Values = values
	return out
}

type modEntry struct {
	Dir         bool   `json:"dir"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Size        *int64 `json:"size,omitempty"`
}

func plainName(name string) bool {
	return name != "" && len(name) <= 255 && name != "." && name != ".." && !strings.ContainsAny(name, "\"<>|:*?\\/") &&
		!strings.ContainsFunc(name, func(r rune) bool { return r < 32 })
}

func describeFiles(key string, mods, workshop []string) map[string]map[string]modEntry {
	out := map[string]map[string]modEntry{"mod": {}, "workshop": {}}
	folder := filepath.Join(documentsRoot(key), "mod")
	for i, name := range mods {
		if i >= maxDescribed {
			break
		}
		if !plainName(name) {
			continue
		}
		path := filepath.Join(folder, name)
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		entry := modEntry{Dir: info.IsDir()}
		if info.Mode().IsRegular() {
			if print, size, err := fingerprint(path, info); err == nil {
				entry.Fingerprint, entry.Size = print, &size
			}
		}
		out["mod"][name] = entry
	}
	libraries := steamLibraries()
	for i, id := range workshop {
		if i >= maxDescribed {
			break
		}
		if _, err := strconv.ParseUint(id, 10, 64); err != nil {
			continue
		}
		for _, l := range libraries {
			if s, err := os.Stat(filepath.Join(l, "steamapps/workshop/content", gameApps[key], id)); err == nil && s.IsDir() {
				out["workshop"][id] = modEntry{Dir: true}
				break
			}
		}
	}
	return out
}

type cachedPrint struct {
	size int64
	at   time.Time
	hash string
}

var prints sync.Map

// fingerprint hashes the first and last MiB and the length: enough to tell mod builds apart without reading gigabytes.
func fingerprint(path string, info os.FileInfo) (string, int64, error) {
	if c, ok := prints.Load(path); ok && c.(cachedPrint).at.Equal(info.ModTime()) && c.(cachedPrint).size == info.Size() {
		return c.(cachedPrint).hash, info.Size(), nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	size := info.Size()
	n := min(int64(1<<20), size)
	h := sha256.New()
	for _, at := range []int64{0, size - n} {
		if _, err := io.CopyN(h, io.NewSectionReader(f, at, n), n); err != nil {
			return "", 0, err
		}
	}
	binary.Write(h, binary.LittleEndian, size)
	hash := hex.EncodeToString(h.Sum(nil))
	prints.Store(path, cachedPrint{size, info.ModTime(), hash})
	return hash, size, nil
}
