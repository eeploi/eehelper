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
	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/program/programtest"
	"github.com/eeploi/eehelper/internal/refusal"
)

var testCommands = []cli.Command{
	{Name: "ok", Summary: "Works.", Run: func(cli.Env, []string) error { return nil }},
	{Name: "fail", Summary: "Fails.", Run: func(cli.Env, []string) error { return errors.New("it failed\nsecond line") }},
	{Name: "crash", Summary: "Panics.", Run: func(cli.Env, []string) error { panic("boom\nsecond line") }},
}

// testGate passes every call, or refuses every call with its reason. limits
// is what setting the resource limits gives.
type testGate struct {
	refuse string
	limits error
}

func (g testGate) Admit() error {
	if g.refuse != "" {
		return &refusal.Error{Reason: g.refuse}
	}
	return nil
}

func (g testGate) SetLimits() error { return g.limits }

func (testGate) Record(string, []string) {}

func (testGate) DeployUser() string { return "deploy" }

// quiet is where a test's stdout goes when it doesn't matter.
var quiet = cli.Env{Stdout: io.Discard}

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
		code := guard(&stderr, func() int { return run(testCommands, testGate{}, quiet, c.args, &stderr) })
		if code != c.code {
			t.Errorf("%q: exit %d, want %d (stderr %q)", c.args, code, c.code, stderr.String())
		}
	}
}

func TestUsageErrorPrintsUsage(t *testing.T) {
	var stderr strings.Builder
	run(testCommands, testGate{}, quiet, []string{"unknown"}, &stderr)
	if want := "eehelper: unknown command\n" + cli.Usage(testCommands); stderr.String() != want {
		t.Fatalf("stderr %q, want %q", stderr.String(), want)
	}
}

// TestRefusalIsOneLine: exit 64 like a wrong call, with the reason and no usage.
func TestRefusalIsOneLine(t *testing.T) {
	var stderr strings.Builder
	code := run(testCommands, testGate{refuse: "refused\nsecond line"}, quiet, []string{"ok"}, &stderr)
	if code != exitUsage || stderr.String() != "eehelper: refused second line\n" {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestFailureIsOneLine(t *testing.T) {
	var stderr strings.Builder
	run(testCommands, testGate{}, quiet, []string{"fail"}, &stderr)
	if stderr.String() != "eehelper: it failed second line\n" {
		t.Fatalf("stderr %q", stderr.String())
	}
}

func TestPanicIsOneLine(t *testing.T) {
	var stderr strings.Builder
	code := guard(&stderr, func() int { return run(testCommands, testGate{}, quiet, []string{"crash"}, &stderr) })
	if code != exitFailed || stderr.String() != "eehelper: internal error: boom second line\n" {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
}

// TestLimitsFailure: limits that can't be set are a failure, exit 1, not a
// refusal. The command doesn't run.
func TestLimitsFailure(t *testing.T) {
	ran := false
	cmds := []cli.Command{{Name: "ok", Summary: "Works.", Run: func(cli.Env, []string) error { ran = true; return nil }}}
	var stderr strings.Builder
	code := run(cmds, testGate{limits: errors.New("resource limits: nofile: operation not permitted")}, quiet, []string{"ok"}, &stderr)
	if code != exitFailed || ran || stderr.String() != "eehelper: resource limits: nofile: operation not permitted\n" {
		t.Fatalf("exit %d, ran %v, stderr %q", code, ran, stderr.String())
	}
}

// TestNginxExitCodes: nginx-test and nginx-reload print what the program
// printed, and a program that fails gives exit 1 with its error on stderr.
func TestNginxExitCodes(t *testing.T) {
	failed := &program.Error{Path: "/usr/bin/x", How: "exit status 1"}
	for _, name := range []string{"nginx-test", "nginx-reload"} {
		for _, c := range []struct {
			err    error
			code   int
			stderr string
		}{
			{nil, exitOK, ""},
			{failed, exitFailed, "eehelper: /usr/bin/x: exit status 1\n"},
		} {
			r := &programtest.Runner{Output: []byte("what it said\n"), Err: c.err}
			var stdout, stderr strings.Builder
			code := run(cli.Commands, testGate{}, cli.Env{Stdout: &stdout, Programs: r}, []string{name}, &stderr)
			if code != c.code || stdout.String() != "what it said\n" || stderr.String() != c.stderr {
				t.Errorf("%s with %v: exit %d, stdout %q, stderr %q", name, c.err, code, stdout.String(), stderr.String())
			}
			if len(r.Calls) != 1 {
				t.Errorf("%s: ran %d programs, want 1", name, len(r.Calls))
			}
		}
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
	// The tests don't run as root: every call but version and --help is
	// refused, SUDO_USER or not, before the config is read.
	refused := "eehelper: runs only through sudo, as the deploy user\n"
	if os.Geteuid() == 0 {
		refused = ""
	}
	for _, c := range []struct {
		args   []string
		code   int
		stdout string
		stderr string
	}{
		{[]string{"version"}, exitOK, "version dev\n", ""},
		{[]string{"--help"}, exitOK, "usage: eehelper ", ""},
		{[]string{"version", "extra"}, exitUsage, "", "eehelper: version takes 0 arguments, not 1\n"},
		{[]string{"nope"}, exitUsage, "", refused},
		{nil, exitUsage, "", refused},
		{[]string{"nginx-test"}, exitUsage, "", refused},
		{[]string{"nginx-reload"}, exitUsage, "", refused},
		{[]string{"site-user-create", "shop_example", "shop.example"}, exitUsage, "", refused},
		{[]string{"run-as", "shop_example"}, exitUsage, "", refused},
		{[]string{"releases-own", "shop_example"}, exitUsage, "", refused},
	} {
		cmd := exec.Command(bin, c.args...)
		cmd.Env = append(os.Environ(), "PATH=/nonexistent", "HOME=/nonexistent", "GODEBUG=tarinsecurepath=1", "GOMAXPROCS=1", "GOGC=off", "LC_ALL=tr_TR.UTF-8", "SUDO_USER=deploy")
		var stdout, stderr strings.Builder
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		code := 0
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		if code != c.code || !strings.HasPrefix(stdout.String(), c.stdout) || !strings.HasPrefix(stderr.String(), c.stderr) {
			t.Errorf("%q: exit %d, stdout %q, stderr %q; want exit %d, stdout from %q, stderr from %q",
				c.args, code, stdout.String(), stderr.String(), c.code, c.stdout, c.stderr)
		}
		if c.stderr == refused && refused != "" && stderr.String() != refused {
			t.Errorf("%q: stderr %q, want only %q", c.args, stderr.String(), refused)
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
