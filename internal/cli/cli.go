// Package cli holds the list of commands and runs one of them.
package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/eeploi/eehelper/internal/argtype"
	"github.com/eeploi/eehelper/internal/buildinfo"
	"github.com/eeploi/eehelper/internal/nginx"
	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/siteuser"
)

// MaxArgLen caps every argument, whatever its pattern.
const MaxArgLen = 255

// Arg is one argument a command takes.
type Arg struct {
	Name string       // as the usage shows it: <name>
	Type argtype.Type // what the argument must be
}

// Command is one thing eehelper does.
type Command struct {
	Name    string
	Args    []Arg
	Summary string
	// D-11: an open command runs for anyone, with no other check and no log.
	Open bool
	Run  func(env Env, args []string) error
}

// Env is what a command works with.
//
// D-18: a command gets the programs it runs through Programs, and the
// system's files and folders through System, values like the checks' inputs.
// main passes the real ones; tests pass their own.
type Env struct {
	Stdin    io.Reader
	Stdout   io.Writer
	Stderr   io.Writer
	Programs program.Runner
	System   siteuser.System
	// DeployUser is the config's, once the gate let the call in.
	DeployUser string
}

// site is env for the site user commands.
func (env Env) site() siteuser.Env {
	return siteuser.Env{
		Stdin:      env.Stdin,
		Stdout:     env.Stdout,
		Stderr:     env.Stderr,
		Programs:   env.Programs,
		DeployUser: env.DeployUser,
		System:     env.System,
	}
}

// Gate is what every call passes before its command runs, but --help and an
// open command (D-12).
type Gate interface {
	// Admit checks who calls and reads the config, before the arguments are
	// checked. Its error is a *Refusal.
	Admit() error
	// SetLimits gives every resource limit its fixed value, after the
	// arguments passed. Its error is a failure, not a refusal.
	SetLimits() error
	// Record logs the call, after the limits are set.
	Record(command string, args []string)
	// DeployUser is the config's deploy user, once Admit passed.
	DeployUser() string
}

// UsageError is a call with an unknown command or a wrong argument.
type UsageError struct{ Reason string }

func (e *UsageError) Error() string { return e.Reason }

// Refusal is a call refused before it changed anything: a caller or a config
// the checks don't accept, or a command's own check.
type Refusal = refusal.Error

// D-1: a fixed list of commands. Each declares its arguments, and each argument
// is checked against a strict pattern before the command runs.
var Commands = []Command{
	{
		Name:    "version",
		Summary: "Print the version, the commit and the Go version.",
		Open:    true,
		Run:     version,
	},
	{
		Name:    "nginx-test",
		Summary: "Test nginx's config and print what nginx says.",
		Run:     func(env Env, _ []string) error { return nginx.Test(env.Stdout, env.Programs) },
	},
	{
		Name:    "nginx-reload",
		Summary: "Reload nginx through systemd.",
		Run:     func(env Env, _ []string) error { return nginx.Reload(env.Stdout, env.Programs) },
	},
	{
		Name:    "site-user-create",
		Args:    []Arg{{"user", argtype.SiteUser}, {"domain", argtype.Domain}},
		Summary: "Make the site user for a domain, with its home.",
		Run:     func(env Env, a []string) error { return siteuser.Create(env.site(), a[0], a[1]) },
	},
	{
		Name:    "run-as",
		Args:    []Arg{{"user", argtype.SiteUser}},
		Summary: "Run the script on stdin as the site user.",
		Run:     func(env Env, a []string) error { return siteuser.RunAs(env.site(), a[0]) },
	},
	{
		Name:    "releases-own",
		Args:    []Arg{{"user", argtype.SiteUser}},
		Summary: "Give the site's releases back to the site user.",
		Run:     func(env Env, a []string) error { return siteuser.ReleasesOwn(env.site(), a[0]) },
	},
}

// D-5: version tells what was built, so anyone can rebuild it and compare.
func version(env Env, _ []string) error {
	_, err := fmt.Fprintf(env.Stdout, "version %s\ncommit %s\ngo %s\n",
		buildinfo.Version, buildinfo.Commit, buildinfo.GoVersion())
	return err
}

// Run checks args against cmds and runs the command they name. The error goes
// back to main, which picks the exit code.
//
// D-12: the order. --help and an open command run first, for anyone. Every
// other call passes the gate, then its arguments are checked, then the
// resource limits are set, then it is logged, then it runs.
func Run(cmds []Command, args []string, env Env, gate Gate) error {
	if len(args) > 0 && args[0] == "--help" {
		if len(args) > 1 {
			return &UsageError{"--help takes no arguments"}
		}
		_, err := io.WriteString(env.Stdout, Usage(cmds))
		return err
	}
	var cmd *Command
	for i := range cmds {
		if len(args) > 0 && cmds[i].Name == args[0] {
			cmd = &cmds[i]
		}
	}
	open := cmd != nil && cmd.Open
	if !open {
		if err := gate.Admit(); err != nil {
			return err
		}
		env.DeployUser = gate.DeployUser()
	}
	if len(args) == 0 {
		return &UsageError{"no command given"}
	}
	if cmd == nil {
		return &UsageError{"unknown command"}
	}
	rest := args[1:]
	if len(rest) != len(cmd.Args) {
		return &UsageError{fmt.Sprintf("%s takes %d arguments, not %d", cmd.Name, len(cmd.Args), len(rest))}
	}
	for i, a := range cmd.Args {
		if len(rest[i]) > MaxArgLen || !a.Type.Valid(rest[i]) {
			return &UsageError{fmt.Sprintf("%s: <%s> is not valid", cmd.Name, a.Name)}
		}
	}
	if !open {
		// Before the log, so a caller's limits can't keep the line out.
		if err := gate.SetLimits(); err != nil {
			return err
		}
		gate.Record(cmd.Name, rest)
	}
	return cmd.Run(env, rest)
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

// IsRefused reports whether err is a refusal.
func IsRefused(err error) bool {
	var r *Refusal
	return errors.As(err, &r)
}
