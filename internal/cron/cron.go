// Package cron holds where cron reads a site's scheduler.
//
// D-43: a site's cron file is /etc/cron.d/site-<user>. /etc/cron.d is a
// trusted folder. Without it, cron counts as not installed.
package cron

import (
	"errors"
	"io/fs"

	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/trust"
)

// Dir is cron's folder of system crontabs.
const Dir = "/etc/cron.d"

// SchedulerName is the name in Dir of the scheduler's cron file, for the
// site user user. cron skips a name with a dot, and a site user's name has
// none. The prefix keeps it clear of a package's own file: some have an _
// too.
func SchedulerName(user string) string { return "site-" + user }

// SchedulerFile is the scheduler's cron file of the site user user.
func SchedulerFile(user string) string { return Dir + "/" + SchedulerName(user) }

// OpenDir opens cron.d, held open. It must be a trusted folder (D-13).
// Anything else is refused.
func OpenDir(sys cmdenv.System) (*trust.Dir, error) {
	dir, err := trust.Open(sys.CronD, sys.UID)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, refusal.New("cron is not installed: no %s", Dir)
	case err != nil:
		return nil, refusal.New("cron: %v", err)
	}
	return dir, nil
}
