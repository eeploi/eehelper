package siteuser

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/tty/ttytest"
)

// TestRunAs: the exact program, with stdin, stdout and stderr passed
// straight through, in a session of its own, for at most an hour.
func TestRunAs(t *testing.T) {
	s := newServer(t)
	s.addSite("shop_example", "shop.example")
	env := s.env()
	env.Stdin = strings.NewReader("echo hi\n")
	if err := RunAs(env, "shop_example"); err != nil {
		t.Fatal(err)
	}
	want := program.Program{
		Path: "/usr/sbin/runuser",
		Args: []string{"-u", "shop_example", "--", "/usr/bin/env", "-i",
			"HOME=/srv/sites/shop_example", "USER=shop_example", "LOGNAME=shop_example",
			"PATH=/usr/local/bin:/usr/bin:/bin", "LANG=C.UTF-8", "/bin/bash", "-s"},
		Stdin:      env.Stdin,
		Stdout:     env.Stdout,
		Stderr:     env.Stderr,
		Timeout:    time.Hour,
		NewSession: true,
	}
	if len(s.runner.Calls) != 1 || !reflect.DeepEqual(s.runner.Calls[0], want) {
		t.Fatalf("ran %+v, want %+v", s.runner.Calls, want)
	}
}

// TestRunAsEnvironment: env -i, then exactly these five variables.
func TestRunAsEnvironment(t *testing.T) {
	s := newServer(t)
	s.addSite("shop_example", "shop.example")
	if err := RunAs(s.env(), "shop_example"); err != nil {
		t.Fatal(err)
	}
	args := s.runner.Calls[0].Args
	i := 0
	for args[i] != "/usr/bin/env" {
		i++
	}
	var vars []string
	for _, a := range args[i+2:] {
		if !strings.Contains(a, "=") {
			break
		}
		vars = append(vars, a)
	}
	want := []string{"HOME=/srv/sites/shop_example", "USER=shop_example", "LOGNAME=shop_example", "PATH=/usr/local/bin:/usr/bin:/bin", "LANG=C.UTF-8"}
	if args[i+1] != "-i" || !reflect.DeepEqual(vars, want) {
		t.Fatalf("env %q, want -i %q", args[i+1:], want)
	}
}

// TestRunAsTerminal: stdin, stdout or stderr on a terminal is refused, and
// nothing runs.
func TestRunAsTerminal(t *testing.T) {
	for _, which := range []string{"stdin", "stdout", "stderr"} {
		s := newServer(t)
		s.addSite("shop_example", "shop.example")
		pty := ttytest.Open(t)
		env := s.env()
		switch which {
		case "stdin":
			env.Stdin = pty
		case "stdout":
			env.Stdout = pty
		case "stderr":
			env.Stderr = pty
		}
		if err := RunAs(env, "shop_example"); !isRefusal(err) {
			t.Errorf("%s a terminal: got %v, want a refusal", which, err)
		}
		if len(s.runner.Calls) != 0 {
			t.Errorf("%s a terminal: ran %+v", which, s.runner.Calls)
		}
	}
}

// TestRunAsFiles: files and pipes are not terminals.
func TestRunAsFiles(t *testing.T) {
	s := newServer(t)
	s.addSite("shop_example", "shop.example")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	env := s.env()
	env.Stdin, env.Stdout, env.Stderr = null, w, w
	if err := RunAs(env, "shop_example"); err != nil {
		t.Fatal(err)
	}
}

// TestRunAsFails: a script that fails is a failure, exit 1, with its exit
// code in the error line.
func TestRunAsFails(t *testing.T) {
	s := newServer(t)
	s.addSite("shop_example", "shop.example")
	failed := &program.Error{Path: "/usr/sbin/runuser", How: "exit status 3"}
	s.runner.Err = failed
	err := RunAs(s.env(), "shop_example")
	if !errors.Is(err, failed) || isRefusal(err) || err.Error() != "the script failed: /usr/sbin/runuser: exit status 3" {
		t.Fatalf("got %v", err)
	}
}
