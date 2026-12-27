package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxSavePaths  = 32
	maxArrayItems = 1 << 20
	maxValues     = 100000
)

// savePath selects values, as in "economy.player>assigned_truck>accessories,license_plate".
type savePath struct {
	text  string
	unit  string
	steps []string
	keys  []string
}

var savePathSyntax = regexp.MustCompile(`^(\w+)\.(\w+(?:>\w+){0,7}(?:,\w+){0,15})$`)

func parseSavePaths(text string) []savePath {
	var out []savePath
	for _, p := range strings.Split(text, ";") {
		p = strings.TrimSpace(p)
		m := savePathSyntax.FindStringSubmatch(p)
		if m == nil || len(out) >= maxSavePaths {
			continue
		}
		steps := strings.Split(m[2], ">")
		out = append(out, savePath{p, m[1], steps[:len(steps)-1], strings.Split(steps[len(steps)-1], ",")})
	}
	return out
}

func pathsText(paths []savePath) string {
	texts := make([]string, len(paths))
	for i, p := range paths {
		texts[i] = p.text
	}
	return strings.Join(texts, ";")
}

type siiUnit struct {
	values map[string]string
	arrays map[string][]*string
}

// selectValues reads a text SII file. A save caught mid-write lacks its closing brace and is refused.
func selectValues(text []byte, paths []savePath) (map[string]any, error) {
	wanted, rootTypes := map[string]bool{}, map[string]bool{}
	for _, p := range paths {
		rootTypes[p.unit] = true
		for _, k := range append(append([]string{}, p.steps...), p.keys...) {
			wanted[k] = true
		}
	}
	units, roots := map[string]*siiUnit{}, map[string]*siiUnit{}
	var current *siiUnit
	id, inUnit, closed := "", false, false
	unit := func() *siiUnit {
		u := &siiUnit{map[string]string{}, map[string][]*string{}}
		units[id] = u
		return u
	}
	for len(text) > 0 {
		var raw []byte
		raw, text, _ = bytes.Cut(text, []byte{'\n'})
		raw = bytes.TrimSuffix(raw, []byte{'\r'})
		if string(raw) == "}" {
			closed = closed || !inUnit
			inUnit, current = false, nil
			continue
		}
		if !inUnit {
			kind, rest, ok := bytes.Cut(raw, []byte(" : "))
			if !ok || len(kind) == 0 || !bytes.HasSuffix(rest, []byte(" {")) {
				continue
			}
			inUnit, id = true, string(rest[:len(rest)-2])
			if k := string(kind); rootTypes[k] && roots[k] == nil {
				current = unit()
				roots[k] = current
			}
			continue
		}
		if len(raw) < 2 || raw[0] != ' ' {
			continue
		}
		keyBytes, valueBytes, ok := bytes.Cut(raw[1:], []byte(": "))
		if !ok || len(keyBytes) == 0 {
			continue
		}
		name, index, isItem := bytes.Cut(keyBytes, []byte{'['})
		if !wanted[string(name)] {
			continue
		}
		if current == nil {
			current = unit()
		}
		value := strings.ToValidUTF8(strings.TrimSpace(string(valueBytes)), "\uFFFD")
		if !isItem {
			current.values[string(name)] = value
			continue
		}
		items := current.arrays[string(name)]
		if n, err := strconv.Atoi(strings.TrimSuffix(string(index), "]")); err == nil && n >= 0 && n < maxArrayItems {
			for len(items) <= n {
				items = append(items, nil)
			}
			items[n] = &value
		} else {
			items = append(items, &value)
		}
		current.arrays[string(name)] = items
	}
	if !closed {
		return nil, errors.New("the save ends before its closing brace")
	}
	w := &siiWalker{units: units}
	out := map[string]any{}
	for _, p := range paths {
		out[p.text] = nil
		if root := roots[p.unit]; root != nil {
			out[p.text] = w.walk(root, p, 0)
		}
	}
	if w.count > maxValues {
		return nil, fmt.Errorf("the paths reach more than %d values", maxValues)
	}
	return out, nil
}

type siiWalker struct {
	units map[string]*siiUnit
	count int
}

func (w *siiWalker) walk(u *siiUnit, p savePath, step int) any {
	if w.count > maxValues {
		return nil
	}
	if step < len(p.steps) {
		return w.follow(w.value(u, p.steps[step]), p, step+1)
	}
	if len(p.keys) == 1 {
		return w.value(u, p.keys[0])
	}
	fields := map[string]any{}
	for _, k := range p.keys {
		fields[k] = w.value(u, k)
	}
	return fields
}

func (w *siiWalker) follow(ids any, p savePath, step int) any {
	switch v := ids.(type) {
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = w.follow(item, p, step)
		}
		return out
	case string:
		if u := w.units[v]; u != nil {
			return w.walk(u, p, step)
		}
	}
	return nil
}

func (w *siiWalker) value(u *siiUnit, key string) any {
	one := func(s string) any {
		if s == "null" {
			return nil
		}
		return s
	}
	if items, ok := u.arrays[key]; ok {
		w.count += len(items)
		out := make([]any, len(items))
		for i, s := range items {
			if s != nil {
				out[i] = one(*s)
			}
		}
		return out
	}
	w.count++
	if v, ok := u.values[key]; ok {
		return one(v)
	}
	return nil
}

// ---- watching the save folder ----

type saveReadV1 struct {
	ID     int            `json:"id"`
	Slot   string         `json:"slot"`
	Time   int64          `json:"time"`
	Values map[string]any `json:"values"`
	Decode *saveDecodeV1  `json:"decode"`
}

type saveDecodeV1 struct {
	UnknownTypes []unknownType `json:"unknownTypes"`
	SkippedBytes int           `json:"skippedBytes"`
	SkippedSpans int           `json:"skippedSpans"`
}

type saveFailedV1 struct {
	Slot  string `json:"slot"`
	Time  int64  `json:"time"`
	Error string `json:"error"`
}

type saveAsk struct {
	paths []savePath
	after int64
	at    time.Time
	dir   string
}

type saveResult struct {
	id     int
	path   string
	at     time.Time
	key    string
	values map[string]any
	report decodeReport
}

type saveWatch struct {
	mu     sync.Mutex
	asks   map[string]saveAsk
	dir    string
	read   *saveResult
	failed *saveFailedV1
	nextID int

	failedPath  string
	failedAt    time.Time
	failedCount int
	lastRead    time.Time
}

var saves = &saveWatch{asks: map[string]saveAsk{}, nextID: int(time.Now().Unix() % (1 << 30))}

func (w *saveWatch) asked(q *appRequest, dir string) {
	if q.save == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asks[q.deviceID] = saveAsk{q.save, q.saveAfter, time.Now(), dir}
}

func slotOf(path string) string { return filepath.Base(filepath.Dir(path)) }

func (w *saveWatch) readFor(q *appRequest) (*saveReadV1, *saveFailedV1) {
	if q.save == nil {
		return nil, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.read == nil {
		return nil, w.failed
	}
	out := &saveReadV1{ID: w.read.id, Slot: slotOf(w.read.path), Time: w.read.at.UnixMilli()}
	if !q.hasSaveSeen || q.saveSeen != w.read.id {
		out.Values = map[string]any{}
		for _, p := range q.save {
			if v, ok := w.read.values[p.text]; ok {
				out.Values[p.text] = v
			}
		}
		if r := w.read.report; r.skippedSpans > 0 || len(r.unknown) > 0 {
			out.Decode = &saveDecodeV1{append([]unknownType{}, r.unknown...), r.skippedBytes, r.skippedSpans}
		}
	}
	return out, w.failed
}

func (w *saveWatch) loop() {
	for ; ; time.Sleep(500 * time.Millisecond) {
		guard("the save games", w.tick)
	}
}

func (w *saveWatch) tick() {
	now := time.Now()
	w.mu.Lock()
	var paths []savePath
	var after int64 = -1
	var latest time.Time
	dir, seen := w.dir, map[string]bool{}
	for device, a := range w.asks {
		if now.Sub(a.at) >= 2*time.Second {
			delete(w.asks, device)
			continue
		}
		if a.at.After(latest) {
			latest, dir = a.at, a.dir
		}
		if after < 0 || a.after < after {
			after = a.after
		}
		for _, p := range a.paths {
			if !seen[p.text] {
				seen[p.text] = true
				paths = append(paths, p)
			}
		}
	}
	if !game.running() {
		dir = ""
	}
	if dir != w.dir {
		w.dir, w.read, w.failed = dir, nil, nil
	}
	previous := w.read
	w.mu.Unlock()
	if dir == "" || len(paths) == 0 {
		return
	}
	path, at := newestSave(dir)
	// Wait until the file has been quiet for a moment: the game may still be writing.
	if path == "" || now.Sub(at) < 300*time.Millisecond || at.UnixMilli() <= after {
		return
	}
	sort.Slice(paths, func(i, j int) bool { return paths[i].text < paths[j].text })
	key := pathsText(paths)
	if previous != nil && previous.path == path && previous.at.Equal(at) && (previous.key == key || now.Sub(w.lastRead) < 5*time.Second) {
		return
	}
	sameFailure := path == w.failedPath && at.Equal(w.failedAt)
	if sameFailure && w.failedCount >= 3 {
		return
	}
	w.lastRead = now
	text, report, err := decodeSii(path)
	var values map[string]any
	if err == nil {
		values, err = selectValues(text, paths)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err != nil {
		if !sameFailure {
			w.failedCount = 0
		}
		w.failedPath, w.failedAt = path, at
		if w.failedCount++; w.failedCount == 3 {
			logf("cannot read save %s: %v", slotOf(path), err)
			w.failed = &saveFailedV1{slotOf(path), at.UnixMilli(), "InvalidDataException"}
		}
		return
	}
	w.nextID++
	w.read, w.failed = &saveResult{w.nextID, path, at, key, values, report}, nil
	logf("read save %s in %d ms", slotOf(path), time.Since(now).Milliseconds())
}

func newestSave(dir string) (string, time.Time) {
	entries, _ := os.ReadDir(dir)
	best, newest := "", time.Time{}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name(), "game.sii")
		if s, err := os.Stat(p); err == nil && s.ModTime().After(newest) {
			best, newest = p, s.ModTime()
		}
	}
	return best, newest
}
