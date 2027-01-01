package siteuser

import (
	"fmt"
	"os"
	"time"

	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/sites"
	"github.com/eeploi/eehelper/internal/tty"
)

// RunAsTimeout is the most a run-as script may run.
const RunAsTimeout = time.Hour

// RunAs runs the script on stdin as the site user user, with its output
// passed straight through.
//
// D-24: runuser in a session of its own, from /, with env -i and a fixed
// environment. stdin, stdout and stderr pass straight through, and none may
// be a terminal. The time limit is one hour.
func RunAs(env Env, user string) error {
	if _, err := siteUser(env, user); err != nil {
		return err
	}
	if terminal(env.Stdin) {
		return refusal.New("run-as needs the script on stdin, not a terminal")
	}
	if terminal(env.Stdout) || terminal(env.Stderr) {
		return refusal.New("run-as needs its output in a pipe or a file, not a terminal")
	}
	_, err := env.Programs.Run(program.Program{
		Path: runuser,
		Args: []string{"-u", user, "--", "/usr/bin/env", "-i",
			"HOME=" + sites.Home(user), "USER=" + user, "LOGNAME=" + user,
			"PATH=/usr/local/bin:/usr/bin:/bin", "LANG=C.UTF-8", "/bin/bash", "-s"},
		Stdin:      env.Stdin,
		Stdout:     env.Stdout,
		Stderr:     env.Stderr,
		Timeout:    RunAsTimeout,
		NewSession: true,
	})
	if err != nil {
		return fmt.Errorf("the script failed: %w", err)
	}
	return nil
}

// terminal reports whether v is a file that is a terminal.
func terminal(v any) bool {
	f, ok := v.(*os.File)
	return ok && f != nil && tty.IsTerminal(f)
}
