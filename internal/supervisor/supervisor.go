// Package supervisor holds where Supervisor lives, and the command
// supervisor-update.
//
// D-39: a worker's program is /etc/supervisor/conf.d/<user>-<name>.conf, and
// its log is in /var/log/supervisor/sites/<user>. /etc/supervisor, conf.d and
// /var/log/supervisor are trusted folders.
package supervisor

import (
	"errors"
	"io/fs"
	"time"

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
	ctl   = "/usr/bin/supervisorctl"

	// StopWait is how long Supervisor lets a worker stop before it kills
	// it: the program's stopwaitsecs.
	StopWait = time.Hour
	// UpdateTimeout is the most supervisorctl update may run: one worker's
	// whole stop, and five minutes more.
	UpdateTimeout = StopWait + 5*time.Minute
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

// Update makes Supervisor read its programs again, and start, stop or
// restart what changed. It prints what supervisorctl printed, also when it
// failed. The error is supervisorctl's.
//
// D-42: supervisorctl reread, then supervisorctl update, through the runner.
// update waits while a changed or removed worker stops, so it gets
// UpdateTimeout.
func Update(env Env) error {
	if err := program.RunAndPrint(env.Stdout, env.Programs, program.Program{Path: ctl, Args: []string{"reread"}}); err != nil {
		return err
	}
	return program.RunAndPrint(env.Stdout, env.Programs, program.Program{Path: ctl, Args: []string{"update"}, Timeout: UpdateTimeout})
}
