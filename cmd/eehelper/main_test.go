package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/eeploi/eehelper/internal/cli"
)

var testCommands = []cli.Command{
	{Name: "ok", Summary: "Works.", Run: func(io.Writer, []string) error { return nil }},
	{Name: "fail", Summary: "Fails.", Run: func(io.Writer, []string) error { return errors.New("it failed\nsecond line") }},
	{Name: "crash", Summary: "Panics.", Run: func(io.Writer, []string) error { panic("boom\nsecond line") }},
}

func TestExitCodes(t *testing.T) {
	for _, c := range []struct {
		args []string
		code int
	}{
		{[]string{"ok"}, exitOK},
		{[]string{"--help"}, exitOK},
		{[]string{"fail"}, exitFailed},
		{[]string{"crash"}, exitFailed},
		{nil, exitUsage},
		{[]string{"unknown"}, exitUsage},
		{[]string{"ok", "extra"}, exitUsage},
	} {
		var stderr strings.Builder
		code := guard(&stderr, func() int { return run(testCommands, c.args, io.Discard, &stderr) })
		if code != c.code {
			t.Errorf("%q: exit %d, want %d (stderr %q)", c.args, code, c.code, stderr.String())
		}
	}
}

func TestUsageErrorPrintsUsage(t *testing.T) {
	var stderr strings.Builder
	run(testCommands, []string{"unknown"}, io.Discard, &stderr)
	if want := "eehelper: unknown command\n" + cli.Usage(testCommands); stderr.String() != want {
		t.Fatalf("stderr %q, want %q", stderr.String(), want)
	}
}

func TestFailureIsOneLine(t *testing.T) {
	var stderr strings.Builder
	run(testCommands, []string{"fail"}, io.Discard, &stderr)
	if stderr.String() != "eehelper: it failed second line\n" {
		t.Fatalf("stderr %q", stderr.String())
	}
}

func TestPanicIsOneLine(t *testing.T) {
	var stderr strings.Builder
	code := guard(&stderr, func() int { return run(testCommands, []string{"crash"}, io.Discard, &stderr) })
	if code != exitFailed || stderr.String() != "eehelper: internal error: boom second line\n" {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
}

// TestBinary builds eehelper and runs it with a caller's environment that must
// not count.
func TestBinary(t *testing.T) {
	gocmd, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not found")
	}
	bin := filepath.Join(t.TempDir(), "eehelper")
	build := exec.Command(gocmd, "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	info, err := exec.Command(gocmd, "version", "-m", bin).Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(info), "DefaultGODEBUG=tarinsecurepath=0,zipinsecurepath=0\n") {
		t.Errorf("the //go:debug lines are not in the binary:\n%s", info)
	}
	for _, c := range []struct {
		args   []string
		code   int
		stdout string
	}{
		{[]string{"version"}, exitOK, "version dev\n"},
		{[]string{"--help"}, exitOK, "usage: eehelper "},
		{[]string{"version", "extra"}, exitUsage, ""},
		{[]string{"nope"}, exitUsage, ""},
		{nil, exitUsage, ""},
	} {
		cmd := exec.Command(bin, c.args...)
		cmd.Env = append(os.Environ(), "PATH=/nonexistent", "HOME=/nonexistent", "GODEBUG=tarinsecurepath=1", "GOMAXPROCS=1", "GOGC=off", "LC_ALL=tr_TR.UTF-8")
		var stdout strings.Builder
		cmd.Stdout = &stdout
		err := cmd.Run()
		code := 0
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		if code != c.code || !strings.HasPrefix(stdout.String(), c.stdout) {
			t.Errorf("%q: exit %d, stdout %q; want exit %d, stdout from %q", c.args, code, stdout.String(), c.code, c.stdout)
		}
	}

	// A reader that went away: a write error and exit 1, not death by SIGPIPE.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	cmd := exec.Command(bin, "version")
	cmd.Stdout = w
	err = cmd.Run()
	w.Close()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != exitFailed {
		t.Errorf("version into a closed pipe: %v, want exit %d", err, exitFailed)
	}
}

func TestOneLineCutsWholeCharacters(t *testing.T) {
	got := oneLine(strings.Repeat("a", 499) + "é" + strings.Repeat("b", 10))
	if !utf8.ValidString(got) || got != strings.Repeat("a", 499)+"…" {
		t.Fatalf("got %q", got)
	}
}
