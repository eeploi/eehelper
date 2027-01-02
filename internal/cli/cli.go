// Package cli holds the list of commands and runs one of them.
package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/eeploi/eehelper/internal/argtype"
	"github.com/eeploi/eehelper/internal/buildinfo"
	"github.com/eeploi/eehelper/internal/cert"
	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/nginx"
	"github.com/eeploi/eehelper/internal/php"
	"github.com/eeploi/eehelper/internal/pool"
	"github.com/eeploi/eehelper/internal/scheduler"
	"github.com/eeploi/eehelper/internal/siteuser"
	"github.com/eeploi/eehelper/internal/supervisor"
	"github.com/eeploi/eehelper/internal/vhost"
	"github.com/eeploi/eehelper/internal/worker"
)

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

// Env is what a command works with (D-18).
type Env = cmdenv.Env

// Gate is what every call passes before its command runs, but --help and an
// open command (D-12).
type Gate interface {
	// Admit checks who calls and reads the config, before the arguments are
	// checked. Its error is a *refusal.Error.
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
		Run:     func(env Env, a []string) error { return siteuser.Create(env, a[0], a[1]) },
	},
	{
		Name:    "run-as",
		Args:    []Arg{{"user", argtype.SiteUser}},
		Summary: "Run the script on stdin as the site user.",
		Run:     func(env Env, a []string) error { return siteuser.RunAs(env, a[0]) },
	},
	{
		Name:    "releases-own",
		Args:    []Arg{{"user", argtype.SiteUser}},
		Summary: "Give the site's releases back to the site user.",
		Run:     func(env Env, a []string) error { return siteuser.ReleasesOwn(env, a[0]) },
	},
	{
		Name:    "vhost-write",
		Args:    []Arg{{"domain", argtype.Domain}, {"user", argtype.SiteUser}, {"php-version", argtype.PHPVersion}},
		Summary: "Write the nginx vhost of a site user's domain.",
		Run:     func(env Env, a []string) error { return vhost.Write(env, a[0], a[1], a[2]) },
	},
	{
		Name:    "vhost-enable",
		Args:    []Arg{{"domain", argtype.Domain}},
		Summary: "Link the vhost into sites-enabled.",
		Run:     func(env Env, a []string) error { return vhost.Enable(env, a[0]) },
	},
	{
		Name:    "vhost-disable",
		Args:    []Arg{{"domain", argtype.Domain}},
		Summary: "Take the vhost's link out of sites-enabled.",
		Run:     func(env Env, a []string) error { return vhost.Disable(env, a[0]) },
	},
	{
		Name:    "vhost-remove",
		Args:    []Arg{{"domain", argtype.Domain}},
		Summary: "Remove the vhost and its link.",
		Run:     func(env Env, a []string) error { return vhost.Remove(env, a[0]) },
	},
	{
		Name:    "ssl-csr",
		Args:    []Arg{{"domain", argtype.Domain}},
		Summary: "Make the domain's key once and print a certificate request.",
		Run:     func(env Env, a []string) error { return cert.CSR(env, a[0]) },
	},
	{
		Name:    "ssl-write",
		Args:    []Arg{{"domain", argtype.Domain}},
		Summary: "Write the domain's certificate, from stdin.",
		Run:     func(env Env, a []string) error { return cert.Write(env, a[0]) },
	},
	{
		Name:    "ssl-remove",
		Args:    []Arg{{"domain", argtype.Domain}},
		Summary: "Remove the domain's certificate and key.",
		Run:     func(env Env, a []string) error { return cert.Remove(env, a[0]) },
	},
	{
		Name:    "php-pool-write",
		Args:    []Arg{{"php-version", argtype.PHPVersion}, {"user", argtype.SiteUser}},
		Summary: "Write the site user's PHP-FPM pool, test it and reload PHP-FPM.",
		Run:     func(env Env, a []string) error { return pool.Write(env, a[0], a[1]) },
	},
	{
		Name:    "php-fpm-reload",
		Args:    []Arg{{"php-version", argtype.PHPVersion}},
		Summary: "Reload PHP-FPM of that version through systemd.",
		Run:     func(env Env, a []string) error { return php.Reload(env, a[0]) },
	},
	{
		Name: "supervisor-write",
		Args: []Arg{{"user", argtype.SiteUser}, {"name", argtype.WorkerName},
			{"directory", argtype.Path}, {"processes", argtype.Processes}},
		Summary: "Write a site user's worker, with the command on stdin.",
		Run:     func(env Env, a []string) error { return worker.Write(env, a[0], a[1], a[2], a[3]) },
	},
	{
		Name:    "supervisor-remove",
		Args:    []Arg{{"user", argtype.SiteUser}, {"name", argtype.WorkerName}},
		Summary: "Remove a site user's worker.",
		Run:     func(env Env, a []string) error { return worker.Remove(env, a[0], a[1]) },
	},
	{
		Name:    "supervisor-update",
		Summary: "Make Supervisor read its workers again and apply the changes.",
		Run:     func(env Env, _ []string) error { return supervisor.Update(env) },
	},
	{
		Name:    "scheduler-write",
		Args:    []Arg{{"user", argtype.SiteUser}, {"php-version", argtype.PHPVersion}},
		Summary: "Write the site user's scheduler to cron: every minute, as that user.",
		Run:     func(env Env, a []string) error { return scheduler.Write(env, a[0], a[1]) },
	},
	{
		Name:    "scheduler-remove",
		Args:    []Arg{{"user", argtype.SiteUser}},
		Summary: "Remove the site user's scheduler from cron.",
		Run:     func(env Env, a []string) error { return scheduler.Remove(env, a[0]) },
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
		if !a.Type.Valid(rest[i]) {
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
