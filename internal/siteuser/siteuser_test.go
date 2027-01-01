package siteuser

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/eeploi/eehelper/internal/accounts"
	"github.com/eeploi/eehelper/internal/program/programtest"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/sites"
)

const (
	basePasswd = "root:x:0:0:root:/root:/bin/bash\n" +
		"www-data:x:33:33:www-data:/var/www:/usr/sbin/nologin\n" +
		"deploy:x:1000:1000::/home/deploy:/bin/bash\n"
	baseGroup = "root:x:0:\nsudo:x:27:deploy\nwww-data:x:33:\ndeploy:x:1000:\n"
)

// server is a test system in its own folders, with a test runner and the
// output a command printed.
type server struct {
	t      *testing.T
	sys    System
	runner *programtest.Runner
	stdout strings.Builder
	stderr strings.Builder
	deploy string
	nextID int
}

// newServer makes a system with root's folders, passwd and group, an
// nginx.conf without a user line, setfacl, and hard link protection on. The
// site list and /srv/sites are not there yet.
func newServer(t *testing.T) *server {
	t.Helper()
	base := t.TempDir()
	s := &server{t: t, runner: &programtest.Runner{}, deploy: "deploy", nextID: 1001}
	s.sys = System{
		UID:     os.Geteuid(),
		Config:  filepath.Join(base, "eehelper"),
		Etc:     filepath.Join(base, "etc"),
		Nginx:   filepath.Join(base, "nginx"),
		Srv:     filepath.Join(base, "srv"),
		ProcFS:  filepath.Join(base, "fs"),
		Setfacl: filepath.Join(base, "setfacl"),
	}
	for _, dir := range []string{s.sys.Config, s.sys.Etc, s.sys.Nginx, s.sys.Srv, s.sys.ProcFS} {
		s.mkdir(dir)
	}
	s.write(filepath.Join(s.sys.Etc, accounts.Passwd), basePasswd)
	s.write(filepath.Join(s.sys.Etc, accounts.Group), baseGroup)
	s.write(filepath.Join(s.sys.Nginx, "nginx.conf"), "worker_processes auto;\n")
	s.write(filepath.Join(s.sys.ProcFS, "protected_hardlinks"), "1\n")
	s.write(s.sys.Setfacl, "")
	return s
}

func (s *server) mkdir(path string) {
	s.t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		s.t.Fatal(err)
	}
}

func (s *server) write(path, text string) {
	s.t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		s.t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		s.t.Fatal(err)
	}
}

func (s *server) appendTo(path, text string) {
	s.t.Helper()
	old, err := os.ReadFile(path)
	if err != nil {
		s.t.Fatal(err)
	}
	s.write(path, string(old)+text)
}

// listDir is the site list folder, and homes the folder of homes.
func (s *server) listDir() string { return filepath.Join(s.sys.Config, sites.Folder) }
func (s *server) homes() string   { return filepath.Join(s.sys.Srv, "sites") }

// addUser adds a Linux user like useradd makes one: its own group and its
// home. It returns the id it gave.
func (s *server) addUser(user string) int {
	s.t.Helper()
	id := s.nextID
	s.nextID++
	n := strconv.Itoa(id)
	s.appendTo(filepath.Join(s.sys.Etc, accounts.Passwd), user+":x:"+n+":"+n+"::/srv/sites/"+user+":/usr/sbin/nologin\n")
	s.appendTo(filepath.Join(s.sys.Etc, accounts.Group), user+":x:"+n+":\n")
	s.mkdir(filepath.Join(s.homes(), user))
	return id
}

// list writes user's list file.
func (s *server) list(user, domain string) {
	s.t.Helper()
	s.mkdir(s.listDir())
	s.write(filepath.Join(s.listDir(), user), string(sites.Site{Domain: domain, Home: sites.Home(user)}.Format()))
}

// addSite makes a whole site user: listed, with its account and its home.
func (s *server) addSite(user, domain string) {
	s.t.Helper()
	s.list(user, domain)
	s.addUser(user)
}

func (s *server) env() Env {
	return Env{Stdout: &s.stdout, Stderr: &s.stderr, Programs: s.runner, DeployUser: s.deploy, System: s.sys}
}

func isRefusal(err error) bool {
	var r *refusal.Error
	return errors.As(err, &r)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestCheckName(t *testing.T) {
	s := newServer(t)
	s.write(filepath.Join(s.sys.Nginx, "nginx.conf"), "user web_srv web_grp;\n")
	s.deploy = "deploy_bot"
	for _, user := range []string{"shop_example", "a_", "docker_shop", "www_data"} {
		if _, err := checkName(s.env(), user); err != nil {
			t.Errorf("%s: %v", user, err)
		}
	}
	for _, user := range []string{"deploy_bot", "web_srv", "web_grp", "root", "www-data", "docker", "shopexample", "", "Shop_x", "a-b_c"} {
		if _, err := checkName(s.env(), user); !isRefusal(err) {
			t.Errorf("%s: got %v, want a refusal", user, err)
		}
	}
}

// TestCheckNameNginx: nginx's user from nginx.conf, www-data without a user
// line, and nginx running as root refused.
func TestCheckNameNginx(t *testing.T) {
	s := newServer(t)
	if user, err := checkName(s.env(), "shop_example"); err != nil || user != "www-data" {
		t.Fatalf("got %q, %v", user, err)
	}
	for _, conf := range []string{"user root;\n", "user www-data root;\n", "user a;\nuser b;\n", "user\n"} {
		s.write(filepath.Join(s.sys.Nginx, "nginx.conf"), conf)
		if _, err := checkName(s.env(), "shop_example"); !isRefusal(err) {
			t.Errorf("%q: got %v, want a refusal", conf, err)
		}
	}
	os.Remove(filepath.Join(s.sys.Nginx, "nginx.conf"))
	if _, err := checkName(s.env(), "shop_example"); !isRefusal(err) {
		t.Errorf("no nginx.conf: got %v, want a refusal", err)
	}
}

func TestCheckAccount(t *testing.T) {
	const own = "shop_example:x:1001:1001::/srv/sites/shop_example:/usr/sbin/nologin\n"
	const ownGroup = "shop_example:x:1001:\n"
	for _, c := range []struct {
		name          string
		passwd, group string
		ok            bool
	}{
		{"a site user", own, ownGroup, true},
		{"listed as a member of its own group", own, "shop_example:x:1001:shop_example\n", true},
		{"its group lists nginx's user", own, "shop_example:x:1001:www-data\n", false},
		{"its group lists another site user", own, "shop_example:x:1001:shop_example,shop_other\n", false},
		{"no user", "", ownGroup, false},
		{"a system uid", "shop_example:x:999:1001::/srv/sites/shop_example:/usr/sbin/nologin\n", ownGroup, false},
		{"another home", "shop_example:x:1001:1001::/home/shop_example:/usr/sbin/nologin\n", ownGroup, false},
		{"no group", own, "", false},
		{"a group that is not its own", "shop_example:x:1001:1000::/srv/sites/shop_example:/usr/sbin/nologin\n", ownGroup, false},
		{"in sudo", own, ownGroup + "admins:x:1002:deploy,shop_example\n", false},
		{"a group with its gid", own, ownGroup + "shop_other:x:1001:\n", false},
		{"the deploy user's uid", "shop_example:x:1000:1001::/srv/sites/shop_example:/usr/sbin/nologin\n", ownGroup, false},
		{"another user's uid", own + "shop_other:x:1001:1002::/srv/sites/shop_other:/usr/sbin/nologin\n", ownGroup + "shop_other:x:1002:\n", false},
		{"its group another user's", own + "shop_other:x:1002:1001::/srv/sites/shop_other:/usr/sbin/nologin\n", ownGroup, false},
	} {
		a, err := accounts.Accounts{}, error(nil)
		a.Users, err = accounts.ParsePasswd([]byte(basePasswd + c.passwd))
		if err != nil {
			t.Fatal(err)
		}
		a.Groups, err = accounts.ParseGroup([]byte(baseGroup + c.group))
		if err != nil {
			t.Fatal(err)
		}
		if err := checkAccount(a, "shop_example"); (err == nil) != c.ok {
			t.Errorf("%s: got %v", c.name, err)
		}
	}
}

// TestSiteUserRefused: each check of a site user refuses, and run-as and
// releases-own run nothing.
func TestSiteUserRefused(t *testing.T) {
	for name, setup := range map[string]func(s *server){
		"no site list": func(s *server) {},
		"not listed":   func(s *server) { s.addSite("blog_example", "blog.example"); s.addUser("shop_example") },
		"listed, no user": func(s *server) {
			s.list("shop_example", "shop.example")
		},
		"in sudo": func(s *server) {
			s.addSite("shop_example", "shop.example")
			s.appendTo(filepath.Join(s.sys.Etc, accounts.Group), "admins:x:1100:shop_example\n")
		},
		"a bad list file": func(s *server) {
			s.addSite("shop_example", "shop.example")
			s.appendTo(filepath.Join(s.listDir(), "shop_example"), "X=1\n")
		},
		"a list file others can write": func(s *server) {
			s.addSite("shop_example", "shop.example")
			os.Chmod(filepath.Join(s.listDir(), "shop_example"), 0o666)
		},
		"a list folder others can write": func(s *server) {
			s.addSite("shop_example", "shop.example")
			os.Chmod(s.listDir(), 0o777)
		},
		"a list file that is a link": func(s *server) {
			s.addSite("blog_example", "blog.example")
			s.addUser("shop_example")
			os.Symlink("blog_example", filepath.Join(s.listDir(), "shop_example"))
		},
		"a passwd others can write": func(s *server) {
			s.addSite("shop_example", "shop.example")
			os.Chmod(filepath.Join(s.sys.Etc, accounts.Passwd), 0o666)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			setup(s)
			if _, err := siteUser(s.env(), "shop_example"); !isRefusal(err) {
				t.Fatalf("got %v, want a refusal", err)
			}
			if err := RunAs(s.env(), "shop_example"); !isRefusal(err) {
				t.Errorf("run-as: got %v, want a refusal", err)
			}
			if err := ReleasesOwn(s.env(), "shop_example"); !isRefusal(err) {
				t.Errorf("releases-own: got %v, want a refusal", err)
			}
			if len(s.runner.Calls) != 0 {
				t.Errorf("ran %+v", s.runner.Calls)
			}
		})
	}
}

func TestSiteUser(t *testing.T) {
	s := newServer(t)
	s.addSite("shop_example", "shop.example")
	site, err := siteUser(s.env(), "shop_example")
	if err != nil || site.Domain != "shop.example" {
		t.Fatalf("got %+v, %v", site, err)
	}
}

// unchanged reports whether path is still the file info describes: the same
// file, not one written anew.
func unchanged(t *testing.T, path string, info fs.FileInfo) bool {
	t.Helper()
	now, err := os.Lstat(path)
	return err == nil && os.SameFile(now, info)
}
