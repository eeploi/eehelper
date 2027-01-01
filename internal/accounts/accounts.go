// Package accounts reads the system's users and groups from /etc/passwd and
// /etc/group, parsed, never through a program.
package accounts

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/eeploi/eehelper/internal/trust"
)

const (
	// Dir holds the files, and Passwd and Group are their names.
	Dir    = "/etc"
	Passwd = "passwd"
	Group  = "group"
	// MaxSize caps each file.
	MaxSize = 1 << 20
)

// User is one line of /etc/passwd.
type User struct {
	Name     string
	UID, GID uint32
	Home     string
}

// GroupEntry is one line of /etc/group.
type GroupEntry struct {
	Name    string
	GID     uint32
	Members []string
}

// Accounts is what the two files hold.
type Accounts struct {
	Users  []User
	Groups []GroupEntry
}

// Load reads both files in the folder dir, through trust: owner is who must
// own the folder and the files (D-13).
func Load(dir string, owner int) (Accounts, error) {
	d, err := trust.Open(dir, owner)
	if err != nil {
		return Accounts{}, err
	}
	defer d.Close()
	var a Accounts
	data, err := d.ReadFile(Passwd, MaxSize)
	if err == nil {
		a.Users, err = ParsePasswd(data)
	}
	if err != nil {
		return Accounts{}, fmt.Errorf("%s/%s: %w", dir, Passwd, err)
	}
	data, err = d.ReadFile(Group, MaxSize)
	if err == nil {
		a.Groups, err = ParseGroup(data)
	}
	if err != nil {
		return Accounts{}, fmt.Errorf("%s/%s: %w", dir, Group, err)
	}
	return a, nil
}

// User finds the user name.
func (a Accounts) User(name string) (User, bool) {
	for _, u := range a.Users {
		if u.Name == name {
			return u, true
		}
	}
	return User{}, false
}

// Group finds the group name.
func (a Accounts) Group(name string) (GroupEntry, bool) {
	for _, g := range a.Groups {
		if g.Name == name {
			return g, true
		}
	}
	return GroupEntry{}, false
}

// ParsePasswd reads /etc/passwd: name:password:uid:gid:gecos:home:shell.
//
// D-22: strict. Empty lines and lines that start with # are skipped. Any
// other line must have its seven fields, a name and numeric ids. A name
// twice is refused: which line counts would be the system's guess.
func ParsePasswd(data []byte) ([]User, error) {
	var users []User
	seen := map[string]bool{}
	err := lines(data, 7, func(no int, f []string) error {
		uid, err1 := id(f[2])
		gid, err2 := id(f[3])
		if err := errors.Join(err1, err2); err != nil {
			return fmt.Errorf("line %d: %w", no, err)
		}
		if seen[f[0]] {
			return fmt.Errorf("line %d: user %s again", no, f[0])
		}
		seen[f[0]] = true
		users = append(users, User{Name: f[0], UID: uid, GID: gid, Home: f[5]})
		return nil
	})
	return users, err
}

// ParseGroup reads /etc/group: name:password:gid:member,member.
//
// D-22: strict, as ParsePasswd. Each member is a name with no space.
func ParseGroup(data []byte) ([]GroupEntry, error) {
	var groups []GroupEntry
	seen := map[string]bool{}
	err := lines(data, 4, func(no int, f []string) error {
		gid, err := id(f[2])
		if err != nil {
			return fmt.Errorf("line %d: %w", no, err)
		}
		if seen[f[0]] {
			return fmt.Errorf("line %d: group %s again", no, f[0])
		}
		seen[f[0]] = true
		var members []string
		if f[3] != "" {
			members = strings.Split(f[3], ",")
		}
		// D-22: glibc skips space before a member. A member with space
		// in it, or an empty one, is refused, so a member is never missed.
		for _, m := range members {
			if m == "" || strings.ContainsFunc(m, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
				return fmt.Errorf("line %d: member %q is not a name", no, m)
			}
		}
		groups = append(groups, GroupEntry{Name: f[0], GID: gid, Members: members})
		return nil
	})
	return groups, err
}

// lines calls each with the fields of every line that isn't empty or a
// comment. A line with leading space, no name or another number of fields is
// refused.
func lines(data []byte, fields int, each func(no int, f []string) error) error {
	if len(data) > MaxSize {
		return fmt.Errorf("larger than %d bytes", MaxSize)
	}
	for i, line := range strings.Split(string(data), "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.Split(line, ":")
		if len(f) != fields || f[0] == "" || strings.TrimLeft(f[0], " \t\r\v\f") != f[0] {
			return fmt.Errorf("line %d is not %d fields with a name", i+1, fields)
		}
		if err := each(i+1, f); err != nil {
			return err
		}
	}
	return nil
}

// id reads a user or group id: decimal digits only, at most 2^32-2.
// 4294967295 is (uid_t)-1, which means "no change" to the kernel.
func id(s string) (uint32, error) {
	if s == "" || strings.TrimLeft(s, "0123456789") != "" || len(s) > 1 && s[0] == '0' {
		return 0, fmt.Errorf("id %q is not a number", s)
	}
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil || n == 1<<32-1 {
		return 0, fmt.Errorf("id %q is out of range", s)
	}
	return uint32(n), nil
}
