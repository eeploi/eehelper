package sites

import (
	"strings"
	"testing"

	"github.com/eeploi/eehelper/internal/argtype"
)

// FuzzParse: no input panics. A file taken has a valid domain and the user's
// home, and every line that isn't skipped sets one of them, each once.
func FuzzParse(f *testing.F) {
	f.Add([]byte(good))
	f.Add([]byte("DOMAIN=a.b\nHOME=/srv/sites/shop_example\nDOMAIN=a.b\n"))
	f.Add([]byte("DOMAIN=a.b\nHOME=/srv/sites/shop_other\n"))
	f.Add([]byte("HOME=/srv/sites/shop_example\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := Parse("shop_example", data)
		if err != nil {
			return
		}
		if len(data) > MaxSize || !argtype.Domain.Valid(s.Domain) || s.Home != "/srv/sites/shop_example" {
			t.Fatalf("took %q: %+v", data, s)
		}
		var set []string
		for _, line := range strings.Split(string(data), "\n") {
			if line == "" || line[0] == '#' {
				continue
			}
			if line != "DOMAIN="+s.Domain && line != "HOME="+s.Home {
				t.Fatalf("took %q with the line %q", data, line)
			}
			set = append(set, line)
		}
		if len(set) != 2 || set[0] == set[1] {
			t.Fatalf("took %q with the lines %q", data, set)
		}
	})
}
