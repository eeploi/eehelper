package tty

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eeploi/eehelper/internal/tty/ttytest"
)

func TestNotTerminals(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	file, err := os.Create(filepath.Join(t.TempDir(), "f"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	for name, f := range map[string]*os.File{"a pipe": r, "a pipe's end": w, "a file": file, "/dev/null": null} {
		if IsTerminal(f) {
			t.Errorf("%s is a terminal", name)
		}
	}
}

func TestTerminal(t *testing.T) {
	pty := ttytest.Open(t)
	if !IsTerminal(pty) {
		t.Fatal("a terminal is not a terminal")
	}
}
