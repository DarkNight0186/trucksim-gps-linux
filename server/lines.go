package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dlclark/regexp2"
)

// The app sends .NET regular expressions and gets back the matching lines of the game log or of a mod's log.

const (
	maxWatched       = 4
	maxPatterns      = 8
	maxLines         = 5000
	maxLinesPerReply = 200
	maxReadBytes     = 1 << 20
	maxLineBytes     = 16 << 10
	askLasts         = 10 * time.Second
	matchTimeout     = 20 * time.Millisecond
)

type linesV1 struct {
	Session int      `json:"session"`
	Next    int      `json:"next"`
	Lines   []string `json:"lines"`
	More    bool     `json:"more"`
	Exists  *bool    `json:"exists,omitempty"`
}

type watchedPattern struct {
	regex *regexp2.Regexp
	at    time.Time
}

type watchedFile struct {
	template  string
	patterns  map[string]*watchedPattern
	at        time.Time
	rescan    bool
	session   int
	first     int
	lines     []string
	exists    bool
	unread    bool
	path      string
	inode     uint64
	offset    int64
	remainder []byte
}

type lineWatch struct {
	mu      sync.Mutex
	isLog   bool // the game's own log, not a file named by the app
	files   map[string]*watchedFile
	refused map[string]bool
	session int
}

func newLineWatch(isLog bool) *lineWatch {
	return &lineWatch{isLog: isLog, files: map[string]*watchedFile{}, refused: map[string]bool{}, session: int(time.Now().Unix() % (1 << 30))}
}

var gameLog, gameFiles = newLineWatch(true), newLineWatch(false)

func (w *lineWatch) refuse(pattern string) {
	if len(w.refused) >= 64 {
		w.refused = map[string]bool{}
	}
	w.refused[pattern] = true
}

func (w *lineWatch) restart(f *watchedFile) {
	w.session++
	f.session, f.first, f.lines, f.unread = w.session, 0, nil, true
	f.path, f.inode, f.offset, f.remainder = "", 0, 0, nil
}

func (w *lineWatch) dropStale(now time.Time) {
	for name, f := range w.files {
		if now.Sub(f.at) >= askLasts {
			delete(w.files, name)
		}
	}
}

// ask registers the patterns and returns the lines the device has not seen.
func (w *lineWatch) ask(name, template string, patterns []string, session, next int) *linesV1 {
	now := time.Now()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.dropStale(now)
	f := w.files[name]
	if f == nil {
		if len(w.files) >= maxWatched {
			return nil
		}
		w.session++
		f = &watchedFile{template: template, patterns: map[string]*watchedPattern{}, session: w.session, rescan: true}
		w.files[name] = f
	}
	f.at = now
	if f.template != template {
		f.template, f.rescan = template, true
	}
	for p, known := range f.patterns {
		if now.Sub(known.at) >= askLasts {
			delete(f.patterns, p)
		}
	}
	for _, p := range patterns {
		if known := f.patterns[p]; known != nil {
			known.at = now
			continue
		}
		if len(f.patterns) >= maxPatterns || w.refused[p] {
			continue
		}
		regex, err := regexp2.Compile(p, regexp2.None)
		if err != nil {
			w.refuse(p)
			continue
		}
		regex.MatchTimeout = matchTimeout
		f.patterns[p], f.rescan = &watchedPattern{regex, now}, true
	}
	from := f.first
	if session == f.session {
		from = max(next, f.first)
	}
	from = min(from, f.first+len(f.lines))
	lines := f.lines[from-f.first:]
	if len(lines) > maxLinesPerReply {
		lines = lines[:maxLinesPerReply]
	}
	reply := &linesV1{Session: f.session, Next: from + len(lines), Lines: append([]string{}, lines...)}
	reply.More = f.rescan || f.unread || reply.Next < f.first+len(f.lines)
	if !w.isLog {
		reply.Exists = boolPtr(f.exists)
	}
	return reply
}

func (w *lineWatch) reset() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, f := range w.files {
		w.restart(f)
	}
}

func (w *lineWatch) poll(g *gameInfo) {
	w.mu.Lock()
	w.dropStale(time.Now())
	files := make([]*watchedFile, 0, len(w.files))
	for _, f := range w.files {
		files = append(files, f)
	}
	w.mu.Unlock()
	for _, f := range files {
		w.read(f, g)
	}
}

func (w *lineWatch) read(f *watchedFile, g *gameInfo) {
	w.mu.Lock()
	if f.rescan {
		f.rescan = false
		w.restart(f)
	}
	template, session := f.template, f.session
	patterns := map[string]*regexp2.Regexp{}
	for p, known := range f.patterns {
		patterns[p] = known.regex
	}
	offset, remainder, inode, oldPath := f.offset, f.remainder, f.inode, f.path
	w.mu.Unlock()

	path := ""
	if w.isLog {
		path = filepath.Join(g.home, gameFolders[g.key], "game.log.txt")
	} else {
		path = resolveTemplate(template, g)
	}
	var file *os.File
	var info os.FileInfo
	var err error
	if path != "" {
		if file, err = os.Open(path); err == nil {
			defer file.Close()
			info, err = file.Stat()
		}
	}
	if path == "" || err != nil || !info.Mode().IsRegular() || w.isLog && !currentLog(file, g.started) {
		w.mu.Lock()
		if f.session == session {
			if inode != 0 {
				w.restart(f)
			}
			f.exists, f.unread = false, false
		}
		w.mu.Unlock()
		return
	}
	id := info.Sys().(*syscall.Stat_t).Ino
	if inode != 0 && (path != oldPath || id != inode || info.Size() < offset) {
		w.mu.Lock()
		if f.session == session {
			w.restart(f)
			session = f.session
		}
		w.mu.Unlock()
		offset, remainder = 0, nil
	}
	fresh := make([]byte, min(info.Size()-offset, maxReadBytes))
	n, err := file.ReadAt(fresh, offset)
	if err != nil && err != io.EOF {
		return
	}
	fromStart := offset == int64(len(remainder))
	buffer := append(append([]byte{}, remainder...), fresh[:n]...)
	offset += int64(n)
	end := bytes.LastIndexByte(buffer, '\n') + 1
	remainder = append([]byte{}, buffer[end:min(len(buffer), end+maxLineBytes+1)]...)
	text := buffer[:end]
	if fromStart {
		text = bytes.TrimPrefix(text, []byte("\xEF\xBB\xBF"))
	}
	var matched []string
	slow := map[string]bool{}
	for len(text) > 0 {
		line, rest, _ := bytes.Cut(text, []byte{'\n'})
		text = rest
		if len(line) > maxLineBytes {
			continue
		}
		s := strings.TrimRight(strings.ToValidUTF8(string(line), "\uFFFD"), "\r")
		for p, regex := range patterns {
			if slow[p] {
				continue
			}
			ok, err := regex.MatchString(s)
			if err != nil { // too slow; a busy PC can cause that once, a bad pattern does it again
				ok, err = regex.MatchString(s)
			}
			if err != nil {
				slow[p] = true
			} else if ok {
				matched = append(matched, s)
				break
			}
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for p := range slow {
		delete(f.patterns, p)
		w.refuse(p)
	}
	if f.session != session {
		return
	}
	f.path, f.inode, f.offset, f.remainder = path, id, offset, remainder
	f.exists, f.unread = true, info.Size() > offset
	f.lines = append(f.lines, matched...)
	if drop := len(f.lines) - maxLines; drop > 0 {
		f.lines = append([]string{}, f.lines[drop:]...)
		f.first += drop
	}
}

var logCreated = regexp.MustCompile(`log created on : \w+ (\w+ \d+ \d{4} @ \d{2}:\d{2}:\d{2})`)

// currentLog rejects the log of the previous session, which the starting game is about to replace.
func currentLog(file *os.File, started time.Time) bool {
	if started.IsZero() {
		return true
	}
	head := make([]byte, 256)
	n, _ := file.ReadAt(head, 0)
	m := logCreated.FindSubmatch(head[:n])
	if m == nil {
		return n == len(head)
	}
	created, err := time.ParseInLocation("January 2 2006 @ 15:04:05", string(m[1]), time.Local)
	if err != nil || !created.Before(started.Add(-2*time.Second)) {
		return true
	}
	// The PC's clock may have been corrected since the game started. Only the running game still writes to its log.
	info, err := file.Stat()
	return err == nil && info.ModTime().After(started.Add(3*time.Second))
}

var logVersion = regexp.MustCompile(`init ver\.(\d+(?:\.\d+)+)`)

// readLogVersion takes the exact game version from the log: a Linux executable has no version resource.
func readLogVersion(g *gameInfo) {
	file, err := os.Open(filepath.Join(g.home, gameFolders[g.key], "game.log.txt"))
	if err != nil {
		return
	}
	defer file.Close()
	if !currentLog(file, g.started) {
		return
	}
	head := make([]byte, 64<<10)
	n, _ := file.ReadAt(head, 0)
	if m := logVersion.FindSubmatch(head[:n]); m != nil {
		game.setVersion(g.pid, string(m[1]))
		logf("game version %s", m[1])
	}
}

var templateSegment = regexp.MustCompile(`^(?:[A-Za-z0-9._ -]|\{gamePid\})+$`)

// splitTemplate accepts "{temp}/name.log" and "{gameDocuments}/name.log" only: no other text file is within reach.
func splitTemplate(template string) (root, rest string, ok bool) {
	for _, r := range []string{"{temp}", "{gameDocuments}"} {
		if tail, found := strings.CutPrefix(strings.ReplaceAll(template, `\`, "/"), r+"/"); found {
			if strings.Contains(tail, "..") || !strings.HasSuffix(strings.ToLower(tail), ".log") {
				return "", "", false
			}
			for _, s := range strings.Split(tail, "/") {
				if !templateSegment.MatchString(s) {
					return "", "", false
				}
			}
			return r, tail, true
		}
	}
	return "", "", false
}

func resolveTemplate(template string, g *gameInfo) string {
	root, rest, ok := splitTemplate(template)
	if !ok {
		return ""
	}
	folder := filepath.Join(g.home, gameFolders[g.key])
	if root == "{temp}" {
		folder = os.TempDir()
		if g.proton {
			found, _ := filepath.Glob(filepath.Join(g.prefix, "drive_c/users/*/AppData/Local/Temp"))
			if len(found) == 0 {
				found, _ = filepath.Glob(filepath.Join(g.prefix, "drive_c/users/*/Temp"))
			}
			if len(found) == 0 {
				return ""
			}
			folder = found[0]
		}
	}
	folder, err1 := filepath.EvalSymlinks(folder)
	path, err2 := filepath.EvalSymlinks(filepath.Join(folder, strings.ReplaceAll(rest, "{gamePid}", strconv.Itoa(g.pid))))
	if err1 != nil || err2 != nil || !strings.HasPrefix(path, folder+"/") || !strings.HasSuffix(strings.ToLower(path), ".log") {
		return ""
	}
	return path
}

// moduleWatch reports which libraries the game has loaded. Versions are not available on Linux and stay empty.
type moduleWatch struct {
	mu     sync.Mutex
	pid    int
	read   time.Time
	loaded map[string]bool
}

var modules = &moduleWatch{}

func (w *moduleWatch) forNames(names []string) map[string]string {
	out := map[string]string{}
	g := game.info()
	if g == nil {
		return out
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pid != g.pid || time.Since(w.read) > 5*time.Second {
		w.pid, w.read, w.loaded = g.pid, time.Now(), map[string]bool{}
		maps, _ := os.ReadFile(procPath(g.pid, "maps"))
		for _, line := range strings.Split(string(maps), "\n") {
			if i := strings.IndexByte(line, '/'); i >= 0 {
				w.loaded[strings.ToLower(filepath.Base(line[i:]))] = true
			}
		}
	}
	for _, n := range names {
		if w.loaded[strings.ToLower(n)] {
			out[n] = ""
		}
	}
	return out
}
