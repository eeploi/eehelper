package supervisor

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/program/programtest"
	"github.com/eeploi/eehelper/internal/refusal"
)

var (
	active   = program.Program{Path: "/usr/bin/systemctl", Args: []string{"is-active", "--quiet", "eehelper-supervisor-update.service"}}
	reread   = program.Program{Path: "/usr/bin/supervisorctl", Args: []string{"reread"}}
	startRun = program.Program{Path: "/usr/bin/systemd-run",
		Args: []string{"--unit=eehelper-supervisor-update", "--collect", "--quiet", "--property=RuntimeMaxSec=65min",
			"/usr/bin/supervisorctl", "update"}}
	// inactive is systemctl is-active's answer for a unit that doesn't run.
	inactive = &program.Error{Path: "/usr/bin/systemctl", How: "exit status 3"}
)

// runner answers is-active with answer, and each other program with out and
// err by its path.
func runner(answer error, out map[string]string, errs map[string]error) *programtest.Runner {
	return &programtest.Runner{Func: func(p program.Program) ([]byte, error) {
		if p.Path == active.Path {
			return nil, answer
		}
		return []byte(out[p.Path]), errs[p.Path]
	}}
}

// TestUpdate: reread through the runner, then update handed to systemd, with
// the exact arguments. It prints reread's output and one line.
func TestUpdate(t *testing.T) {
	var out strings.Builder
	r := runner(inactive, map[string]string{reread.Path: "shop_example-queue: available\n"}, nil)
	if err := Update(Env{Stdout: &out, Programs: r}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.Calls, []program.Program{active, reread, startRun}) {
		t.Fatalf("ran %+v", r.Calls)
	}
	want := "shop_example-queue: available\n" +
		"started: supervisorctl update, in systemd unit eehelper-supervisor-update; its output goes to the journal\n"
	if got := out.String(); got != want {
		t.Fatalf("printed %q", got)
	}
}

// TestUpdateRefusedWhileRunning: while the unit is active, the call is
// refused and runs nothing else.
func TestUpdateRefusedWhileRunning(t *testing.T) {
	var out strings.Builder
	r := runner(nil, nil, nil)
	err := Update(Env{Stdout: &out, Programs: r})
	if !refusal.Is(err) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if !reflect.DeepEqual(r.Calls, []program.Program{active}) || out.Len() != 0 {
		t.Fatalf("ran %+v, printed %q", r.Calls, out.String())
	}
}

// TestUpdateFails: a failed reread stops the call before systemd-run. A
// failed systemd-run is the call's failure, with what it printed. Neither is
// a refusal.
func TestUpdateFails(t *testing.T) {
	for _, c := range []struct {
		failing string
		ran     []program.Program
		printed string
	}{
		{reread.Path, []program.Program{active, reread}, "ERROR: CANT_REREAD\n"},
		{startRun.Path, []program.Program{active, reread, startRun}, "Failed to start transient service unit\n"},
	} {
		var out strings.Builder
		failed := &program.Error{Path: c.failing, How: "exit status 1"}
		r := runner(inactive,
			map[string]string{reread.Path: "ERROR: CANT_REREAD\n", startRun.Path: "Failed to start transient service unit\n"},
			map[string]error{c.failing: failed})
		err := Update(Env{Stdout: &out, Programs: r})
		if !errors.Is(err, failed) || refusal.Is(err) {
			t.Fatalf("%s: got %v", c.failing, err)
		}
		if !reflect.DeepEqual(r.Calls, c.ran) {
			t.Fatalf("%s: ran %+v", c.failing, r.Calls)
		}
		if got := out.String(); !strings.HasSuffix(got, c.printed) || strings.Contains(got, "started:") {
			t.Fatalf("%s: printed %q", c.failing, got)
		}
	}
}
