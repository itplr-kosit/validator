package main

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func pipeReady(file *os.File) bool {
	peek := windows.NewLazySystemDLL("kernel32.dll").NewProc("PeekNamedPipe")
	var available uint32
	ok, _, _ := peek.Call(file.Fd(), 0, 0, 0, uintptr(unsafe.Pointer(&available)), 0)
	return ok != 0 && available > 0
}
