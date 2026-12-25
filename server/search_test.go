package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func touch(t *testing.T, parts ...string) {
	p := filepath.Join(parts...)
	if os.MkdirAll(filepath.Dir(p), 0755) != nil || os.WriteFile(p, nil, 0755) != nil {
		t.Fatal(p)
	}
}

func TestGameSearch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	ets := filepath.Join(home, "Games/My Library/steamapps/common/Euro Truck Simulator 2")
	ats := filepath.Join(home, ".var/app/com.valvesoftware.Steam/.local/share/Steam/steamapps/common/American Truck Simulator")
	touch(t, ets, "bin/win_x64/eurotrucks2.exe")
	touch(t, ats, "bin/linux_x64/amtrucks")
	touch(t, home, ".cache/x/bin/linux_x64/eurotrucks2")
	touch(t, home, ".local/share/Steam/steamapps/other") // a second, empty Steam must not hide the Flatpak one
	var got []string
	searchGames(context.Background(), []string{"/does/not/exist", home, home}, func(r string) { got = append(got, r) })
	sort.Strings(got)
	if want := []string{ats, ets}; !reflect.DeepEqual(got, want) {
		t.Errorf("search: %q", got)
	}
	if g := findGames(); len(g) != 1 || g[0].key != "ats" {
		t.Errorf("Flatpak Steam not found: %+v", g)
	}
	for path, want := range map[string]string{ets: ets, ets + "/bin/win_x64/eurotrucks2.exe": ets, " '" + ets + "' ": ets, "~/Games/My Library/steamapps/common/Euro Truck Simulator 2/": ets, home: "", "": "", "x": ""} {
		if r := gameRootOf(path); r != want {
			t.Errorf("%q -> %q", path, r)
		}
	}
	if saveGame(ets) != nil || saveGame(ets) != nil || len(savedGames()) != 1 || len(findGames()) != 2 {
		t.Error("game not remembered")
	}
}
