// Package worker holds a site's workers under Supervisor and their commands,
// supervisor-write and supervisor-remove.
//
// D-39: a worker is the program <user>-<name>, in
// /etc/supervisor/conf.d/<user>-<name>.conf. A site user's name has no -, so
// the name tells whose worker it is. Both commands take only a site user on
// the site list, and hold the list's lock from that check until their change
// is done.
package worker

import (
	"fmt"
	"io"
	"strings"

	"github.com/eeploi/eehelper/internal/argtype"
	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/sites"
	"github.com/eeploi/eehelper/internal/siteuser"
	"github.com/eeploi/eehelper/internal/supervisor"
	"github.com/eeploi/eehelper/internal/trust"
)

// Env is what a command works with.
type Env = cmdenv.Env

// MaxCommand caps a worker's command, in bytes.
const MaxCommand = 4 << 10

// Program is the Supervisor program of the worker name of the site user
// user.
func Program(user, name string) string { return user + "-" + name }

// file is the program's file name in conf.d.
func file(user, name string) string { return Program(user, name) + ".conf" }

// File is the program file of the worker name of the site user user.
func File(user, name string) string {
	return supervisor.Dir + "/" + supervisor.ConfD + "/" + file(user, name)
}

// Log is the log of the worker name of the site user user.
func Log(user, name string) string {
	return supervisor.LogDir + "/" + supervisor.Sites + "/" + user + "/" + Program(user, name) + ".log"
}

// Write writes the program of the worker name of the site user user, with
// the command on stdin. It doesn't run supervisorctl: the app calls
// supervisor-update after it.
//
// D-40: the command is read and checked before the lock. Every check comes
// first. Then the site's log folder, then the program, whole, 644.
func Write(env Env, user, name, directory, processes string) error {
	command, err := readCommand(env.Stdin)
	if err != nil {
		return err
	}
	_, s, done, err := siteuser.LockUser(env.System, user)
	if err != nil {
		return err
	}
	defer done()
	account, err := siteuser.Check(env, user)
	if err != nil {
		return err
	}
	// D-40: Supervisor changes into the folder as the site user, so the
	// folder is only a path here: root never opens it.
	site := sites.Home(user) + "/" + s.Domain + "/"
	if !argtype.Path.Valid(directory) || !strings.HasPrefix(directory, site) {
		return refusal.New("the directory must be a folder in %s", site)
	}
	conf, err := supervisor.OpenConfD(env.System)
	if err != nil {
		return err
	}
	defer conf.Close()
	f := file(user, name)
	if _, err := conf.Regular(f); err != nil {
		return refusal.Of(err)
	}
	if err := makeLogs(env.System, user, account.GID); err != nil {
		return err
	}
	if err := conf.WriteFile(f, Text(user, name, directory, processes, command), 0o644); err != nil {
		return err
	}
	_, err = fmt.Fprintf(env.Stdout, "written: worker %s for site user %s\n", File(user, name), user)
	return err
}

// makeLogs makes the log folder of the site user user: sites in
// Supervisor's log folder, root's and 755, and in it user, root's, group
// gid and 750. Each folder there already must be trusted (D-13). A refused
// call made nothing: sites is made only when it isn't there, and then
// neither is user.
//
// D-39: the site reads its own logs, and can't swap them for a link.
func makeLogs(sys cmdenv.System, user string, gid int) error {
	logs, err := trust.Open(sys.SupervisorLogs, sys.UID)
	if err != nil {
		return refusal.New("Supervisor's log folder: %v", err)
	}
	defer logs.Close()
	all, err := logs.Sub(supervisor.Sites, true)
	if err != nil {
		return refusal.Of(err)
	}
	defer all.Close()
	own, err := all.Sub(user, true)
	if err != nil {
		return refusal.Of(err)
	}
	defer own.Close()
	return own.SetGroup(gid, 0o750)
}

// Remove takes the program of the worker name of the site user user away.
// When it isn't there, nothing changes. Its log stays. It doesn't run
// supervisorctl: the app calls supervisor-update after it.
//
// D-42: only <user>-<name>.conf. One that is there must be a regular file.
func Remove(env Env, user, name string) error {
	_, _, done, err := siteuser.LockUser(env.System, user)
	if err != nil {
		return err
	}
	defer done()
	if _, err := siteuser.Check(env, user); err != nil {
		return err
	}
	conf, err := supervisor.OpenConfD(env.System)
	if err != nil {
		return err
	}
	defer conf.Close()
	f := file(user, name)
	there, err := conf.Regular(f)
	if err != nil {
		return refusal.Of(err)
	}
	if !there {
		_, err := fmt.Fprintf(env.Stdout, "no worker %s, nothing changed\n", File(user, name))
		return err
	}
	if err := conf.Remove(f); err != nil {
		return err
	}
	_, err = fmt.Fprintf(env.Stdout, "removed: worker %s\n", File(user, name))
	return err
}

// readCommand reads the worker's command from r, as checkCommand checks it.
func readCommand(r io.Reader) (string, error) {
	// The command, a line feed, and one byte more to see a longer one.
	data, err := io.ReadAll(io.LimitReader(r, MaxCommand+2))
	if err != nil {
		return "", fmt.Errorf("stdin: %w", err)
	}
	return checkCommand(data)
}

// checkCommand takes data, the command with at most one line feed after it,
// and returns the command. What is refused is never printed: only why.
//
// D-40: one line, at most MaxCommand bytes, printable ASCII, not only
// spaces. No %, which Supervisor would expand, and no ; or # after a space,
// where Supervisor's config reader starts a comment.
func checkCommand(data []byte) (string, error) {
	command := strings.TrimSuffix(string(data), "\n")
	if len(command) > MaxCommand {
		return "", refusal.New("stdin: the command is longer than %d bytes", MaxCommand)
	}
	if strings.Trim(command, " ") == "" {
		return "", refusal.New("stdin: no command")
	}
	for i := 0; i < len(command); i++ {
		switch c := command[i]; {
		case c == '\n':
			return "", refusal.New("stdin: the command is more than one line")
		case c < ' ' || c > '~':
			return "", refusal.New("stdin: the command has a byte that isn't printable ASCII")
		case c == '%':
			return "", refusal.New("stdin: the command has a %%, which Supervisor would expand")
		}
	}
	if strings.Contains(command, " ;") || strings.Contains(command, " #") {
		return "", refusal.New("stdin: the command has a ; or # after a space, which Supervisor reads as a comment")
	}
	return command, nil
}
