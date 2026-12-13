//go:build !windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

func enableANSI(*os.File) bool {
	return true
}

func consoleWidth() int {
	var size struct {
		rows, columns, x, y uint16
	}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdout.Fd(), uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&size)))
	if errno != 0 || size.columns == 0 {
		return 80
	}
	return int(size.columns)
}
