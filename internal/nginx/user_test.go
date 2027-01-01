package nginx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseUser(t *testing.T) {
	for _, c := range []struct{ conf, user, group string }{
		{"", "www-data", "www-data"},
		{"worker_processes auto;\n", "www-data", "www-data"},
		{"user web;\n", "web", "web"},
		{"user web web_grp;\n", "web", "web_grp"},
		{"  user\tnginx  nginx ;  # the user\n", "nginx", "nginx"},
		{"user www-data;\r\n", "www-data", "www-data"},
		{"# user root;\nuser web;\n", "web", "web"},
		{"users_x;\nuser web;\n", "web", "web"},
	} {
		user, group, err := ParseUser([]byte(c.conf))
		if err != nil || user != c.user || group != c.group {
			t.Errorf("%q: got %q %q, %v; want %q %q", c.conf, user, group, err, c.user, c.group)
		}
	}
}

func TestParseUserRefused(t *testing.T) {
	for _, conf := range []string{
		"user root;\n",
		"user www-data root;\n",
		"user root www-data;\n",
		"user web;\nuser web;\n",
		"user web;\n  user other;\n",
		"user\n  web;\n",
		"user;\n",
		"user web\n",
		"user web; worker_processes 1;\n",
		"user Web;\n",
		"user web grp extra;\n",
		"user $web;\n",
		strings.Repeat("#", MaxConf+1),
	} {
		if user, group, err := ParseUser([]byte(conf)); err == nil {
			t.Errorf("%q: took %q %q", conf, user, group)
		}
	}
}

func TestUserReadsTrustedConf(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nginx")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(dir, Conf)
	if err := os.WriteFile(conf, []byte("user web;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if user, group, err := User(dir, os.Geteuid()); err != nil || user != "web" || group != "web" {
		t.Fatalf("got %q %q, %v", user, group, err)
	}
	if err := os.Chmod(conf, 0o666); err != nil {
		t.Fatal(err)
	}
	if _, _, err := User(dir, os.Geteuid()); err == nil {
		t.Fatal("read an nginx.conf others can write")
	}
}
