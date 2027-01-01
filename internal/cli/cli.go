// Package cli holds the list of commands and runs one of them.
package cli

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/eeploi/eehelper/internal/buildinfo"
)

// MaxArgLen caps every argument, whatever its pattern.
const MaxArgLen = 255

// Arg is one argument a command takes.
type Arg struct {
	Name    string         // as the usage shows it: <name>
	Pattern *regexp.Regexp // made with Pattern: the whole argument must match
}

// Command is one thing eehelper does.
type Command struct {
	Name    string
	Args    []Arg
	Summary string
	Run     func(stdout io.Writer, args []string) error
}

// UsageError is a call with an unknown command or a wrong argument.
type UsageError struct{ Reason string }

func (e *UsageError) Error() string { return e.Reason }

// Pattern compiles expr so that it must match a whole argument. expr must
// compile alone first, so a stray ")" can't close the anchored group early.
func Pattern(expr string) *regexp.Regexp {
	regexp.MustCompile(expr)
	return regexp.MustCompile(`^(?:` + expr + `)$`)
}

// D-1: a fixed list of commands. Each declares its arguments, and each argument
// is checked against a strict pattern before the command runs.
var Commands = []Command{
	{
		Name:    "version",
		Summary: "Print the version, the commit and the Go version.",
		Run:     version,
	},
}

// D-5: version tells what was built, so anyone can rebuild it and compare.
func version(stdout io.Writer, _ []string) error {
	_, err := fmt.Fprintf(stdout, "version %s\ncommit %s\ngo %s\n",
		buildinfo.Version, buildinfo.Commit, buildinfo.GoVersion())
	return err
}

// Run checks args against cmds and runs the command they name. The error goes
// back to main, which picks the exit code.
func Run(cmds []Command, args []string, stdout io.Writer) error {
	if len(args) > 0 && args[0] == "--help" {
		if len(args) > 1 {
			return &UsageError{"--help takes no arguments"}
		}
		_, err := io.WriteString(stdout, Usage(cmds))
		return err
	}
	if len(args) == 0 {
		return &UsageError{"no command given"}
	}
	var cmd *Command
	for i := range cmds {
		if cmds[i].Name == args[0] {
			cmd = &cmds[i]
		}
	}
	if cmd == nil {
		return &UsageError{"unknown command"}
	}
	rest := args[1:]
	if len(rest) != len(cmd.Args) {
		return &UsageError{fmt.Sprintf("%s takes %d arguments, not %d", cmd.Name, len(cmd.Args), len(rest))}
	}
	for i, a := range cmd.Args {
		if len(rest[i]) > MaxArgLen || !a.Pattern.MatchString(rest[i]) {
			return &UsageError{fmt.Sprintf("%s: <%s> is not valid", cmd.Name, a.Name)}
		}
	}
	return cmd.Run(stdout, rest)
}

// Usage lists every command with its arguments.
func Usage(cmds []Command) string {
	var b strings.Builder
	b.WriteString("usage: eehelper <command> [<argument>...]\n\n")
	lines := [][2]string{{"--help", "List the commands."}}
	for _, c := range cmds {
		call := c.Name
		for _, a := range c.Args {
			call += " <" + a.Name + ">"
		}
		lines = append(lines, [2]string{call, c.Summary})
	}
	width := 0
	for _, l := range lines {
		width = max(width, len(l[0]))
	}
	for _, l := range lines {
		fmt.Fprintf(&b, "  %-*s  %s\n", width, l[0], l[1])
	}
	return b.String()
}

// IsUsage reports whether err is a wrong call.
func IsUsage(err error) bool {
	var u *UsageError
	return errors.As(err, &u)
}
