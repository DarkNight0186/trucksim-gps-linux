package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const pluginName = "trucksim-gps-telemetry"

//go:embed plugins/trucksim-gps-telemetry.so
var nativePlugin []byte

//go:embed plugins/trucksim-gps-telemetry.dll
var protonPlugin []byte

// gameInstall is one executable that can load a plugin; a game folder holds the Linux or the Windows build, or both.
type gameInstall struct {
	key    string
	proton bool
	folder string // <game>/bin/<platform>
}

func (g gameInstall) pluginPath() string {
	name := pluginName + ".so"
	if g.proton {
		name = pluginName + ".dll"
	}
	return filepath.Join(g.folder, "plugins", name)
}

func (g gameInstall) plugin() []byte {
	if g.proton {
		return protonPlugin
	}
	return nativePlugin
}

func (g gameInstall) installed() bool {
	b, err := os.ReadFile(g.pluginPath())
	return err == nil && bytes.Equal(b, g.plugin())
}

func (g gameInstall) label() string {
	if g.proton {
		return gameFolders[g.key] + " (Proton)"
	}
	return gameFolders[g.key] + " (native Linux)"
}

// knownGames keeps what the window and the control page show every second, so that they do not read Steam's files and the
// plugins each time.
var knownGames gameList

type gameList struct {
	mu   sync.Mutex
	at   time.Time
	list []knownGame
}

type knownGame struct {
	gameInstall
	ready bool // the plugin is there and up to date
}

func (l *gameList) get() []knownGame {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.at.IsZero() || time.Since(l.at) > 5*time.Second {
		l.list = nil
		for _, g := range findGames() {
			l.list = append(l.list, knownGame{g, g.installed()})
		}
		l.at = time.Now()
	}
	return l.list
}

func (l *gameList) forget() {
	l.mu.Lock()
	l.at = time.Time{}
	l.mu.Unlock()
}

func (g gameInstall) root() string { return filepath.Dir(filepath.Dir(g.folder)) }

func (g gameInstall) flatpak() bool { return strings.Contains(g.folder, "/com.valvesoftware.Steam/") }

func findGames() []gameInstall {
	roots := map[string][]string{}
	for _, l := range steamLibraries() {
		for key, name := range gameFolders {
			roots[key] = append(roots[key], filepath.Join(l, "steamapps/common", name))
		}
	}
	for _, e := range savedGames() {
		roots["ets2"], roots["ats"] = append(roots["ets2"], e), append(roots["ats"], e)
	}
	return gamesIn(roots)
}

// gamesIn looks for the games in the folders given for each.
func gamesIn(roots map[string][]string) []gameInstall {
	var out []gameInstall
	seen := map[string]bool{}
	for _, key := range []string{"ets2", "ats"} {
		exe := map[string]string{"ets2": "eurotrucks2", "ats": "amtrucks"}[key]
		for _, root := range roots[key] {
			for _, proton := range []bool{false, true} {
				folder, file := filepath.Join(root, "bin/linux_x64"), exe
				if proton {
					folder, file = filepath.Join(root, "bin/win_x64"), exe+".exe"
				}
				real, err := filepath.EvalSymlinks(filepath.Join(folder, file))
				if err == nil && !seen[real] {
					seen[real] = true
					out = append(out, gameInstall{key, proton, folder})
				}
			}
		}
	}
	return out
}

func installPlugins(games []gameInstall) (failures []string) {
	defer knownGames.forget()
	for _, g := range games {
		if len(g.plugin()) == 0 {
			logf("%s: this build has no Proton plugin", g.label())
			failures = append(failures, g.label()+": this build has no Proton plugin.")
			continue
		}
		if g.installed() {
			logf("%s: plugin is up to date", g.label())
			continue
		}
		path := g.pluginPath()
		// Write next to the target and rename: a running game keeps the file that it loaded.
		err := os.MkdirAll(filepath.Dir(path), 0755)
		if err == nil {
			if err = os.WriteFile(path+".new", g.plugin(), 0755); err == nil {
				err = os.Rename(path+".new", path)
			}
		}
		if err != nil {
			os.Remove(path + ".new")
			logf("%s: cannot install the plugin: %v", g.label(), err)
			failures = append(failures, fmt.Sprintf("%s: %v", g.label(), err))
			continue
		}
		logf("%s: installed %s (restart the game if it is running)", g.label(), path)
	}
	return failures
}

func removePlugins(games []gameInstall) {
	defer knownGames.forget()
	for _, g := range games {
		if err := os.Remove(g.pluginPath()); err == nil {
			logf("%s: removed %s", g.label(), g.pluginPath())
		} else if !os.IsNotExist(err) {
			logf("%s: %v", g.label(), err)
		}
	}
}
