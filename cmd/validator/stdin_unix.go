//go:build unix

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// Like System.in.available(), check for data without waiting for a launcher
// that keeps its stdin pipe open for the entire life of the process.
func pipeReady(file *os.File) bool {
	fds := []unix.PollFd{{Fd: int32(file.Fd()), Events: unix.POLLIN}}
	for {
		n, err := unix.Poll(fds, 0)
		if err != unix.EINTR {
			return n > 0 && fds[0].Revents&unix.POLLIN != 0
		}
	}
}
