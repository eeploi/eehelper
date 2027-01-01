package accounts

import (
	"strconv"
	"strings"
	"testing"
)

// FuzzParsePasswd: no input panics, and every user taken has its own line,
// with the same name and ids, and no name twice.
func FuzzParsePasswd(f *testing.F) {
	f.Add([]byte(passwd))
	f.Add([]byte("a:x:1:1::/h:/s\na:x:2:2::/h:/s\n"))
	f.Add([]byte("a:x:01:1::/h:/s\n"))
	f.Add([]byte(" a:x:1:1::/h:/s\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		users, err := ParsePasswd(data)
		if err != nil {
			return
		}
		check(t, data, 7, len(users), func(i int) (string, []string) {
			u := users[i]
			return u.Name, []string{strconv.Itoa(int(u.UID)), strconv.Itoa(int(u.GID))}
		}, 2, 3)
	})
}

// FuzzParseGroup: as FuzzParsePasswd, for groups.
func FuzzParseGroup(f *testing.F) {
	f.Add([]byte(group))
	f.Add([]byte("a:x:1:b,c\n"))
	f.Add([]byte("a:x:1\n"))
	f.Add([]byte("a:x:1:b, c\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		groups, err := ParseGroup(data)
		if err != nil {
			return
		}
		for _, g := range groups {
			for _, m := range g.Members {
				if m == "" || strings.ContainsAny(m, " \t\r\v\f,:\n") {
					t.Fatalf("took %q with the member %q", data, m)
				}
			}
		}
		check(t, data, 4, len(groups), func(i int) (string, []string) {
			g := groups[i]
			return g.Name, []string{strconv.Itoa(int(g.GID))}
		}, 2)
	})
}

// check holds the entries taken to the lines of data: one entry per line that
// isn't empty or a comment, in order, each with fields fields, its name first
// and its ids, at the given fields, as written.
func check(t *testing.T, data []byte, fields, n int, entry func(int) (string, []string), at ...int) {
	t.Helper()
	i := 0
	names := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		if i == n {
			t.Fatalf("took %q: more lines than entries", data)
		}
		f := strings.Split(line, ":")
		name, ids := entry(i)
		if len(f) != fields || f[0] != name || name == "" || names[name] {
			t.Fatalf("took %q: line %q for %q", data, line, name)
		}
		names[name] = true
		for j, k := range at {
			if f[k] != ids[j] {
				t.Fatalf("took %q: field %q read as %s", data, f[k], ids[j])
			}
		}
		i++
	}
	if i != n {
		t.Fatalf("took %q: %d entries, %d lines", data, n, i)
	}
}
