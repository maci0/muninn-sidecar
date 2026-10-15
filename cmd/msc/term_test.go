package main

import (
	"os"
	"testing"
)

func TestIsTerminalFalseForPipeAndNull(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	if isTerminal(w) {
		t.Fatal("a pipe is not a terminal")
	}

	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	if isTerminal(f) {
		t.Fatalf("%s is not a terminal", os.DevNull)
	}
}
