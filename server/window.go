package main

import (
	"bufio"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// The native window is a small GTK program (window/window.c) inside this one. It gets the state as lines on stdin and
// answers with the user's clicks. Keeping it apart means that the server also runs on systems without GTK.

//go:embed window/window
var windowProgram []byte

const (
	maxLogLines = 500
	noWindow    = "No window"
	windowGone  = "The window is gone"
)

// recentLog keeps the last messages for the window.
var recentLog struct {
	mu    sync.Mutex
	lines []string
	first int // number of the first kept line
}

func rememberLog(line string) {
	l := &recentLog
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, line)
	if extra := len(l.lines) - maxLogLines; extra > 0 {
		l.lines = append([]string{}, l.lines[extra:]...)
		l.first += extra
	}
}

func logSince(next int) ([]string, int) {
	l := &recentLog
	l.mu.Lock()
	defer l.mu.Unlock()
	from := max(next-l.first, 0)
	return append([]string{}, l.lines[from:]...), l.first + len(l.lines)
}

type nativeWindow struct {
	s        *server
	mu       sync.Mutex // guards the writer
	out      io.Writer
	wake     chan struct{}
	starting bool
	ready    bool
	logNext  int
	gone     atomic.Bool // closed or crashed
}

var lineEscapes = strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`)

func encodeLine(fields ...any) string {
	parts := make([]string, len(fields))
	for i, f := range fields {
		if b, ok := f.(bool); ok {
			f = map[bool]int{true: 1}[b]
		}
		text := strings.Map(func(r rune) rune {
			if r < 32 && r != '\t' && r != '\n' && r != '\r' || r == 127 {
				return -1
			}
			return r
		}, strings.ToValidUTF8(fmt.Sprint(f), "\uFFFD"))
		parts[i] = lineEscapes.Replace(text)
	}
	return strings.Join(parts, "\t") + "\n"
}

// decodeField undoes g_strescape, which writes everything outside printable ASCII as octal.
func decodeField(s string) string {
	var out []byte
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			out = append(out, s[i])
			continue
		}
		i++
		if n, err := strconv.ParseUint(s[i:min(i+3, len(s))], 8, 8); err == nil && i+3 <= len(s) {
			out = append(out, byte(n))
			i += 2
			continue
		}
		if at := strings.IndexByte("bfnrtv", s[i]); at >= 0 {
			out = append(out, "\b\f\n\r\t\v"[at])
		} else {
			out = append(out, s[i])
		}
	}
	return string(out)
}

func (w *nativeWindow) send(fields ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	io.WriteString(w.out, encodeLine(fields...))
}

func (w *nativeWindow) refresh() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *nativeWindow) state() string {
	var b strings.Builder
	add := func(fields ...any) { b.WriteString(encodeLine(fields...)) }
	s := w.s
	w.mu.Lock()
	starting := w.starting
	w.mu.Unlock()
	add("info", buildVersion(), s.devices.hasKeyring(), starting)
	for _, a := range connectCandidates() {
		ip, _, _ := strings.Cut(a, "/")
		add("addr", ip)
	}
	if p := s.pairing.live(); p != nil {
		add("qr", max(0, int(time.Until(p.expires).Seconds())), p.png)
	}
	kind := map[bool]string{true: " (Proton)", false: " (native)"}
	if g := game.info(); g != nil {
		add("game", gameFolders[g.key]+kind[g.proton], sample().active())
	}
	for _, g := range knownGames.get() {
		add("install", gameFolders[g.key]+kind[g.proton], g.ready, g.root(), g.flatpak())
	}
	search := s.search.state()
	add("search", search.Running, search.Done, search.Found)
	for _, p := range s.asks.list() {
		add("pending", p.ID, p.Name, p.Address)
	}
	for _, d := range s.devices.list() {
		seen := "Connected"
		if !d.connected() {
			seen = "Last seen " + d.LastSeenAt.Local().Format("2006-01-02 15:04")
		}
		add("device", d.DeviceID, d.Name, d.connected(), seen)
	}
	lines, next := logSince(w.logNext)
	w.logNext = next
	for _, l := range lines {
		add("log", l)
	}
	return b.String() + "end\n"
}

func (w *nativeWindow) command(line string) {
	command, argument, _ := strings.Cut(line, "\t")
	if command == "ready" {
		w.mu.Lock()
		w.ready = true
		w.mu.Unlock()
		w.refresh()
		return
	}
	if command == "theme" {
		if err := writeFile(themeFile(), []byte(argument+"\n")); err != nil {
			logf("cannot remember the appearance: %v", err)
		}
		return
	}
	w.mu.Lock()
	starting := w.starting
	w.mu.Unlock()
	if starting {
		return
	}
	if note, ok := w.s.act(command, decodeField(argument)); ok && note != "" {
		place := "game"
		if command == "sound" {
			place = "sound"
		}
		w.send("note", place, note)
	}
	w.refresh()
}

func themeFile() string { return filepath.Join(configDir(), "appearance.txt") }

// savedTheme is "system", "light" or "dark"; the window ignores anything else.
func savedTheme() string {
	b, _ := os.ReadFile(themeFile())
	return strings.TrimSpace(string(b))
}

// memoryFile holds a program without writing it to disk.
func memoryFile(name string, content []byte) (*os.File, error) {
	n, err := syscall.BytePtrFromString(name)
	if err != nil {
		return nil, err
	}
	const sysMemfdCreate, closeOnExec = 319, 1 // x86-64
	fd, _, e := syscall.Syscall(sysMemfdCreate, uintptr(unsafe.Pointer(n)), closeOnExec, 0)
	if e != 0 {
		return nil, e
	}
	f := os.NewFile(fd, name)
	if _, err := f.Write(content); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// openWindow starts the window. closed is called when it ends: with nil after the user closed it.
func (s *server) openWindow(closed func(error)) (*nativeWindow, error) {
	program, err := memoryFile("trucksimgps-window", windowProgram)
	if err != nil {
		return nil, err
	}
	defer program.Close()
	cmd := exec.Command("/proc/self/fd/3")
	cmd.Args = []string{"trucksimgps-linux-window", savedTheme()}
	cmd.ExtraFiles = []*os.File{program}
	var problems tail
	cmd.Stderr = &problems
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	w := &nativeWindow{s: s, out: in, wake: make(chan struct{}, 1), starting: true}
	ended := make(chan struct{})
	go func() {
		for lines := bufio.NewScanner(out); lines.Scan(); {
			w.command(lines.Text())
		}
		err := cmd.Wait()
		w.gone.Store(true)
		close(ended)
		w.mu.Lock()
		ready := w.ready
		w.mu.Unlock()
		if err != nil || !ready {
			err = errors.New(strings.TrimSpace(fmt.Sprintf("%v %s", err, lastLine(string(problems)))))
		}
		closed(err)
	}()
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ended:
				return
			case <-tick.C:
			case <-w.wake:
			}
			guard("window", func() {
				state := w.state()
				w.mu.Lock()
				defer w.mu.Unlock()
				io.WriteString(w.out, state)
			})
		}
	}()
	return w, nil
}

// tail keeps the end of what is written to it: GTK can repeat a warning for days.
type tail []byte

func (t *tail) Write(b []byte) (int, error) {
	*t = append(*t, b...)
	if extra := len(*t) - 4096; extra > 0 {
		*t = append(tail{}, (*t)[extra:]...)
	}
	return len(b), nil
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return lines[len(lines)-1]
}

func (w *nativeWindow) started() {
	w.mu.Lock()
	w.starting = false
	w.mu.Unlock()
	w.refresh()
}

// askRunning sends a command to a copy that already runs. The answer is an HTTP status, or 0 when something else has the port.
func askRunning(port int, command string) int {
	token := os.Getenv("XDG_ACTIVATION_TOKEN")
	if token == "" {
		token = os.Getenv("DESKTOP_STARTUP_ID")
	}
	r, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/local/%s?token=%s", port, command, url.QueryEscape(token)), nil)
	r.Header.Set("X-Local", "1")
	answer, err := (&http.Client{Timeout: 3 * time.Second}).Do(r)
	if err != nil {
		return 0
	}
	defer answer.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(answer.Body, 1<<20))
	ours := map[int]string{http.StatusOK: `"addresses"`, http.StatusConflict: noWindow, http.StatusGone: windowGone}[answer.StatusCode]
	if ours == "" || !strings.Contains(string(body), ours) {
		return 0
	}
	return answer.StatusCode
}
