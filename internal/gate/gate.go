// Package gate holds the checks every call passes before its command runs:
// who calls, the config, and the system log.
package gate

import (
	"errors"
	"fmt"
	"io"
	"log/syslog"
	"strings"

	"github.com/eeploi/eehelper/internal/argtype"
	"github.com/eeploi/eehelper/internal/cli"
	"github.com/eeploi/eehelper/internal/config"
)

// Gate implements cli.Gate.
//
// D-18: no test switch. The checks take what they look at as values: main
// passes the real ones, tests pass their own.
type Gate struct {
	// EUID is the effective user id. Only root (0) passes.
	EUID int
	// ConfigOwner is who must own the config folder and file: the effective
	// user. main passes EUID; a test, its own user.
	ConfigOwner int
	// SudoUser is SUDO_USER, read before main cleared the environment.
	SudoUser string
	// ConfigDir is the config folder: config.Dir.
	ConfigDir string
	// Log gets one line per call that passed.
	Log io.Writer
	// Limits sets every resource limit: limits.Set.
	Limits func() error

	// Config is what the config set, once Admit passed.
	Config config.Config
}

const throughSudo = "runs only through sudo, as the deploy user"

// Admit checks who calls and reads the config.
//
// D-12: a caller that isn't root is refused before the config is read. Then
// the config is read, and the caller must have come through sudo as the
// deploy user.
func (g *Gate) Admit() error {
	if g.EUID != 0 {
		return &cli.Refusal{Reason: throughSudo}
	}
	c, err := config.Load(g.ConfigDir, g.ConfigOwner)
	if err != nil {
		return &cli.Refusal{Reason: err.Error()}
	}
	if g.SudoUser == "" {
		return &cli.Refusal{Reason: throughSudo + ", not as root itself"}
	}
	if !argtype.UserName.Valid(g.SudoUser) || g.SudoUser != c.DeployUser {
		return &cli.Refusal{Reason: throughSudo + " " + c.DeployUser}
	}
	g.Config = c
	return nil
}

// DeployUser is the config's deploy user, once Admit passed.
func (g *Gate) DeployUser() string { return g.Config.DeployUser }

// SetLimits gives every resource limit its fixed value, after the arguments
// passed. If one can't be set, the command doesn't run.
//
// D-2: the caller's resource limits stop counting here.
func (g *Gate) SetLimits() error {
	if g.Limits == nil {
		return errors.New("resource limits: none given")
	}
	if err := g.Limits(); err != nil {
		return fmt.Errorf("resource limits: %w", err)
	}
	return nil
}

// Record logs the call, after the limits are set.
//
// D-16: one line, "<caller>: <command> <arguments>". Only the checked
// arguments, never stdin. A log that can't be written to doesn't stop the call.
func (g *Gate) Record(command string, args []string) {
	line := g.SudoUser + ": " + strings.Join(append([]string{command}, args...), " ")
	_, _ = io.WriteString(g.Log, line)
}

// Syslog writes to the system log, tag eehelper. It connects at each write,
// so a call that logs nothing never connects.
type Syslog struct{}

func (Syslog) Write(p []byte) (int, error) {
	w, err := syslog.New(syslog.LOG_NOTICE|syslog.LOG_USER, "eehelper")
	if err != nil {
		return 0, err
	}
	defer w.Close()
	return w.Write(p)
}
