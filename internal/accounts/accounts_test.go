package accounts

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

const passwd = `root:x:0:0:root:/root:/bin/bash
# a comment
www-data:x:33:33:www-data:/var/www:/usr/sbin/nologin

shop_example:x:1001:1001::/srv/sites/shop_example:/usr/sbin/nologin
`

const group = `root:x:0:
sudo:x:27:deploy,admin_x
shop_example:x:1001:
`

func TestParsePasswd(t *testing.T) {
	users, err := ParsePasswd([]byte(passwd))
	if err != nil {
		t.Fatal(err)
	}
	want := []User{
		{"root", 0, 0, "/root"},
		{"www-data", 33, 33, "/var/www"},
		{"shop_example", 1001, 1001, "/srv/sites/shop_example"},
	}
	if !reflect.DeepEqual(users, want) {
		t.Fatalf("got %+v", users)
	}
}

func TestParseGroup(t *testing.T) {
	groups, err := ParseGroup([]byte(group))
	if err != nil {
		t.Fatal(err)
	}
	want := []GroupEntry{
		{"root", 0, nil},
		{"sudo", 27, []string{"deploy", "admin_x"}},
		{"shop_example", 1001, nil},
	}
	if !reflect.DeepEqual(groups, want) {
		t.Fatalf("got %+v", groups)
	}
}

func TestPasswdRefused(t *testing.T) {
	for name, line := range map[string]string{
		"six fields":       "a:x:1:1::/home/a",
		"eight fields":     "a:x:1:1::/home/a:/bin/sh:x",
		"no name":          ":x:1:1::/home/a:/bin/sh",
		"leading space":    " a:x:1:1::/home/a:/bin/sh",
		"uid not a number": "a:x:one:1::/home/a:/bin/sh",
		"gid empty":        "a:x:1:::/home/a:/bin/sh",
		"uid negative":     "a:x:-1:1::/home/a:/bin/sh",
		"uid with a plus":  "a:x:+1:1::/home/a:/bin/sh",
		"uid too large":    "a:x:4294967296:1::/home/a:/bin/sh",
		"uid -1":           "a:x:4294967295:1::/home/a:/bin/sh",
		"leading zero":     "a:x:01:1::/home/a:/bin/sh",
		"carriage return":  "a:x:1:1\r::/home/a:/bin/sh",
		"a name twice":     "root:x:1000:1000::/home/r:/bin/sh",
		"nis":              "+::::::",
	} {
		if _, err := ParsePasswd([]byte(passwd + line + "\n")); err == nil {
			t.Errorf("%s: took %q", name, line)
		}
	}
}

func TestGroupRefused(t *testing.T) {
	for name, line := range map[string]string{
		"three fields":            "a:x:1",
		"five fields":             "a:x:1::",
		"no name":                 ":x:1:",
		"gid not a number":        "a:x:x:",
		"a member after a space":  "admins:x:1100:deploy, shop_example",
		"a member with a tab":     "admins:x:1100:deploy,\tshop_example",
		"a member before a space": "admins:x:1100:shop_example ,deploy",
		"an empty member":         "admins:x:1100:deploy,,shop_example",
		"a trailing comma":        "admins:x:1100:deploy,",
		"a name twice":            "sudo:x:1000:",
	} {
		if _, err := ParseGroup([]byte(group + line + "\n")); err == nil {
			t.Errorf("%s: took %q", name, line)
		}
	}
}

func TestTooLarge(t *testing.T) {
	big := []byte(strings.Repeat("#", MaxSize+1))
	if _, err := ParsePasswd(big); err == nil {
		t.Error("passwd over the cap")
	}
	if _, err := ParseGroup(big); err == nil {
		t.Error("group over the cap")
	}
}

func TestLoad(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "etc")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{Passwd: passwd, Group: group} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, err := Load(dir, os.Geteuid())
	if err != nil {
		t.Fatal(err)
	}
	if u, ok := a.User("shop_example"); !ok || u.UID != 1001 {
		t.Errorf("user %+v, %v", u, ok)
	}
	if g, ok := a.Group("sudo"); !ok || g.GID != 27 {
		t.Errorf("group %+v, %v", g, ok)
	}
	if _, ok := a.User("nobody"); ok {
		t.Error("found a user that isn't there")
	}
	// An untrusted file is refused.
	if err := os.Chmod(filepath.Join(dir, Group), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir, os.Geteuid()); err == nil {
		t.Error("read a group file others can write")
	}
}

// TestRealFiles: this machine's own passwd and group read, on Linux.
func TestRealFiles(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux only")
	}
	a, err := Load(Dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if u, ok := a.User("root"); !ok || u.UID != 0 {
		t.Fatalf("root: %+v, %v", u, ok)
	}
}
