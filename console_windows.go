package main

import (
	"log"
	"os"
	"syscall"
)

// init sends messages to the terminal the game was started from, because a windowed program gets no console of its own.
func init() {
	if _, err := os.Stderr.Stat(); err == nil {
		return
	}
	const attachParentProcess = ^uintptr(0)
	if attached, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("AttachConsole").Call(attachParentProcess); attached == 0 {
		return
	}
	if console, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout, os.Stderr = console, console
		log.SetOutput(console)
	}
}
