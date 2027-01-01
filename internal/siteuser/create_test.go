package siteuser

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eeploi/eehelper/internal/accounts"
	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/sites"
	"github.com/eeploi/eehelper/internal/trust"
)

var (
	wantUseradd = program.Program{Path: "/usr/sbin/useradd", Args: []string{
		"--home-dir", "/srv/sites/shop_example", "--create-home", "--user-group", "--shell", "/usr/sbin/nologin", "shop_example"}}
	wantSetfacl = program.Program{Path: "/usr/bin/setfacl", Args: []string{"-m", "u:www-data:x", "/srv/sites/shop_example"}}
)

// useradd makes the runner act as useradd and setfacl would, for the
// accounts and the home.
func (s *server) useradd() {
	s.runner.Func = func(p program.Program) ([]byte, error) {
		if p.Path == "/usr/sbin/useradd" {
			s.addUser(p.Args[len(p.Args)-1])
		}
		return nil, nil
	}
}

func TestCreate(t *testing.T) {
	s := newServer(t)
	s.useradd()
	if err := Create(s.env(), "shop_example", "shop.example"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.runner.Calls, []program.Program{wantUseradd, wantSetfacl}) {
		t.Errorf("ran %+v", s.runner.Calls)
	}
	data, err := os.ReadFile(filepath.Join(s.listDir(), "shop_example"))
	if err != nil || !strings.HasSuffix(string(data), "\nDOMAIN=shop.example\nHOME=/srv/sites/shop_example\n") {
		t.Errorf("list file %q, %v", data, err)
	}
	for path, mode := range map[string]os.FileMode{
		s.listDir():                              0o755,
		s.homes():                                0o755,
		filepath.Join(s.homes(), "shop_example"): 0o750,
		filepath.Join(s.listDir(), "shop_example"): 0o644,
	} {
		if fi, err := os.Lstat(path); err != nil || fi.Mode().Perm() != mode {
			t.Errorf("%s: %v, %v; want mode %v", path, fi.Mode(), err, mode)
		}
	}
	if want := "created: site user shop_example for shop.example, home /srv/sites/shop_example\n"; s.stdout.String() != want {
		t.Errorf("printed %q", s.stdout.String())
	}
}

// TestCreateTwice: a second call for the same user and domain runs nothing
// and writes nothing.
func TestCreateTwice(t *testing.T) {
	s := newServer(t)
	s.useradd()
	if err := Create(s.env(), "shop_example", "shop.example"); err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(s.listDir(), "shop_example")
	before, err := os.Lstat(list)
	if err != nil {
		t.Fatal(err)
	}
	s.runner.Calls = nil
	s.stdout.Reset()
	if err := Create(s.env(), "shop_example", "shop.example"); err != nil {
		t.Fatal(err)
	}
	if len(s.runner.Calls) != 0 {
		t.Errorf("ran %+v", s.runner.Calls)
	}
	if !unchanged(t, list, before) {
		t.Error("the list file was written again")
	}
	if want := "exists: site user shop_example for shop.example, nothing changed\n"; s.stdout.String() != want {
		t.Errorf("printed %q", s.stdout.String())
	}
}

// TestCreateRefused: each refusal runs nothing and writes no list file.
func TestCreateRefused(t *testing.T) {
	for name, c := range map[string]struct {
		user, domain string
		setup        func(s *server)
	}{
		"a domain listed for another user": {"shop_new", "shop.example", func(s *server) { s.addSite("shop_example", "shop.example") }},
		"a listed user for another domain": {"shop_example", "new.example", func(s *server) { s.addSite("shop_example", "shop.example") }},
		"an unlisted user":                 {"shop_example", "shop.example", func(s *server) { s.addUser("shop_example"); os.Remove(filepath.Join(s.homes(), "shop_example")) }},
		"an unlisted group": {"shop_example", "shop.example", func(s *server) {
			s.appendTo(filepath.Join(s.sys.Etc, accounts.Group), "shop_example:x:1200:\n")
		}},
		"an unlisted home": {"shop_example", "shop.example", func(s *server) { s.mkdir(filepath.Join(s.homes(), "shop_example")) }},
		"an unlisted home that is a link": {"shop_example", "shop.example", func(s *server) {
			s.mkdir(s.homes())
			os.Symlink("/", filepath.Join(s.homes(), "shop_example"))
		}},
		"the deploy user": {"deploy_bot", "new.example", func(s *server) { s.deploy = "deploy_bot" }},
		"nginx's user": {"web_srv", "new.example", func(s *server) {
			s.write(filepath.Join(s.sys.Nginx, "nginx.conf"), "user web_srv web_grp;\n")
		}},
		"nginx's group": {"web_grp", "new.example", func(s *server) {
			s.write(filepath.Join(s.sys.Nginx, "nginx.conf"), "user web_srv web_grp;\n")
		}},
		"nginx as root":          {"shop_example", "shop.example", func(s *server) { s.write(filepath.Join(s.sys.Nginx, "nginx.conf"), "user root;\n") }},
		"nginx's user not there": {"shop_example", "shop.example", func(s *server) { s.write(filepath.Join(s.sys.Nginx, "nginx.conf"), "user web;\n") }},
		"no setfacl":             {"shop_example", "shop.example", func(s *server) { os.Remove(s.sys.Setfacl) }},
		"setfacl a folder":       {"shop_example", "shop.example", func(s *server) { os.Remove(s.sys.Setfacl); s.mkdir(s.sys.Setfacl) }},
		"a site user now in sudo": {"shop_example", "shop.example", func(s *server) {
			s.addSite("shop_example", "shop.example")
			s.appendTo(filepath.Join(s.sys.Etc, accounts.Group), "admins:x:1100:shop_example\n")
		}},
		"another site's bad list file": {"shop_example", "shop.example", func(s *server) {
			s.addSite("blog_example", "blog.example")
			s.appendTo(filepath.Join(s.listDir(), "blog_example"), "X=1\n")
		}},
		"a list folder others can write":     {"shop_example", "shop.example", func(s *server) { s.mkdir(s.listDir()); os.Chmod(s.listDir(), 0o777) }},
		"a folder of homes others can write": {"shop_example", "shop.example", func(s *server) { s.mkdir(s.homes()); os.Chmod(s.homes(), 0o777) }},
		"/srv others can write":              {"shop_example", "shop.example", func(s *server) { os.Chmod(s.sys.Srv, 0o777) }},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			s.useradd()
			c.setup(s)
			var before []string
			if names, err := os.ReadDir(s.listDir()); err == nil {
				for _, n := range names {
					before = append(before, n.Name())
				}
			}
			if err := Create(s.env(), c.user, c.domain); !isRefusal(err) {
				t.Fatalf("got %v, want a refusal", err)
			}
			if len(s.runner.Calls) != 0 {
				t.Errorf("ran %+v", s.runner.Calls)
			}
			var after []string
			if names, err := os.ReadDir(s.listDir()); err == nil {
				for _, n := range names {
					if n.Name() != ".lock" {
						after = append(after, n.Name())
					}
				}
			}
			if strings.Join(after, " ") != strings.Join(before, " ") {
				t.Errorf("list folder holds %q, was %q", after, before)
			}
		})
	}
}

// TestCreateUseraddFails: a failure, not a refusal, and the new list file
// goes again. What useradd printed is shown.
func TestCreateUseraddFails(t *testing.T) {
	s := newServer(t)
	failed := &program.Error{Path: "/usr/sbin/useradd", How: "exit status 9"}
	s.runner.Output, s.runner.Err = []byte("useradd: group exists\n"), failed
	err := Create(s.env(), "shop_example", "shop.example")
	if err == nil || isRefusal(err) || !errors.Is(err, failed) {
		t.Fatalf("got %v, want useradd's failure", err)
	}
	if exists(filepath.Join(s.listDir(), "shop_example")) {
		t.Error("the list file stays")
	}
	if s.stdout.String() != "useradd: group exists\n" {
		t.Errorf("printed %q", s.stdout.String())
	}
	if !reflect.DeepEqual(s.runner.Calls, []program.Program{wantUseradd}) {
		t.Errorf("ran %+v", s.runner.Calls)
	}
}

// TestCreateHalfMade: a listed user without its account gets it, and its
// list file stays as it was, also when useradd fails.
func TestCreateHalfMade(t *testing.T) {
	for _, fail := range []bool{false, true} {
		s := newServer(t)
		s.list("shop_example", "shop.example")
		list := filepath.Join(s.listDir(), "shop_example")
		before, err := os.Lstat(list)
		if err != nil {
			t.Fatal(err)
		}
		if fail {
			s.runner.Err = &program.Error{Path: "/usr/sbin/useradd", How: "exit status 1"}
		} else {
			s.useradd()
		}
		err = Create(s.env(), "shop_example", "shop.example")
		if (err != nil) != fail || isRefusal(err) {
			t.Errorf("useradd fails %v: got %v", fail, err)
		}
		if !unchanged(t, list, before) {
			t.Errorf("useradd fails %v: the list file changed", fail)
		}
		if len(s.runner.Calls) == 0 || !reflect.DeepEqual(s.runner.Calls[0], wantUseradd) {
			t.Errorf("useradd fails %v: ran %+v", fail, s.runner.Calls)
		}
	}
}

// TestCreateChecksWhatUseraddMade: an account that isn't a site user's
// after useradd is a failure, and the home stays as useradd made it.
func TestCreateChecksWhatUseraddMade(t *testing.T) {
	s := newServer(t)
	s.runner.Func = func(p program.Program) ([]byte, error) {
		s.appendTo(filepath.Join(s.sys.Etc, accounts.Passwd), "shop_example:x:999:999::/srv/sites/shop_example:/usr/sbin/nologin\n")
		s.appendTo(filepath.Join(s.sys.Etc, accounts.Group), "shop_example:x:999:\n")
		return nil, nil
	}
	if err := Create(s.env(), "shop_example", "shop.example"); err == nil || isRefusal(err) {
		t.Fatalf("got %v, want a failure", err)
	}
	if len(s.runner.Calls) != 1 {
		t.Errorf("ran %+v", s.runner.Calls)
	}
}

// TestCreateSetfaclFails: a failure after useradd.
func TestCreateSetfaclFails(t *testing.T) {
	s := newServer(t)
	failed := &program.Error{Path: "/usr/bin/setfacl", How: "exit status 1"}
	s.runner.Func = func(p program.Program) ([]byte, error) {
		if p.Path == "/usr/sbin/useradd" {
			s.addUser("shop_example")
			return nil, nil
		}
		return []byte("setfacl: no acl\n"), failed
	}
	if err := Create(s.env(), "shop_example", "shop.example"); err != failed {
		t.Fatalf("got %v, want setfacl's failure", err)
	}
	if s.stdout.String() != "setfacl: no acl\n" {
		t.Errorf("printed %q", s.stdout.String())
	}
}

// TestCreateWaitsForTheLock: while another writer holds the site list, the
// call waits before its domain check, and runs once it is free.
func TestCreateWaitsForTheLock(t *testing.T) {
	s := newServer(t)
	s.useradd()
	s.mkdir(s.listDir())
	cfg, err := trust.Open(s.sys.Config, s.sys.UID)
	if err != nil {
		t.Fatal(err)
	}
	defer cfg.Close()
	list, err := sites.Open(cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	defer list.Close()
	unlock, err := list.Lock()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Create(s.env(), "shop_example", "shop.example") }()
	select {
	case err := <-done:
		unlock()
		t.Fatalf("did not wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	// The other writer lists the domain for its own user.
	if err := list.Write("shop_other", sites.Site{Domain: "shop.example", Home: sites.Home("shop_other")}); err != nil {
		t.Fatal(err)
	}
	unlock()
	select {
	case err := <-done:
		if !isRefusal(err) || !strings.Contains(err.Error(), "listed for site user shop_other") {
			t.Fatalf("got %v, want the domain refused", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waits after the unlock")
	}
}
