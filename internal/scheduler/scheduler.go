// Package scheduler holds a site's scheduler under cron and its commands,
// cron-write and cron-remove.
//
// D-43: a site's cron file is /etc/cron.d/site-<user>. Both commands take
// only a site user on the site list, and hold the list's lock from that
// check until their change is done.
package scheduler

import (
	"fmt"

	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/cron"
	"github.com/eeploi/eehelper/internal/php"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/siteuser"
)

// Env is what a command works with.
type Env = cmdenv.Env

// Write writes the cron file of the site user user, for PHP version v, and
// notes it in the site list. cron reads cron.d again by itself.
//
// D-44: no stdin. Every check comes first. Then the cron file, whole, 644,
// from the one text in the code, then CRON on the list.
func Write(env Env, user, v string) error {
	list, s, done, err := siteuser.LockUser(env.System, user)
	if err != nil {
		return err
	}
	defer done()
	if _, err := siteuser.Check(env, user); err != nil {
		return err
	}
	if err := php.CheckCLI(env.System, v); err != nil {
		return err
	}
	dir, err := cron.OpenDir(env.System)
	if err != nil {
		return err
	}
	defer dir.Close()
	name := cron.Name(user)
	if _, err := dir.Regular(name); err != nil {
		return refusal.Of(err)
	}
	// D-44: a write's temp name starts with a dot, so cron never reads a
	// half-written file.
	if err := dir.WriteFile(name, Text(user, v, s.Domain), 0o644); err != nil {
		return err
	}
	if !s.Cron {
		s.Cron = true
		if err := list.Write(user, s); err != nil {
			return fmt.Errorf("cron file written, but the site list: %w", err)
		}
	}
	_, err = fmt.Fprintf(env.Stdout, "written: cron %s for site user %s\n", cron.File(user), user)
	return err
}

// Remove takes the cron file of the site user user away and clears CRON.
// When neither is there, nothing changes.
//
// D-45: only site-<user>. One that is there must be a regular file.
func Remove(env Env, user string) error {
	list, s, done, err := siteuser.LockUser(env.System, user)
	if err != nil {
		return err
	}
	defer done()
	if _, err := siteuser.Check(env, user); err != nil {
		return err
	}
	dir, err := cron.OpenDir(env.System)
	if err != nil {
		return err
	}
	defer dir.Close()
	name := cron.Name(user)
	there, err := dir.Regular(name)
	if err != nil {
		return refusal.Of(err)
	}
	if !there && !s.Cron {
		_, err := fmt.Fprintf(env.Stdout, "no cron %s, nothing changed\n", cron.File(user))
		return err
	}
	if there {
		if err := dir.Remove(name); err != nil {
			return err
		}
	}
	if s.Cron {
		s.Cron = false
		if err := list.Write(user, s); err != nil {
			return fmt.Errorf("cron file removed, but the site list: %w", err)
		}
	}
	_, err = fmt.Fprintf(env.Stdout, "removed: cron %s\n", cron.File(user))
	return err
}
