package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDamagedInput(t *testing.T) {
	damaged := [][]byte{nil, {0xff}, []byte("not an MP3"), append([]byte{0xff, 0xfb, 0x90, 0x00}, make([]byte, 500)...)}
	if tone, err := os.ReadFile("testdata/voice_tone.mp3"); err == nil {
		for i := 0; i < len(tone); i += 97 {
			bad := append([]byte{}, tone...)
			bad[i] ^= 0xff
			damaged = append(damaged, bad, tone[:i])
		}
	}
	for _, b := range damaged {
		(&voiceClip{codec: codecMP3, rate: 44100, valid: 1000, payload: b}).decode() // must not panic
	}
}

// Many devices at once: the file must stay complete, and the lock order must not deadlock.
func TestSettingsUnderLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s, err := loadDevices(path)
	if err != nil {
		t.Fatal(err)
	}
	var all sync.WaitGroup
	for n := 0; n < 8; n++ {
		all.Add(1)
		go func() {
			defer all.Done()
			for i := 0; i < 20; i++ {
				id := fmt.Sprintf("%032x", n)
				s.link(id, "phone")
				s.touch(id, fmt.Sprint("name ", i), methodDirect)
				if i%5 == 4 {
					s.remove(id)
				}
				s.isRemoved(id)
				s.list()
				b, _ := os.ReadFile(path)
				if json.Unmarshal(b, &settingsFile{}) != nil {
					t.Error("half a settings file")
				}
			}
			s.link(fmt.Sprintf("%032x", n), "phone")
		}()
	}
	all.Wait()
	s.saveLogged()
	again, err := loadDevices(path)
	if err != nil || len(again.file.Devices) != 8 || again.file.PcID != s.file.PcID {
		t.Fatal("devices lost:", err, len(again.file.Devices))
	}
	if left, _ := filepath.Glob(path + ".*"); len(left) > 0 {
		t.Error("files left over:", left)
	}
}

// fakeGameProcess starts a process with a game's name.
func fakeGameProcess(t *testing.T) *exec.Cmd {
	sleep, err := os.ReadFile("/bin/sleep")
	if err != nil {
		t.Skip(err)
	}
	path := filepath.Join(t.TempDir(), "eurotrucks2")
	os.WriteFile(path, sleep, 0755)
	c := exec.Command(path, "60")
	if err := c.Start(); err != nil {
		t.Skip(err)
	}
	for i := 0; i < 100 && processName(c.Process.Pid) != "eurotrucks2"; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	return c
}

func TestCrashedGame(t *testing.T) {
	old := shmDir
	shmDir = t.TempDir()
	defer func() { shmDir = old; telemetryBlock.data = nil }()
	telemetryBlock.data = nil
	c := fakeGameProcess(t)
	if name := runningGame(c.Process.Pid); name != "eurotrucks2" {
		t.Skip("cannot fake a game here: ", name)
	}
	g := &gameWatch{}
	if i := g.info(); i == nil || i.pid != c.Process.Pid {
		t.Fatal("game not found")
	}
	m := telemetryBlock.view()
	storeU32(m, o_sdkActive, 1)
	c.Process.Kill()
	for i := 0; i < 100; i++ {
		if f := processStat(c.Process.Pid); len(f) > 0 && f[0] == "Z" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Still a zombie, as nobody has waited for it.
	g.scanned = time.Time{}
	if g.info() != nil {
		t.Error("a zombie counts as a running game")
	}
	if loadU32(m, o_sdkActive) != 0 {
		t.Error("the crashed game still looks active")
	}
	c.Wait()
}

func TestLogAfterClockChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "game.log.txt")
	started := time.Now().Add(-time.Hour)
	write := func(created, modified time.Time) *os.File {
		text := "************ : log created on : " + created.Format("Monday January 2 2006 @ 15:04:05") + "\n" + strings.Repeat("x\n", 200)
		os.WriteFile(path, []byte(text), 0600)
		os.Chtimes(path, modified, modified)
		f, _ := os.Open(path)
		return f
	}
	for _, c := range []struct {
		created, modified time.Duration
		want              bool
	}{{0, time.Minute, true}, {-3 * time.Hour, -time.Minute, false}, {-2 * time.Hour, time.Minute, true}} {
		f := write(started.Add(c.created), started.Add(c.modified))
		if got := currentLog(f, started); got != c.want {
			t.Errorf("%v: got %v", c, got)
		}
		f.Close()
	}
}

func TestGuardAndTail(t *testing.T) {
	guard("test", func() { panic("x") })
	var out tail
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&out, "warning %d\n", i)
	}
	if len(out) > 4096 || lastLine(string(out)) != "warning 2999" {
		t.Error(len(out), lastLine(string(out)))
	}
}
