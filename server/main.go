// Truck Simulator Telemetry for TruckSim GPS on Linux: an unofficial port of the GPL-3.0 Windows server.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/skip2/go-qrcode"
)

const appName = "Truck Simulator Telemetry for TruckSim GPS on Linux"

var portVersion = "dev"

// guard keeps a mistake in one background task from ending the whole program.
func guard(task string, f func()) {
	defer func() {
		if e := recover(); e != nil {
			logOnce("guard "+task, "error in %s: %v", task, e)
		}
	}()
	f()
}

func itoa(n int) string { return strconv.Itoa(n) }

func logf(format string, args ...any) {
	line := time.Now().Format("15:04:05") + "  " + fmt.Sprintf(format, args...)
	fmt.Println(line)
	rememberLog(line)
}

var logged sync.Map

// logOnce logs a repeating problem again only when its text changes.
func logOnce(key, format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	if old, ok := logged.Swap(key, text); !ok || old != text {
		logf("%s", text)
	}
}

const usage = `Truck Simulator Telemetry for TruckSim GPS on Linux (unofficial)

Usage: trucksimgps-linux [command] [options]

  run              start the server (default)
    --port N       port to listen on (default 31377; the app expects the default)
    --window       show the native window; closing it stops the program
    --open         open the control page in the browser instead
  setup [folder]   install the game plugin into every ETS2/ATS found by Steam, or into the given game folder
  remove [folder]  remove the game plugin again
  version          print the version
`

func main() {
	command, args := "run", os.Args[1:]
	if len(args) == 1 {
		switch args[0] {
		case "--version", "-v":
			args = []string{"version"}
		case "--help", "-h":
			args = []string{"help"}
		}
	}
	if len(args) > 0 && args[0][0:min(1, len(args[0]))] != "-" {
		command, args = args[0], args[1:]
	}
	switch command {
	case "run":
		run(args)
	case "setup", "remove":
		games := findGames()
		if len(args) > 0 {
			var given []string
			for _, a := range args {
				root := gameRootOf(absolute(a))
				if root == "" {
					fmt.Fprintf(os.Stderr, "No ETS2 or ATS in %s\n", a)
					continue
				}
				given = append(given, root)
				if command == "setup" {
					if err := saveGame(root); err != nil {
						fmt.Fprintln(os.Stderr, err)
					}
				}
			}
			games = gamesIn(map[string][]string{"ets2": given, "ats": given})
		}
		if len(games) == 0 {
			fmt.Fprintln(os.Stderr, "No ETS2 or ATS found. Start the program and search on its page, or pass the game folder:\n  trucksimgps-linux "+command+" \"/path/to/Euro Truck Simulator 2\"")
			os.Exit(3)
		}
		if command == "remove" {
			removePlugins(games)
		} else if len(installPlugins(games)) > 0 {
			os.Exit(1)
		}
	case "version":
		fmt.Println(buildVersion())
	default:
		fmt.Print(usage)
		if command != "help" {
			os.Exit(2)
		}
	}
}

func absolute(path string) string {
	if a, err := filepath.Abs(path); err == nil && path != "" && path[0] != '~' {
		return a
	}
	return path
}

func listen(port int) (net.Listener, error) {
	return net.Listen("tcp4", net.JoinHostPort("", itoa(port)))
}

func run(args []string) {
	flags := flag.NewFlagSet("run", flag.ExitOnError)
	flags.Usage = func() { fmt.Print(usage) }
	port := flags.Int("port", 31377, "")
	open := flags.Bool("open", false, "")
	window := flags.Bool("window", false, "")
	flags.Parse(args)
	page := fmt.Sprintf("http://localhost:%d/local", *port)
	exitWithTerminal()

	fail := func(text string) {
		fmt.Fprintln(os.Stderr, text)
		if *window || *open { // started from the menu, where nobody sees the terminal
			notify("The program cannot start", text)
		}
		os.Exit(1)
	}
	// Take the port before anything else, so that a second copy only brings the first one to the front and never touches
	// the settings of the first.
	listener, err := listen(*port)
	if err != nil && (*window || *open) {
		status := askRunning(*port, "show")
		switch {
		case *window && status == http.StatusOK:
			return
		case status == http.StatusGone: // a copy that lost its window, for example at a logout: take its place
			askRunning(*port, "quit")
			for i := 0; i < 30 && err != nil; i++ {
				time.Sleep(100 * time.Millisecond)
				listener, err = listen(*port)
			}
		case status != 0:
			openBrowser(page)
			return
		}
	}
	if err != nil {
		fail(fmt.Sprintf("Cannot use port %d (%v). Another program may be using it. If this program already runs, open %s", *port, err, page))
	}
	devices, err := loadDevices(filepath.Join(configDir(), "settings.json"))
	if err != nil {
		fail(fmt.Sprintf("Cannot use the settings file: %v", err))
	}
	s := &server{devices: devices, pairing: &pairing{pcID: devices.file.PcID, port: *port}, voice: newVoiceServer(devices), asks: newApprovals(), search: &gameSearch{}, port: *port}
	if *window {
		s.window, err = s.openWindow(func(err error) {
			if err == nil {
				os.Exit(0)
			}
			logf("no native window (%v); using the browser instead", err)
			openBrowser(page)
		})
		if err != nil {
			logf("no native window (%v); using the browser instead", err)
			openBrowser(page)
		}
	}
	failed := make(chan error, 1)
	go func() { failed <- s.serve(listener) }()
	if master, err := masterKey(devices.file.PcID); err == nil {
		devices.protect(master)
		logf("device keys are encrypted with your keyring")
	} else {
		logf("no usable keyring (%v)", err)
		logf("new device keys are stored unencrypted, readable only by you; devices linked with the keyring need it unlocked")
	}
	s.ready.Store(true)
	if s.window != nil {
		s.window.started()
	}
	logf("Truck Simulator Telemetry for TruckSim GPS on Linux %s", buildVersion())
	logf("control page: %s", page)
	for _, a := range connectCandidates() {
		logf("this PC's address for the app: %s", a)
	}
	games := findGames()
	if len(games) == 0 {
		s.search.start()
	}
	for _, g := range games {
		if !g.installed() {
			logf("%s: the plugin is missing or outdated; install it on the control page", g.label())
		}
	}
	go watchGame()
	go saves.loop()
	if *open {
		openBrowser(page)
	}
	if isTerminal(os.Stdin) && !*open && !*window {
		go terminal(s)
	}
	fmt.Fprintln(os.Stderr, <-failed)
	os.Exit(1)
}

// terminal shows a QR code when the user presses Enter.
func terminal(s *server) {
	logf("press Enter to show a pairing code for the app")
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		p := s.pairing.start()
		if q, err := qrcode.New(p.uri, qrcode.Low); err == nil {
			fmt.Print(q.ToSmallString(false))
			logf("scan this with the TruckSim GPS app within %d minutes", int(pairingTTL.Minutes()))
		}
	}
}

func openBrowser(url string) {
	c := exec.Command("xdg-open", url)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // closing the terminal must not close the browser
	if c.Start() == nil {
		go c.Wait()
	}
}
