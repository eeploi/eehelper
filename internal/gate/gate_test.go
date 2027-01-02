package gate

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eeploi/eehelper/internal/argtype"
	"github.com/eeploi/eehelper/internal/cli"
	"github.com/eeploi/eehelper/internal/config"
	"github.com/eeploi/eehelper/internal/refusal"
)

var uid = os.Geteuid()

// logLines notes every write to the log.
type logLines []string

func (l *logLines) Write(p []byte) (int, error) {
	*l = append(*l, string(p))
	return len(p), nil
}

// brokenLog is a system log that can't be reached.
type brokenLog struct{}

func (brokenLog) Write([]byte) (int, error) { return 0, errors.New("no system log") }

// etc makes a trusted config folder with text as its config.
func etc(t *testing.T, text string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "eehelper")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, config.File)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

const good = "# Written by the setup.\nDEPLOY_USER=deploy\n"

// passing is a gate every check passes: root, through sudo as the deploy user.
func passing(t *testing.T, log io.Writer) *Gate {
	return &Gate{EUID: 0, ConfigOwner: uid, SudoUser: "deploy", ConfigDir: etc(t, good), Log: log, Limits: func() error { return nil }}
}

func TestAdmit(t *testing.T) {
	g := passing(t, &logLines{})
	if err := g.Admit(); err != nil {
		t.Fatal(err)
	}
	if g.Config.DeployUser != "deploy" || g.DeployUser() != "deploy" {
		t.Fatalf("deploy user %q", g.Config.DeployUser)
	}
}

// TestNotRootComesFirst: a caller that isn't root is refused before the config
// is read, so a missing config doesn't show.
func TestNotRootComesFirst(t *testing.T) {
	g := &Gate{EUID: 1000, ConfigOwner: uid, SudoUser: "deploy", ConfigDir: filepath.Join(t.TempDir(), "none")}
	err := g.Admit()
	if !refusal.Is(err) || err.Error() != "runs only through sudo, as the deploy user" {
		t.Fatalf("got %v", err)
	}
}

func TestRefusals(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, g *Gate){
		"not root":           func(t *testing.T, g *Gate) { g.EUID = 1000 },
		"no sudo":            func(t *testing.T, g *Gate) { g.SudoUser = "" },
		"wrong SUDO_USER":    func(t *testing.T, g *Gate) { g.SudoUser = "other" },
		"SUDO_USER root":     func(t *testing.T, g *Gate) { g.SudoUser = "root" },
		"SUDO_USER not name": func(t *testing.T, g *Gate) { g.SudoUser = "deploy\n" },
		"no config folder":   func(t *testing.T, g *Gate) { g.ConfigDir = filepath.Join(t.TempDir(), "none") },
		"no config file":     func(t *testing.T, g *Gate) { os.Remove(filepath.Join(g.ConfigDir, config.File)) },
		"folder a link": func(t *testing.T, g *Gate) {
			link := g.ConfigDir + "-link"
			if err := os.Symlink(g.ConfigDir, link); err != nil {
				t.Fatal(err)
			}
			g.ConfigDir = link
		},
		"file a link": func(t *testing.T, g *Gate) {
			file := filepath.Join(g.ConfigDir, config.File)
			other := filepath.Join(g.ConfigDir, "other.conf")
			if err := os.Rename(file, other); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("other.conf", file); err != nil {
				t.Fatal(err)
			}
		},
		"folder writable by group":  func(t *testing.T, g *Gate) { os.Chmod(g.ConfigDir, 0o775) },
		"folder writable by others": func(t *testing.T, g *Gate) { os.Chmod(g.ConfigDir, 0o757) },
		"file writable by group":    func(t *testing.T, g *Gate) { os.Chmod(filepath.Join(g.ConfigDir, config.File), 0o664) },
		"file writable by others":   func(t *testing.T, g *Gate) { os.Chmod(filepath.Join(g.ConfigDir, config.File), 0o646) },
		"wrong owner":               func(t *testing.T, g *Gate) { g.ConfigOwner = uid + 1 },
		"a bad line":                func(t *testing.T, g *Gate) { g.ConfigDir = etc(t, good+"OTHER=1\n") },
		"DEPLOY_USER twice":         func(t *testing.T, g *Gate) { g.ConfigDir = etc(t, good+"DEPLOY_USER=deploy\n") },
		"DEPLOY_USER=root": func(t *testing.T, g *Gate) {
			g.ConfigDir = etc(t, "DEPLOY_USER=root\n")
			g.SudoUser = "root"
		},
		"too large": func(t *testing.T, g *Gate) {
			g.ConfigDir = etc(t, good+strings.Repeat("#", config.MaxSize))
		},
	} {
		t.Run(name, func(t *testing.T) {
			var log logLines
			g := passing(t, &log)
			change(t, g)
			ran := false
			cmds := []cli.Command{{
				Name:    "site-test",
				Args:    []cli.Arg{{Name: "user", Type: argtype.SiteUser}},
				Summary: "A test command.",
				Run:     func(cli.Env, []string) error { ran = true; return nil },
			}}
			err := cli.Run(cmds, []string{"site-test", "shop_example"}, cli.Env{Stdout: io.Discard}, g)
			if !refusal.Is(err) {
				t.Fatalf("got %v, want a refusal", err)
			}
			if ran || len(log) != 0 {
				t.Fatalf("ran %v, logged %q", ran, log)
			}
		})
	}
}

// TestLogLine: a call that passes logs one line before it runs, and what the
// command reads on stdin never shows in it.
func TestLogLine(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	w.WriteString("secret-password\n")
	w.Close()
	var log logLines
	var stdin string
	cmds := []cli.Command{{
		Name:    "site-test",
		Args:    []cli.Arg{{Name: "domain", Type: argtype.Domain}, {Name: "user", Type: argtype.SiteUser}},
		Summary: "A test command.",
		Run: func(cli.Env, []string) error {
			if len(log) != 1 {
				t.Errorf("not logged before the command ran: %q", log)
			}
			data, err := io.ReadAll(r)
			stdin = string(data)
			return err
		},
	}}
	if err := cli.Run(cmds, []string{"site-test", "example.com", "shop_example"}, cli.Env{Stdout: io.Discard}, passing(t, &log)); err != nil {
		t.Fatal(err)
	}
	if stdin != "secret-password\n" {
		t.Fatalf("the command read %q", stdin)
	}
	if len(log) != 1 || log[0] != "deploy: site-test example.com shop_example" {
		t.Fatalf("logged %q", log)
	}
}

func TestLogLineNoArguments(t *testing.T) {
	var log logLines
	g := passing(t, &log)
	if err := g.Admit(); err != nil {
		t.Fatal(err)
	}
	g.Record("server-test", nil)
	if len(log) != 1 || log[0] != "deploy: server-test" {
		t.Fatalf("logged %q", log)
	}
}

// TestOpenLogsNothing: version and --help run for a caller that isn't root,
// with no config, and log nothing.
func TestOpenLogsNothing(t *testing.T) {
	var log logLines
	g := &Gate{EUID: 1000, ConfigOwner: uid, ConfigDir: filepath.Join(t.TempDir(), "none"), Log: &log}
	for _, args := range [][]string{{"version"}, {"--help"}} {
		if err := cli.Run(cli.Commands, args, cli.Env{Stdout: io.Discard}, g); err != nil {
			t.Errorf("%q: %v", args, err)
		}
	}
	if len(log) != 0 {
		t.Fatalf("logged %q", log)
	}
}

// TestBrokenLogGoesOn: a system log that can't be reached doesn't stop the call.
func TestBrokenLogGoesOn(t *testing.T) {
	ran := false
	cmds := []cli.Command{{Name: "server-test", Summary: "A test command.", Run: func(cli.Env, []string) error { ran = true; return nil }}}
	if err := cli.Run(cmds, []string{"server-test"}, cli.Env{Stdout: io.Discard}, passing(t, brokenLog{})); err != nil || !ran {
		t.Fatalf("got %v, ran %v", err, ran)
	}
}

// TestLimitsBeforeTheLog: the limits are set after the checks and before the
// log line, so a caller's limits can't keep the line out.
func TestLimitsBeforeTheLog(t *testing.T) {
	var log logLines
	g := passing(t, &log)
	var steps []string
	g.Limits = func() error {
		steps = append(steps, "limits, log "+strings.Join(log, ""))
		return nil
	}
	cmds := []cli.Command{{Name: "server-test", Summary: "A test command.", Run: func(cli.Env, []string) error {
		steps = append(steps, "run, log "+strings.Join(log, ""))
		return nil
	}}}
	if err := cli.Run(cmds, []string{"server-test"}, cli.Env{Stdout: io.Discard}, g); err != nil {
		t.Fatal(err)
	}
	if want := "limits, log |run, log deploy: server-test"; strings.Join(steps, "|") != want {
		t.Fatalf("steps %q, want %q", strings.Join(steps, "|"), want)
	}
}

// TestLimitsFailure: limits that can't be set, or none given, stop the call
// before the log and the command. It is a failure, not a refusal.
func TestLimitsFailure(t *testing.T) {
	for name, limits := range map[string]func() error{
		"fails":      func() error { return errors.New("nofile: operation not permitted") },
		"none given": nil,
	} {
		t.Run(name, func(t *testing.T) {
			var log logLines
			g := passing(t, &log)
			g.Limits = limits
			ran := false
			cmds := []cli.Command{{Name: "server-test", Summary: "A test command.", Run: func(cli.Env, []string) error { ran = true; return nil }}}
			err := cli.Run(cmds, []string{"server-test"}, cli.Env{Stdout: io.Discard}, g)
			if err == nil || refusal.Is(err) || cli.IsUsage(err) || !strings.HasPrefix(err.Error(), "resource limits: ") {
				t.Fatalf("got %v, want a failure", err)
			}
			if ran || len(log) != 0 {
				t.Fatalf("ran %v, logged %q", ran, log)
			}
		})
	}
}
