// Package supervisor holds where Supervisor lives, and the command
// supervisor-update.
//
// D-39: a worker's program is /etc/supervisor/conf.d/<user>-<name>.conf, and
// its log is in /var/log/supervisor/sites/<user>. /etc/supervisor, conf.d and
// /var/log/supervisor are trusted folders.
package supervisor

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/trust"
)

// Env is what a command works with.
type Env = cmdenv.Env

const (
	// Dir is Supervisor's folder, with ConfD in it.
	Dir = "/etc/supervisor"
	// ConfD holds the programs Supervisor runs.
	ConfD = "conf.d"
	// LogDir is where Supervisor writes its logs.
	LogDir = "/var/log/supervisor"
	// Sites holds a folder per site user, in LogDir.
	Sites = "sites"
	// UpdateUnit is the systemd unit supervisorctl update runs in.
	UpdateUnit = "eehelper-supervisor-update"

	ctl       = "/usr/bin/supervisorctl"
	systemctl = "/usr/bin/systemctl"
	run       = "/usr/bin/systemd-run"
	// updateLimit is the most update may run: a worker's stopwaitsecs, an
	// hour, and five minutes more. systemd stops a run that passes it.
	updateLimit = "65min"
)

// OpenConfD opens Supervisor's conf.d, held open. Dir and conf.d must be
// trusted folders (D-13). Anything else is refused.
func OpenConfD(sys cmdenv.System) (*trust.Dir, error) {
	dir, err := openConfD(sys)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, refusal.New("Supervisor is not installed: no %s/%s", Dir, ConfD)
	case err != nil:
		return nil, refusal.New("Supervisor: %v", err)
	}
	return dir, nil
}

func openConfD(sys cmdenv.System) (*trust.Dir, error) {
	dir, err := trust.Open(sys.Supervisor, sys.UID)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return dir.Sub(ConfD, false)
}

// Update makes Supervisor read its programs again, then starts the update
// that starts, stops or restarts what changed, and returns at once. It
// prints what reread printed, also when it failed. The error is reread's or
// systemd-run's.
//
// D-42: refused while UpdateUnit is active. supervisorctl reread runs through
// the runner. supervisorctl update runs in UpdateUnit, a transient systemd
// service limited to updateLimit, and its output goes to the journal.
func Update(env Env) error {
	if _, err := env.Programs.Run(isActive); err == nil {
		return refusal.New("an update is still running (systemd unit %s), try again", UpdateUnit)
	}
	if err := program.RunAndPrint(env.Stdout, env.Programs, program.Program{Path: ctl, Args: []string{"reread"}}); err != nil {
		return err
	}
	if err := program.RunAndPrint(env.Stdout, env.Programs, startUpdate); err != nil {
		return err
	}
	_, err := fmt.Fprintf(env.Stdout, "started: supervisorctl update, in systemd unit %s; its output goes to the journal\n", UpdateUnit)
	return err
}

var (
	// isActive asks systemd whether UpdateUnit still runs: exit 0 when it
	// does.
	isActive = program.Program{Path: systemctl, Args: []string{"is-active", "--quiet", UpdateUnit + ".service"}}
	// startUpdate starts supervisorctl update in UpdateUnit. --collect
	// unloads the unit when it ends, failed too, so it never blocks the next
	// one.
	startUpdate = program.Program{Path: run, Args: []string{"--unit=" + UpdateUnit, "--collect", "--quiet",
		"--property=RuntimeMaxSec=" + updateLimit, ctl, "update"}}
)
