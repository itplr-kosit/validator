//go:build unix || windows

package main

import (
	"os"
	"testing"
)

func TestPipeReadiness(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	if pipeReady(reader) {
		t.Fatal("idle pipe should not trigger a blocking read")
	}
	if _, err := writer.WriteString("<doc/>"); err != nil {
		t.Fatal(err)
	}
	if !pipeReady(reader) {
		t.Fatal("missed data on stdin")
	}
}
