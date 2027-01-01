package cli

import (
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/eeploi/eehelper/internal/argtype"
	"github.com/eeploi/eehelper/internal/buildinfo"
)

// gate stands in for the real checks: it notes what Run asks of it.
type gate struct {
	refuse  error
	steps   []string
	records [][]string
}

func (g *gate) Admit() error {
	g.steps = append(g.steps, "admit")
	return g.refuse
}

func (g *gate) Record(command string, args []string) {
	g.steps = append(g.steps, "record")
	g.records = append(g.records, append([]string{command}, args...))
}

func TestVersion(t *testing.T) {
	v, c := buildinfo.Version, buildinfo.Commit
	t.Cleanup(func() { buildinfo.Version, buildinfo.Commit = v, c })
	buildinfo.Version, buildinfo.Commit = "1.2.3", "0123456789abcdef0123456789abcdef01234567"
	var out strings.Builder
	if err := Run(Commands, []string{"version"}, &out, &gate{}); err != nil {
		t.Fatal(err)
	}
	want := "version 1.2.3\ncommit 0123456789abcdef0123456789abcdef01234567\ngo " + buildinfo.GoVersion() + "\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	var out strings.Builder
	if err := Run(Commands, []string{"--help"}, &out, &gate{}); err != nil {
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
	Run:     func(io.Writer, []string) error { return nil },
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
		err := Run(testCommands, args, io.Discard, g)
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
		if err := Run(testCommands, []string{"site-test", arg}, io.Discard, &gate{}); err != nil {
			t.Errorf("%q: %v", arg, err)
		}
	}
}

func TestCommandErrorComesBack(t *testing.T) {
	failed := errors.New("failed")
	cmds := []Command{{Name: "fail", Summary: "Fails.", Run: func(io.Writer, []string) error { return failed }}}
	if err := Run(cmds, []string{"fail"}, io.Discard, &gate{}); err != failed || IsUsage(err) {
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
		Run: func(io.Writer, []string) error {
			g.steps = append(g.steps, "run")
			return nil
		},
	}}
	if err := Run(cmds, []string{"site-test", "shop_example"}, io.Discard, g); err != nil {
		t.Fatal(err)
	}
	if strings.Join(g.steps, " ") != "admit record run" {
		t.Errorf("steps %q", g.steps)
	}
	if len(g.records) != 1 || strings.Join(g.records[0], " ") != "site-test shop_example" {
		t.Errorf("logged %q", g.records)
	}
}

// TestRefusalComesFirst: a refused caller gets the refusal, whatever the
// call, and nothing runs or is logged.
func TestRefusalComesFirst(t *testing.T) {
	refused := &Refusal{"refused"}
	ran := false
	cmds := []Command{{
		Name:    "site-test",
		Args:    []Arg{{Name: "user", Type: argtype.SiteUser}},
		Summary: "A test command.",
		Run:     func(io.Writer, []string) error { ran = true; return nil },
	}}
	for _, args := range [][]string{nil, {"unknown"}, {"site-test"}, {"site-test", "BAD"}, {"site-test", "shop_example"}} {
		g := &gate{refuse: refused}
		if err := Run(cmds, args, io.Discard, g); err != refused || !IsRefused(err) || IsUsage(err) {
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
		g := &gate{refuse: &Refusal{"refused"}}
		err := Run(Commands, args, io.Discard, g)
		if len(args) == 1 && err != nil || len(args) == 2 && !IsUsage(err) {
			t.Errorf("%q: got %v", args, err)
		}
		if len(g.steps) != 0 {
			t.Errorf("%q: the gate saw %q", args, g.steps)
		}
	}
}
