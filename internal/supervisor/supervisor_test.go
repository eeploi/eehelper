package supervisor

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/program/programtest"
	"github.com/eeploi/eehelper/internal/refusal"
)

var (
	reread = program.Program{Path: "/usr/bin/supervisorctl", Args: []string{"reread"}}
	update = program.Program{Path: "/usr/bin/supervisorctl", Args: []string{"update"}, Timeout: 65 * time.Minute}
)

// TestUpdate: reread, then update, each printing what supervisorctl printed.
// update waits while a worker stops, so it gets an hour and five minutes.
func TestUpdate(t *testing.T) {
	var out strings.Builder
	var r programtest.Runner
	r.Func = func(p program.Program) ([]byte, error) { return []byte(p.Args[0] + ": done\n"), nil }
	if err := Update(Env{Stdout: &out, Programs: &r}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.Calls, []program.Program{reread, update}) {
		t.Fatalf("ran %+v", r.Calls)
	}
	if got := out.String(); got != "reread: done\nupdate: done\n" {
		t.Fatalf("printed %q", got)
	}
}

// TestUpdateStopsWhenRereadFails: no update after a failed reread. The
// failure is supervisorctl's, with what it printed.
func TestUpdateStopsWhenRereadFails(t *testing.T) {
	var out strings.Builder
	failed := &program.Error{Path: "/usr/bin/supervisorctl", How: "exit status 2"}
	r := programtest.Runner{Output: []byte("ERROR: CANT_REREAD\n"), Err: failed}
	err := Update(Env{Stdout: &out, Programs: &r})
	if !errors.Is(err, failed) || refusal.Is(err) {
		t.Fatalf("got %v", err)
	}
	if !reflect.DeepEqual(r.Calls, []program.Program{reread}) {
		t.Fatalf("ran %+v", r.Calls)
	}
	if got := out.String(); got != "ERROR: CANT_REREAD\n" {
		t.Fatalf("printed %q", got)
	}
}
