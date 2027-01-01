package cli

import (
	"errors"
	"io"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/eeploi/eehelper/internal/argtype"
	"github.com/eeploi/eehelper/internal/buildinfo"
	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/program/programtest"
)

// gate stands in for the real checks: it notes what Run asks of it.
type gate struct {
	refuse  error
	limits  error
	steps   []string
	records [][]string
}

func (g *gate) Admit() error {
	g.steps = append(g.steps, "admit")
	return g.refuse
}

func (g *gate) SetLimits() error {
	g.steps = append(g.steps, "limits")
	return g.limits
}

func (g *gate) Record(command string, args []string) {
	g.steps = append(g.steps, "record")
	g.records = append(g.records, append([]string{command}, args...))
}

func (g *gate) DeployUser() string { return "deploy" }

func TestVersion(t *testing.T) {
	v, c := buildinfo.Version, buildinfo.Commit
	t.Cleanup(func() { buildinfo.Version, buildinfo.Commit = v, c })
	buildinfo.Version, buildinfo.Commit = "1.2.3", "0123456789abcdef0123456789abcdef01234567"
	var out strings.Builder
	if err := Run(Commands, []string{"version"}, Env{Stdout: &out}, &gate{}); err != nil {
		t.Fatal(err)
	}
	want := "version 1.2.3\ncommit 0123456789abcdef0123456789abcdef01234567\ngo " + buildinfo.GoVersion() + "\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	var out strings.Builder
	if err := Run(Commands, []string{"--help"}, Env{Stdout: &out}, &gate{}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "usage: eehelper ") {
		t.Errorf("no usage line: %q", out.String())
	}
	for _, c := range Commands {
		if !strings.Contains(out.String(), "\n  "+c.Name) || !strings.Contains(out.String(), c.Summary) {
			t.Errorf("--help does not list %s", c.Name)
		}
	}
}

// The real list: names, summaries and argument types follow the rules.
func TestCommandList(t *testing.T) {
	name := regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	seen := map[string]bool{}
	for _, c := range Commands {
		if !name.MatchString(c.Name) || seen[c.Name] {
			t.Errorf("command name %q: not a name, or twice", c.Name)
		}
		seen[c.Name] = true
		if c.Summary == "" || c.Run == nil {
			t.Errorf("%s: no summary or no Run", c.Name)
		}
		for _, a := range c.Args {
			if !name.MatchString(a.Name) || a.Type == (argtype.Type{}) {
				t.Errorf("%s <%s>: not a name, or no type", c.Name, a.Name)
			}
		}
	}
}

// TestOpenCommands: only version runs without the checks. A command marked
// open by mistake would run for anyone, as root.
func TestOpenCommands(t *testing.T) {
	var open []string
	for _, c := range Commands {
		if c.Open {
			open = append(open, c.Name)
		}
	}
	if strings.Join(open, " ") != "version" {
		t.Fatalf("open commands %q, want only version", open)
	}
}

// A test list with one argument, to check how arguments are checked.
var testCommands = []Command{{
	Name:    "site-test",
	Args:    []Arg{{Name: "user", Type: argtype.New(`[a-z][a-z0-9_]*`, MaxArgLen)}},
	Summary: "A test command.",
	Run:     func(Env, []string) error { return nil },
}}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"unknown"},
		{"--help", "version"},
		{"--version"},
		{"site-test"},
		{"site-test", "a", "b"},
		{"site-test", ""},
		{"site-test", "Abc"},
		{"site-test", "abc\n"},
		{"site-test", "abc def"},
		{"site-test", "../abc"},
		{"site-test", "a" + strings.Repeat("b", MaxArgLen)},
	} {
		g := &gate{}
		err := Run(testCommands, args, Env{Stdout: io.Discard}, g)
		if !IsUsage(err) {
			t.Errorf("%q: got %v, want a usage error", args, err)
		}
		if len(g.records) != 0 {
			t.Errorf("%q: logged %q", args, g.records)
		}
	}
}

func TestGoodArgument(t *testing.T) {
	for _, arg := range []string{"a", "site_1", "a" + strings.Repeat("b", MaxArgLen-1)} {
		if err := Run(testCommands, []string{"site-test", arg}, Env{Stdout: io.Discard}, &gate{}); err != nil {
			t.Errorf("%q: %v", arg, err)
		}
	}
}

func TestCommandErrorComesBack(t *testing.T) {
	failed := errors.New("failed")
	cmds := []Command{{Name: "fail", Summary: "Fails.", Run: func(Env, []string) error { return failed }}}
	if err := Run(cmds, []string{"fail"}, Env{Stdout: io.Discard}, &gate{}); err != failed || IsUsage(err) {
		t.Fatalf("got %v, want the command's own error", err)
	}
}

// TestOrder: the gate, then the arguments, then the log, then the command.
func TestOrder(t *testing.T) {
	g := &gate{}
	cmds := []Command{{
		Name:    "site-test",
		Args:    []Arg{{Name: "user", Type: argtype.SiteUser}},
		Summary: "A test command.",
		Run: func(Env, []string) error {
			g.steps = append(g.steps, "run")
			return nil
		},
	}}
	if err := Run(cmds, []string{"site-test", "shop_example"}, Env{Stdout: io.Discard}, g); err != nil {
		t.Fatal(err)
	}
	if strings.Join(g.steps, " ") != "admit limits record run" {
		t.Errorf("steps %q", g.steps)
	}
	if len(g.records) != 1 || strings.Join(g.records[0], " ") != "site-test shop_example" {
		t.Errorf("logged %q", g.records)
	}
}

// TestRefusalComesFirst: a refused caller gets the refusal, whatever the
// call, and nothing runs or is logged.
func TestRefusalComesFirst(t *testing.T) {
	refused := &Refusal{Reason: "refused"}
	ran := false
	cmds := []Command{{
		Name:    "site-test",
		Args:    []Arg{{Name: "user", Type: argtype.SiteUser}},
		Summary: "A test command.",
		Run:     func(Env, []string) error { ran = true; return nil },
	}}
	for _, args := range [][]string{nil, {"unknown"}, {"site-test"}, {"site-test", "BAD"}, {"site-test", "shop_example"}} {
		g := &gate{refuse: refused}
		if err := Run(cmds, args, Env{Stdout: io.Discard}, g); err != refused || !IsRefused(err) || IsUsage(err) {
			t.Errorf("%q: got %v, want the refusal", args, err)
		}
		if len(g.records) != 0 || ran {
			t.Errorf("%q: logged %q, ran %v", args, g.records, ran)
		}
	}
}

// TestOpenSkipsTheGate: --help and an open command pass no check and log
// nothing, also with a wrong argument.
func TestOpenSkipsTheGate(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"version"}, {"--help", "x"}, {"version", "x"}} {
		g := &gate{refuse: &Refusal{Reason: "refused"}}
		err := Run(Commands, args, Env{Stdout: io.Discard}, g)
		if len(args) == 1 && err != nil || len(args) == 2 && !IsUsage(err) {
			t.Errorf("%q: got %v", args, err)
		}
		if len(g.steps) != 0 {
			t.Errorf("%q: the gate saw %q", args, g.steps)
		}
	}
}

// TestLimitsOnlyForARunningCommand: a wrong call sets no limits; a failure to
// set them stops the call before the log and the command.
func TestLimitsOnlyForARunningCommand(t *testing.T) {
	for _, args := range [][]string{nil, {"unknown"}, {"site-test"}, {"site-test", "BAD"}} {
		g := &gate{}
		Run(testCommands, args, Env{Stdout: io.Discard}, g)
		if strings.Join(g.steps, " ") != "admit" {
			t.Errorf("%q: steps %q", args, g.steps)
		}
	}
	failed := errors.New("resource limits: failed")
	ran := false
	cmds := []Command{{Name: "server-test", Summary: "A test command.", Run: func(Env, []string) error { ran = true; return nil }}}
	g := &gate{limits: failed}
	if err := Run(cmds, []string{"server-test"}, Env{Stdout: io.Discard}, g); err != failed || IsRefused(err) || IsUsage(err) {
		t.Fatalf("got %v, want the limits' own error", err)
	}
	if ran || len(g.records) != 0 {
		t.Fatalf("ran %v, logged %q", ran, g.records)
	}
}

// TestNginxCommands: each runs its one program, with no stdin, after the
// checks, and is logged once. What the program prints comes out on stdout.
func TestNginxCommands(t *testing.T) {
	for _, c := range []struct {
		name string
		want program.Program
	}{
		{"nginx-test", program.Program{Path: "/usr/sbin/nginx", Args: []string{"-t"}}},
		{"nginx-reload", program.Program{Path: "/usr/bin/systemctl", Args: []string{"reload", "nginx"}}},
	} {
		g := &gate{}
		r := &programtest.Runner{Output: []byte("nginx: ok\n")}
		var out strings.Builder
		if err := Run(Commands, []string{c.name}, Env{Stdout: &out, Programs: r}, g); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(r.Calls) != 1 || !reflect.DeepEqual(r.Calls[0], c.want) {
			t.Errorf("%s: ran %+v, want %+v", c.name, r.Calls, c.want)
		}
		if out.String() != "nginx: ok\n" {
			t.Errorf("%s: printed %q", c.name, out.String())
		}
		if strings.Join(g.steps, " ") != "admit limits record" || len(g.records) != 1 || strings.Join(g.records[0], " ") != c.name {
			t.Errorf("%s: steps %q, logged %q", c.name, g.steps, g.records)
		}
	}
}

// TestNginxFailure: a program that fails comes back as the command's error,
// after what it printed.
func TestNginxFailure(t *testing.T) {
	failed := &program.Error{Path: "/usr/sbin/nginx", How: "exit status 1"}
	for _, name := range []string{"nginx-test", "nginx-reload"} {
		r := &programtest.Runner{Output: []byte("nginx: [emerg] unknown directive\n"), Err: failed}
		var out strings.Builder
		if err := Run(Commands, []string{name}, Env{Stdout: &out, Programs: r}, &gate{}); err != failed {
			t.Errorf("%s: got %v, want the program's error", name, err)
		}
		if out.String() != "nginx: [emerg] unknown directive\n" {
			t.Errorf("%s: printed %q", name, out.String())
		}
	}
}

// TestNginxRefused: a refused caller runs no program.
func TestNginxRefused(t *testing.T) {
	for _, name := range []string{"nginx-test", "nginx-reload"} {
		r := &programtest.Runner{}
		if err := Run(Commands, []string{name}, Env{Stdout: io.Discard, Programs: r}, &gate{refuse: &Refusal{Reason: "refused"}}); !IsRefused(err) {
			t.Errorf("%s: got %v, want the refusal", name, err)
		}
		if len(r.Calls) != 0 {
			t.Errorf("%s: ran %+v", name, r.Calls)
		}
	}
}

// TestSiteCommandArguments: the site user commands take a site user's name,
// and site-user-create a domain after it.
func TestSiteCommandArguments(t *testing.T) {
	for _, args := range [][]string{
		{"site-user-create", "shop_example"},
		{"site-user-create", "shop_example", "Shop.Example"},
		{"site-user-create", "root", "shop.example"},
		{"site-user-create", "shop_example", "shop.example", "x"},
		{"run-as"},
		{"run-as", "www-data"},
		{"run-as", "shop_example", "id"},
		{"releases-own", "shopexample"},
		{"releases-own", "shop_example", "x"},
	} {
		r := &programtest.Runner{}
		g := &gate{}
		if err := Run(Commands, args, Env{Stdout: io.Discard, Programs: r}, g); !IsUsage(err) {
			t.Errorf("%q: got %v, want a usage error", args, err)
		}
		if len(r.Calls) != 0 || len(g.records) != 0 {
			t.Errorf("%q: ran %+v, logged %q", args, r.Calls, g.records)
		}
	}
}

// TestSiteCommandsRefused: a refused caller runs no site user command.
func TestSiteCommandsRefused(t *testing.T) {
	for _, args := range [][]string{
		{"site-user-create", "shop_example", "shop.example"},
		{"run-as", "shop_example"},
		{"releases-own", "shop_example"},
	} {
		r := &programtest.Runner{}
		if err := Run(Commands, args, Env{Stdout: io.Discard, Programs: r}, &gate{refuse: &Refusal{Reason: "refused"}}); !IsRefused(err) {
			t.Errorf("%q: got %v, want the refusal", args, err)
		}
		if len(r.Calls) != 0 {
			t.Errorf("%q: ran %+v", args, r.Calls)
		}
	}
}

// TestDeployUserFromTheGate: a command gets the deploy user once the gate
// let the call in; an open command gets none.
func TestDeployUserFromTheGate(t *testing.T) {
	var got []string
	note := func(env Env, _ []string) error { got = append(got, env.DeployUser); return nil }
	cmds := []Command{
		{Name: "server-test", Summary: "A test command.", Run: note},
		{Name: "open-test", Summary: "An open test command.", Open: true, Run: note},
	}
	for _, name := range []string{"server-test", "open-test"} {
		if err := Run(cmds, []string{name}, Env{Stdout: io.Discard}, &gate{}); err != nil {
			t.Fatal(err)
		}
	}
	if len(got) != 2 || got[0] != "deploy" || got[1] != "" {
		t.Fatalf("deploy users %q", got)
	}
}
