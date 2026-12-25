package main

import (
	"os"
	"os/signal"
	"syscall"
	"unsafe"
)

func isTerminal(f *os.File) bool {
	var t syscall.Termios
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TCGETS, uintptr(unsafe.Pointer(&t)))
	return e == 0
}

// exitWithTerminal ends the program when its window closes. The hangup signal alone is not enough: some terminals start
// programs in a way that never delivers it, so the terminal itself is watched too. Without a terminal, for example as a
// service, only the signals count.
func exitWithTerminal() {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-signals
		os.Exit(0)
	}()
	for _, f := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
		if isTerminal(f) {
			go func() {
				waitForHangup(int32(f.Fd()))
				os.Exit(0)
			}()
			return
		}
	}
}

func waitForHangup(fd int32) {
	const hangup = 0x08 | 0x10 | 0x20 // POLLERR, POLLHUP, POLLNVAL
	for {
		p := struct {
			fd              int32
			events, revents int16
		}{fd: fd}
		_, _, e := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&p)), 1, 0, 0, 0, 0)
		if e == 0 && p.revents&hangup != 0 || e != 0 && e != syscall.EINTR {
			return
		}
	}
}
