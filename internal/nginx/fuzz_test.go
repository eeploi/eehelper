package nginx

import (
	"regexp"
	"strings"
	"testing"
)

var name = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// FuzzParseUser: no input panics. What is taken is two names, neither root.
// Without a line that starts with user, it is www-data. With one, that line
// names the user, and the group when it has one.
func FuzzParseUser(f *testing.F) {
	f.Add([]byte("user web;\n"))
	f.Add([]byte("user web grp; # x\n"))
	f.Add([]byte("user root;\n"))
	f.Add([]byte("user a;\nuser b;\n"))
	f.Add([]byte("events {}\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		user, group, err := ParseUser(data)
		if err != nil {
			return
		}
		if !name.MatchString(user) || !name.MatchString(group) || user == "root" || group == "root" {
			t.Fatalf("took %q: %q %q", data, user, group)
		}
		var lines []string
		for _, line := range strings.Split(string(data), "\n") {
			if userStart.MatchString(line) {
				lines = append(lines, line)
			}
		}
		switch len(lines) {
		case 0:
			if user != "www-data" || group != "www-data" {
				t.Fatalf("took %q: %q %q without a user line", data, user, group)
			}
		case 1:
			fields := strings.Fields(strings.SplitN(strings.SplitN(lines[0], ";", 2)[0], "#", 2)[0])
			if fields[1] != user || len(fields) == 3 && fields[2] != group || len(fields) == 2 && group != user {
				t.Fatalf("took %q: %q %q from %q", data, user, group, lines[0])
			}
		default:
			t.Fatalf("took %q with %d user lines", data, len(lines))
		}
	})
}
