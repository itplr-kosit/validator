//go:build !unix && !windows

package main

import "os"

// Platforms without a pipe readiness API use ordinary stream reads.
func pipeReady(file *os.File) bool { return true }
