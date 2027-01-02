package worker

import (
	"strings"
	"testing"

	"github.com/eeploi/eehelper/internal/refusal"
)

// FuzzCommand: whatever comes in on stdin, it is refused, or the program
// holds it as its one command line, and every other line is the golden
// file's. Supervisor would read that line as the whole command: no line
// break, no %, no comment and nothing it strips but spaces at the ends.
func FuzzCommand(f *testing.F) {
	want := strings.Split(golden(f), "\n")
	f.Add([]byte(command + "\n"))
	f.Add([]byte("php a\nuser=root"))
	f.Add([]byte("php a\rdirectory=/"))
	f.Add([]byte("php %(ENV_HOME)s"))
	f.Add([]byte("php a ;user=root"))
	f.Add([]byte("php @USER@ @LOG@"))
	f.Add([]byte("\xff\xfe"))
	f.Fuzz(func(t *testing.T, data []byte) {
		cmd, err := checkCommand(data)
		if err != nil {
			if !refusal.Is(err) {
				t.Fatalf("%q: %v, not a refusal", data, err)
			}
			return
		}
		if cmd != strings.TrimSuffix(string(data), "\n") || strings.Trim(cmd, " ") == "" || len(cmd) > MaxCommand {
			t.Fatalf("%q: took %q", data, cmd)
		}
		for i := 0; i < len(cmd); i++ {
			if c := cmd[i]; c < ' ' || c > '~' || c == '%' {
				t.Fatalf("%q: took byte %q", data, c)
			}
		}
		if strings.Contains(cmd, " ;") || strings.Contains(cmd, " #") {
			t.Fatalf("%q: took a comment", data)
		}
		got := strings.Split(string(Text("shop_example", "queue", dir, "2", cmd)), "\n")
		if len(got) != len(want) {
			t.Fatalf("%q: %d lines, not %d", data, len(got), len(want))
		}
		for i := range want {
			exp := want[i]
			if strings.HasPrefix(exp, "command=") {
				exp = "command=" + cmd
			}
			if got[i] != exp {
				t.Fatalf("%q: line %d is %q, not %q", data, i+1, got[i], exp)
			}
		}
	})
}
