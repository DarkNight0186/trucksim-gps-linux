package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	gameFolders = map[string]string{"ets2": "Euro Truck Simulator 2", "ats": "American Truck Simulator"}
	gameApps    = map[string]string{"ets2": "227300", "ats": "270880"}
	gameProcess = map[string]string{"eurotrucks2": "ets2", "amtrucks": "ats", "eurotrucks2.exe": "ets2", "amtrucks.exe": "ats"}
)

// gameInfo describes the running game process.
type gameInfo struct {
	pid     int
	key     string
	proton  bool
	started time.Time // zero when unknown
	home    string    // the folder that holds "Euro Truck Simulator 2"
	prefix  string    // Wine prefix, Proton only
}

type gameWatch struct {
	mu      sync.Mutex
	scanned time.Time
	cleared bool // the marks of the last game are gone
	current *gameInfo
	ver     *string
}

var game = &gameWatch{}

func (g *gameWatch) info() *gameInfo {
	g.mu.Lock()
	defer g.mu.Unlock()
	interval := time.Second
	if g.current == nil {
		interval = 2 * time.Second // looking at every process takes longer than checking on one
	}
	if time.Since(g.scanned) > interval {
		g.scan()
		g.scanned = time.Now()
	}
	return g.current
}

func (g *gameWatch) running() bool { return g.info() != nil }

func (g *gameWatch) runningAs(key string) bool {
	i := g.info()
	return i != nil && i.key == key
}

func (g *gameWatch) version() *string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.ver
}

func (g *gameWatch) setVersion(pid int, v string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.current != nil && g.current.pid == pid {
		g.ver = &v
	}
}

func processName(pid int) string {
	b, _ := os.ReadFile(procPath(pid, "comm"))
	return strings.TrimSpace(string(b))
}

// runningGame returns the process name of a game, or "". A crashed game can stay listed as a zombie.
func runningGame(pid int) string {
	name := processName(pid)
	if gameProcess[name] == "" {
		return ""
	}
	if f := processStat(pid); len(f) == 0 || f[0] == "Z" || f[0] == "X" {
		return ""
	}
	return name
}

// processStat returns the fields after the process name, starting with the state.
func processStat(pid int) []string {
	stat, _ := os.ReadFile(procPath(pid, "stat"))
	return strings.Fields(string(stat[bytes.LastIndexByte(stat, ')')+1:]))
}

func procPath(pid int, file string) string { return "/proc/" + strconv.Itoa(pid) + "/" + file }

func (g *gameWatch) scan() {
	if g.current != nil && gameProcess[runningGame(g.current.pid)] == g.current.key {
		return
	}
	previous := g.current
	g.current, g.ver = nil, nil
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		name := runningGame(pid)
		if key, ok := gameProcess[name]; ok {
			g.cleared = false
			g.current = describeGame(pid, key, strings.HasSuffix(name, ".exe"))
			logf("%s detected (%s); documents: %s", strings.ToUpper(key), map[bool]string{true: "Proton", false: "native"}[g.current.proton],
				filepath.Join(g.current.home, gameFolders[key]))
			return
		}
	}
	if !g.cleared {
		// A game that crashed leaves "active" behind. Without this, the next start would show old data as live until the
		// plugin loads, or for good if the plugin is missing.
		if m := telemetryBlock.view(); m != nil {
			storeU32(m, o_sdkActive, 0)
		}
		g.cleared = true
	}
	if previous != nil {
		logf("%s closed", strings.ToUpper(previous.key))
	}
}

func describeGame(pid int, key string, proton bool) *gameInfo {
	i := &gameInfo{pid: pid, key: key, proton: proton, started: processStart(pid)}
	env := map[string]string{}
	if b, err := os.ReadFile(procPath(pid, "environ")); err == nil {
		for _, kv := range bytes.Split(b, []byte{0}) {
			if k, v, ok := strings.Cut(string(kv), "="); ok {
				env[k] = v
			}
		}
	}
	if proton {
		if p := env["STEAM_COMPAT_DATA_PATH"]; p != "" {
			i.prefix = filepath.Join(p, "pfx")
		} else if p := env["WINEPREFIX"]; p != "" {
			i.prefix = p
		} else if env["HOME"] != "" {
			i.prefix = filepath.Join(env["HOME"], ".wine")
		}
		i.home = prefixDocuments(i.prefix, key)
	} else if d := env["XDG_DATA_HOME"]; d != "" {
		i.home = d
	} else if h := env["HOME"]; h != "" {
		i.home = filepath.Join(h, ".local/share")
	}
	if b, err := os.ReadFile(procPath(pid, "cmdline")); err == nil {
		if dir := homeDirArgument(strings.Split(string(b), "\x00")); dir != "" {
			if proton {
				dir = unixPath(i.prefix, dir)
			}
			i.home = dir
		}
	}
	if i.home == "" {
		i.home = findHome(key)
	}
	return i
}

// homeDirArgument finds the game's -homedir option.
func homeDirArgument(args []string) string {
	dir := ""
	for n, a := range args {
		if strings.EqualFold(a, "-homedir") && n+1 < len(args) {
			dir = strings.TrimRight(args[n+1], `/\`)
		}
	}
	if strings.HasPrefix(dir, "/") || len(dir) >= 2 && dir[1] == ':' {
		return dir
	}
	return ""
}

func unixPath(prefix, path string) string {
	if len(path) < 2 || path[1] != ':' {
		return path
	}
	return filepath.Join(prefix, "dosdevices", strings.ToLower(path[:2]), strings.ReplaceAll(path[2:], `\`, "/"))
}

func prefixDocuments(prefix, key string) string {
	found, _ := filepath.Glob(filepath.Join(prefix, "drive_c/users/*/Documents", gameFolders[key]))
	if len(found) > 0 {
		return filepath.Dir(found[0])
	}
	return filepath.Join(prefix, "drive_c/users/steamuser/Documents")
}

func processStart(pid int) time.Time {
	fields := processStat(pid)
	if len(fields) < 20 {
		return time.Time{}
	}
	ticks, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return time.Time{}
	}
	system, _ := os.ReadFile("/proc/stat")
	_, rest, ok := strings.Cut(string(system), "\nbtime ")
	if !ok {
		return time.Time{}
	}
	boot, err := strconv.ParseInt(strings.Fields(rest)[0], 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(boot+ticks/100, 0) // USER_HZ is 100 on x86-64
}

// findHome picks the documents folder while the game is closed: the one it wrote its log to last.
func findHome(key string) string {
	user, _ := os.UserHomeDir()
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(user, ".local/share")
	}
	candidates := []string{data, filepath.Join(user, ".var/app/com.valvesoftware.Steam/.local/share")}
	for _, l := range steamLibraries() {
		candidates = append(candidates, prefixDocuments(filepath.Join(l, "steamapps/compatdata", gameApps[key], "pfx"), key))
	}
	best, newest := candidates[0], time.Time{}
	for _, c := range candidates {
		if s, err := os.Stat(filepath.Join(c, gameFolders[key], "game.log.txt")); err == nil && s.ModTime().After(newest) {
			best, newest = c, s.ModTime()
		}
	}
	return best
}

func documentsRoot(key string) string {
	if i := game.info(); i != nil && i.key == key {
		return filepath.Join(i.home, gameFolders[key])
	}
	return filepath.Join(findHome(key), gameFolders[key])
}

// ---- Steam ----

// steamRoots lists every Steam data folder: a PC can have the normal and the Flatpak version side by side.
func steamRoots() (out []string) {
	user, _ := os.UserHomeDir()
	const flatpak = ".var/app/com.valvesoftware.Steam/"
	seen := map[string]bool{}
	for _, p := range []string{".steam/root", ".steam/steam", ".local/share/Steam", ".steam/debian-installation", flatpak + ".local/share/Steam",
		flatpak + "data/Steam", flatpak + ".steam/root", flatpak + ".steam/steam", "snap/steam/common/.local/share/Steam"} {
		r, err := filepath.EvalSymlinks(filepath.Join(user, p))
		if err != nil || seen[r] {
			continue
		}
		if s, err := os.Stat(filepath.Join(r, "steamapps")); err == nil && s.IsDir() {
			seen[r] = true
			out = append(out, r)
		}
	}
	return
}

var libraryPath = regexp.MustCompile(`"path"\s+"([^"]+)"`)

func steamLibraries() (out []string) {
	seen := map[string]bool{}
	add := func(l string) {
		if !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	for _, root := range steamRoots() {
		add(root)
		for _, file := range []string{"steamapps/libraryfolders.vdf", "config/libraryfolders.vdf"} {
			vdf, _ := os.ReadFile(filepath.Join(root, file))
			for _, m := range libraryPath.FindAllStringSubmatch(string(vdf), -1) {
				add(strings.ReplaceAll(m[1], `\\`, `\`))
			}
		}
	}
	// A game found by the search lies in a library too: mods and Proton folders are next to it.
	for _, g := range savedGames() {
		if common := filepath.Dir(g); filepath.Base(common) == "common" && filepath.Base(filepath.Dir(common)) == "steamapps" {
			add(filepath.Dir(filepath.Dir(common)))
		}
	}
	return
}

type vdf struct {
	value    string
	children map[string]*vdf // keys in lower case
}

func (v *vdf) get(path ...string) *vdf {
	for _, p := range path {
		if v == nil {
			return nil
		}
		v = v.children[strings.ToLower(p)]
	}
	return v
}

var vdfToken = regexp.MustCompile(`"((?:\\.|[^"\\])*)"|([{}])`)

func parseVDF(text string) *vdf {
	root := &vdf{children: map[string]*vdf{}}
	stack, key, hasKey := []*vdf{root}, "", false
	for _, m := range vdfToken.FindAllStringSubmatch(text, -1) {
		top := stack[len(stack)-1]
		switch {
		case m[2] == "{" && hasKey:
			n := &vdf{children: map[string]*vdf{}}
			top.children[strings.ToLower(key)] = n
			stack, hasKey = append(stack, n), false
		case m[2] == "}":
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
			hasKey = false
		case m[2] == "":
			text := strings.NewReplacer(`\\`, `\`, `\"`, `"`).Replace(m[1])
			if hasKey {
				top.children[strings.ToLower(key)] = &vdf{value: text}
			} else {
				key = text
			}
			hasKey = !hasKey
		}
	}
	return root
}

// steamName is the persona name of the account Steam used last.
func steamName() *string {
	var recent []*vdf
	for _, root := range steamRoots() {
		b, _ := os.ReadFile(filepath.Join(root, "config/loginusers.vdf"))
		users := parseVDF(string(b)).get("users")
		if users == nil {
			continue
		}
		for _, u := range users.children {
			if m := u.get("MostRecent"); m != nil && m.value == "1" {
				recent = append(recent, u)
			}
		}
		if len(recent) > 0 {
			break
		}
	}
	if len(recent) != 1 {
		return nil
	}
	if n := recent[0].get("PersonaName"); n != nil && n.value != "" {
		return &n.value
	}
	return nil
}

func buildVersion() string {
	if i, ok := debug.ReadBuildInfo(); ok && portVersion == "dev" {
		return i.Main.Version
	}
	return portVersion
}
