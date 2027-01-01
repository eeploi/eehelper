package cli

import (
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/eeploi/eehelper/internal/buildinfo"
)

func TestVersion(t *testing.T) {
	v, c := buildinfo.Version, buildinfo.Commit
	t.Cleanup(func() { buildinfo.Version, buildinfo.Commit = v, c })
	buildinfo.Version, buildinfo.Commit = "1.2.3", "0123456789abcdef0123456789abcdef01234567"
	var out strings.Builder
	if err := Run(Commands, []string{"version"}, &out); err != nil {
		t.Fatal(err)
	}
	want := "version 1.2.3\ncommit 0123456789abcdef0123456789abcdef01234567\ngo " + buildinfo.GoVersion() + "\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	var out strings.Builder
	if err := Run(Commands, []string{"--help"}, &out); err != nil {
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

// The real list: names, summaries and patterns follow the rules.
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
			p := a.Pattern.String()
			if !name.MatchString(a.Name) || !strings.HasPrefix(p, "^(?:") || !strings.HasSuffix(p, ")$") {
				t.Errorf("%s <%s>: not a name, or a pattern not made with Pattern", c.Name, a.Name)
			}
		}
	}
}

// TestPatternRefusesStrayParen: an expr that closes the anchored group early
// would match anything after its "|".
func TestPatternRefusesStrayParen(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("Pattern took an expr with a stray )")
		}
	}()
	Pattern(`[a-z]+)|(?:.*`)
}

// A test list with one argument, to check how arguments are checked.
var testCommands = []Command{{
	Name:    "site-test",
	Args:    []Arg{{Name: "user", Pattern: Pattern(`[a-z][a-z0-9_]*`)}},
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
		err := Run(testCommands, args, io.Discard)
		if !IsUsage(err) {
			t.Errorf("%q: got %v, want a usage error", args, err)
		}
	}
}

func TestGoodArgument(t *testing.T) {
	for _, arg := range []string{"a", "site_1", "a" + strings.Repeat("b", MaxArgLen-1)} {
		if err := Run(testCommands, []string{"site-test", arg}, io.Discard); err != nil {
			t.Errorf("%q: %v", arg, err)
		}
	}
}

func TestCommandErrorComesBack(t *testing.T) {
	failed := errors.New("failed")
	cmds := []Command{{Name: "fail", Summary: "Fails.", Run: func(io.Writer, []string) error { return failed }}}
	if err := Run(cmds, []string{"fail"}, io.Discard); err != failed || IsUsage(err) {
		t.Fatalf("got %v, want the command's own error", err)
	}
}
