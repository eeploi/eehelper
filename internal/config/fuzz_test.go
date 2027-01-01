package config

import (
	"bytes"
	"testing"

	"github.com/eeploi/eehelper/internal/argtype"
)

// FuzzParse: no input panics, and a config that is taken has a valid deploy
// user that isn't root, named in exactly one line of the text.
func FuzzParse(f *testing.F) {
	f.Add([]byte("DEPLOY_USER=deploy\n"))
	f.Add([]byte("# comment\n\nDEPLOY_USER=a-b"))
	f.Add([]byte("DEPLOY_USER=deploy\nDEPLOY_USER=deploy\n"))
	f.Add([]byte("DEPLOY_USER=root\n"))
	f.Add([]byte("DEPLOY_USER=deploy\r\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		c, err := Parse(data)
		if err != nil {
			return
		}
		if len(data) > MaxSize || !argtype.UserName.Valid(c.DeployUser) || c.DeployUser == "root" {
			t.Fatalf("took %q, deploy user %q", data, c.DeployUser)
		}
		n := 0
		for _, line := range bytes.Split(data, []byte("\n")) {
			if len(line) > 0 && line[0] != '#' {
				if string(line) != "DEPLOY_USER="+c.DeployUser {
					t.Fatalf("took %q with the line %q", data, line)
				}
				n++
			}
		}
		if n != 1 {
			t.Fatalf("took %q with %d lines that set something", data, n)
		}
	})
}
