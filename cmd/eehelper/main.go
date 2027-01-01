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
	"github.com/eeploi/eehelper/internal/environ"
)

// D-4: the exit codes.
const (
	exitOK     = 0
	exitFailed = 1
	exitUsage  = 64
)

func main() {
	os.Exit(guard(os.Stderr, func() int {
		// D-2: the environment is cleared before anything else runs.
		if err := environ.Reset(); err != nil {
			fmt.Fprintf(os.Stderr, "eehelper: %s\n", oneLine(err.Error()))
			return exitFailed
		}
		// D-4: a closed stdout or stderr gives a write error, not a SIGPIPE that
		// ends the program before main picks the exit code. Notify, not Ignore,
		// so child processes still get the default SIGPIPE.
		signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
		return run(cli.Commands, os.Args[1:], os.Stdout, os.Stderr)
	}))
}

// run runs one command. Every error comes back here, and only here is the
// exit code picked.
func run(cmds []cli.Command, args []string, stdout, stderr io.Writer) int {
	err := cli.Run(cmds, args, stdout)
	switch {
	case err == nil:
		return exitOK
	case cli.IsUsage(err):
		fmt.Fprintf(stderr, "eehelper: %s\n%s", oneLine(err.Error()), cli.Usage(cmds))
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
