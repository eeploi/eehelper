// D-3: GODEBUG settings are fixed here. The environment is cleared first, so
// a caller's GODEBUG drops out, except what the runtime read at start.
//go:debug tarinsecurepath=0
//go:debug zipinsecurepath=0

// Command eehelper is the only command the app may run as root on a server.
package main

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/eeploi/eehelper/internal/cli"
	"github.com/eeploi/eehelper/internal/config"
	"github.com/eeploi/eehelper/internal/environ"
	"github.com/eeploi/eehelper/internal/gate"
	"github.com/eeploi/eehelper/internal/limits"
	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/siteuser"
)

// D-4: the exit codes.
const (
	exitOK     = 0
	exitFailed = 1
	exitUsage  = 64
)

func main() {
	os.Exit(guard(os.Stderr, func() int {
		// D-2: SUDO_USER is read first, and kept only for the caller check and
		// the log. Then the environment is cleared, before anything else runs.
		sudoUser := os.Getenv("SUDO_USER")
		if err := environ.Reset(); err != nil {
			fmt.Fprintf(os.Stderr, "eehelper: %s\n", oneLine(err.Error()))
			return exitFailed
		}
		// D-4: a closed stdout or stderr gives a write error, not a SIGPIPE that
		// ends the program before main picks the exit code. Notify, not Ignore,
		// so child processes still get the default SIGPIPE.
		signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
		// D-18: the real values, the checks' only inputs, and the real runner
		// for the programs a command starts.
		euid := os.Geteuid()
		g := &gate.Gate{
			EUID:        euid,
			ConfigOwner: euid,
			SudoUser:    sudoUser,
			ConfigDir:   config.Dir,
			Log:         gate.Syslog{},
			Limits:      limits.Set,
		}
		env := cli.Env{
			Stdin:    os.Stdin,
			Stdout:   os.Stdout,
			Stderr:   os.Stderr,
			Programs: program.Exec{},
			System:   siteuser.Real(euid),
		}
		return run(cli.Commands, g, env, os.Args[1:], os.Stderr)
	}))
}

// run runs one command. Every error comes back here, and only here is the
// exit code picked.
func run(cmds []cli.Command, g cli.Gate, env cli.Env, args []string, stderr io.Writer) int {
	err := cli.Run(cmds, args, env, g)
	switch {
	case err == nil:
		return exitOK
	case cli.IsUsage(err):
		fmt.Fprintf(stderr, "eehelper: %s\n%s", oneLine(err.Error()), cli.Usage(cmds))
		return exitUsage
	// D-4: a refusal is one line with the reason, no usage: nothing ran.
	case cli.IsRefused(err):
		fmt.Fprintf(stderr, "eehelper: %s\n", oneLine(err.Error()))
		return exitUsage
	default:
		fmt.Fprintf(stderr, "eehelper: %s\n", oneLine(err.Error()))
		return exitFailed
	}
}

// guard catches a panic: one line on stderr, exit 1.
func guard(stderr io.Writer, f func() int) (code int) {
	defer func() {
		if v := recover(); v != nil {
			fmt.Fprintf(stderr, "eehelper: internal error: %s\n", oneLine(fmt.Sprint(v)))
			code = exitFailed
		}
	}()
	return f()
}

// oneLine keeps a message on one line of printable text.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, s)
	if len(s) > 500 {
		// Cut before a whole character, never inside one.
		n := 500
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n] + "…"
	}
	return s
}
