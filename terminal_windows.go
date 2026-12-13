//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

var setConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")
var getConsoleScreenBufferInfo = syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleScreenBufferInfo")

type consoleCoord struct {
	x, y int16
}

type consoleRect struct {
	left, top, right, bottom int16
}

type consoleScreenBufferInfo struct {
	size              consoleCoord
	cursorPosition    consoleCoord
	attributes        uint16
	window            consoleRect
	maximumWindowSize consoleCoord
}

func enableANSI(file *os.File) bool {
	handle := syscall.Handle(file.Fd())
	var mode uint32
	if syscall.GetConsoleMode(handle, &mode) != nil {
		return false
	}
	result, _, _ := setConsoleMode.Call(uintptr(handle), uintptr(mode|0x0004))
	return result != 0
}

func consoleWidth() int {
	var info consoleScreenBufferInfo
	result, _, _ := getConsoleScreenBufferInfo.Call(os.Stdout.Fd(), uintptr(unsafe.Pointer(&info)))
	if result == 0 || info.window.right < info.window.left {
		return 80
	}
	return int(info.window.right-info.window.left) + 1
}
