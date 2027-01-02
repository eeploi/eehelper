package pool

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/eeploi/eehelper/internal/accounts"
	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/nginx"
	"github.com/eeploi/eehelper/internal/php"
	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/program/programtest"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/sites"
	"github.com/eeploi/eehelper/internal/vhost"
)

const (
	passwd = "root:x:0:0:root:/root:/bin/bash\n" +
		"nginx:x:101:101:nginx:/nonexistent:/usr/sbin/nologin\n" +
		"deploy:x:1000:1000::/home/deploy:/bin/bash\n" +
		"shop_example:x:1001:1001::/srv/sites/shop_example:/usr/sbin/nologin\n" +
		"blog_example:x:1002:1002::/srv/sites/blog_example:/usr/sbin/nologin\n"
	group = "root:x:0:\nnginx:x:101:\ndeploy:x:1000:\nshop_example:x:1001:\nblog_example:x:1002:\n"
	// stock is the stock pool, which php-pool-write never touches.
	stock = "[www]\nuser = www-data\n"
)

// server is a test system in its own folders: two site users, shop_example
// for shop.example and blog_example for blog.example, nginx running as
// nginx, and PHP-FPM 8.4 with only its stock pool.
type server struct {
	t              *testing.T
	sys            cmdenv.System
	stdout, stderr strings.Builder
	runner         programtest.Runner
}

func newServer(t *testing.T) *server {
	t.Helper()
	base := t.TempDir()
	s := &server{t: t}
	s.sys = cmdenv.System{
		UID:    os.Geteuid(),
		Config: filepath.Join(base, "eehelper"),
		Etc:    filepath.Join(base, "etc"),
		Nginx:  filepath.Join(base, "nginx"),
		PHP:    filepath.Join(base, "php"),
		Sbin:   filepath.Join(base, "sbin"),
	}
	for _, dir := range []string{s.sys.Config, s.listDir(), s.sys.Etc, s.sys.Nginx, s.sys.PHP,
		filepath.Join(s.sys.PHP, "8.4"), filepath.Join(s.sys.PHP, "8.4", "fpm"), s.poolDir(), s.sys.Sbin} {
		s.mkdir(dir)
	}
	s.write(filepath.Join(s.sys.Etc, accounts.Passwd), passwd)
	s.write(filepath.Join(s.sys.Etc, accounts.Group), group)
	s.write(filepath.Join(s.sys.Nginx, nginx.Conf), "user nginx;\n")
	s.write(filepath.Join(s.sys.Sbin, "php-fpm8.4"), "")
	s.write(filepath.Join(s.poolDir(), "www.conf"), stock)
	s.list("shop_example", sites.Site{Domain: "shop.example"})
	s.list("blog_example", sites.Site{Domain: "blog.example"})
	return s
}

func (s *server) listDir() string  { return filepath.Join(s.sys.Config, sites.Folder) }
func (s *server) poolDir() string  { return filepath.Join(s.sys.PHP, "8.4", "fpm", "pool.d") }
func (s *server) poolFile() string { return filepath.Join(s.poolDir(), "shop_example.conf") }

func (s *server) mkdir(path string) {
	s.t.Helper()
	if err := os.Mkdir(path, 0o755); err != nil {
		s.t.Fatal(err)
	}
	s.chmod(path, 0o755)
}

func (s *server) write(path, text string) {
	s.t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		s.t.Fatal(err)
	}
	s.chmod(path, 0o644)
}

func (s *server) chmod(path string, mode fs.FileMode) {
	s.t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		s.t.Fatal(err)
	}
}

// list writes user's list file.
func (s *server) list(user string, site sites.Site) {
	s.t.Helper()
	s.write(filepath.Join(s.listDir(), user), string(site.Format(user)))
}

// listed reads user's list file.
func (s *server) listed(user string) string {
	s.t.Helper()
	return s.read(filepath.Join(s.listDir(), user))
}

func (s *server) read(path string) string {
	s.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		s.t.Fatal(err)
	}
	return string(data)
}

func (s *server) env() Env {
	return Env{Stdout: &s.stdout, Stderr: &s.stderr, Programs: &s.runner, DeployUser: "deploy", System: s.sys}
}

func (s *server) writePool() error { return Write(s.env(), "8.4", "shop_example") }

func golden(t testing.TB) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "shop_example.conf"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// names lists a folder, so a test sees a temp file left behind.
func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var list []string
	for _, e := range entries {
		list = append(list, e.Name())
	}
	return list
}

var (
	test84   = program.Program{Path: "/usr/sbin/php-fpm8.4", Args: []string{"-t"}}
	reload84 = program.Program{Path: "/usr/bin/systemctl", Args: []string{"reload", "php8.4-fpm"}}
	withPool = string(sites.Site{Domain: "shop.example", PHP: "8.4"}.Format("shop_example"))
)

// TestWrite: the exact text, against the golden file, mode 644, then the
// test, POOL on the list and the reload. A second call replaces the file
// whole. The stock pool and the other site stay as they were.
func TestWrite(t *testing.T) {
	s := newServer(t)
	s.write(s.poolFile(), strings.Repeat("; old pool\n", 1000))
	for range 2 {
		s.runner.Calls = nil
		s.stdout.Reset()
		if err := s.writePool(); err != nil {
			t.Fatal(err)
		}
		if got := s.read(s.poolFile()); got != golden(t) {
			t.Fatalf("got:\n%s", got)
		}
		if fi, err := os.Lstat(s.poolFile()); err != nil || fi.Mode() != 0o644 {
			t.Fatalf("got %v, %v", fi, err)
		}
		if !reflect.DeepEqual(s.runner.Calls, []program.Program{test84, reload84}) {
			t.Fatalf("ran %+v", s.runner.Calls)
		}
		if got := s.stdout.String(); got != "written: pool /etc/php/8.4/fpm/pool.d/shop_example.conf for site user shop_example\n" {
			t.Fatalf("printed %q", got)
		}
	}
	if got := s.listed("shop_example"); got != withPool {
		t.Fatalf("site list:\n%s", got)
	}
	if got := s.listed("blog_example"); got != string(sites.Site{Domain: "blog.example"}.Format("blog_example")) {
		t.Fatalf("another site's list file:\n%s", got)
	}
	if got := s.read(filepath.Join(s.poolDir(), "www.conf")); got != stock {
		t.Fatalf("the stock pool:\n%s", got)
	}
	if got := names(t, s.poolDir()); !reflect.DeepEqual(got, []string{"shop_example.conf", "www.conf"}) {
		t.Fatalf("pool.d holds %q", got)
	}
	if s.stderr.Len() != 0 {
		t.Fatalf("stderr %q", s.stderr.String())
	}
}

// TestWriteKeepsTheVHost: a site list with VHOST keeps it.
func TestWriteKeepsTheVHost(t *testing.T) {
	s := newServer(t)
	s.list("shop_example", sites.Site{Domain: "shop.example", VHost: true})
	if err := s.writePool(); err != nil {
		t.Fatal(err)
	}
	if got := s.listed("shop_example"); got != string(sites.Site{Domain: "shop.example", VHost: true, PHP: "8.4"}.Format("shop_example")) {
		t.Fatalf("site list:\n%s", got)
	}
}

// TestWriteRefused: each refused call changes nothing and runs nothing.
func TestWriteRefused(t *testing.T) {
	for _, c := range []struct {
		name    string
		version string
		user    string
		setup   func(s *server)
	}{
		{"a user not listed", "8.4", "shop_other", func(*server) {}},
		{"the deploy user", "8.4", "deploy", func(*server) {}},
		{"no site list", "8.4", "shop_example", func(s *server) {
			if err := os.RemoveAll(s.listDir()); err != nil {
				s.t.Fatal(err)
			}
		}},
		{"a list file that doesn't read", "8.4", "shop_example", func(s *server) {
			s.write(filepath.Join(s.listDir(), "shop_other"), "DOMAIN=other.example\nX=1\n")
		}},
		{"nginx running as the site user", "8.4", "shop_example", func(s *server) {
			s.write(filepath.Join(s.sys.Nginx, nginx.Conf), "user shop_example;\n")
		}},
		{"an account in another group", "8.4", "shop_example", func(s *server) {
			s.write(filepath.Join(s.sys.Etc, accounts.Group), group+"sudo:x:27:shop_example\n")
		}},
		{"an account with a system uid", "8.4", "shop_example", func(s *server) {
			s.write(filepath.Join(s.sys.Etc, accounts.Passwd), strings.Replace(passwd, ":1001:1001:", ":998:1001:", 1))
		}},
		{"a version that isn't installed", "8.3", "shop_example", func(*server) {}},
		{"no php-fpm", "8.4", "shop_example", func(s *server) {
			if err := os.Remove(filepath.Join(s.sys.Sbin, "php-fpm8.4")); err != nil {
				s.t.Fatal(err)
			}
		}},
		{"pool.d writable by others", "8.4", "shop_example", func(s *server) { s.chmod(s.poolDir(), 0o777) }},
		{"pool.d a link", "8.4", "shop_example", func(s *server) {
			if err := os.Rename(s.poolDir(), s.poolDir()+".real"); err != nil {
				s.t.Fatal(err)
			}
			if err := os.Symlink("pool.d.real", s.poolDir()); err != nil {
				s.t.Fatal(err)
			}
		}},
		{"the pool file a link", "8.4", "shop_example", func(s *server) {
			if err := os.Symlink("/etc/passwd", s.poolFile()); err != nil {
				s.t.Fatal(err)
			}
		}},
		{"the pool file a folder", "8.4", "shop_example", func(s *server) { s.mkdir(s.poolFile()) }},
		{"the pool file writable by others", "8.4", "shop_example", func(s *server) {
			s.write(s.poolFile(), "[shop_example]\n")
			s.chmod(s.poolFile(), 0o666)
		}},
		{"a list naming another version's pool", "8.4", "shop_example", func(s *server) {
			s.list("shop_example", sites.Site{Domain: "shop.example", PHP: "8.3"})
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newServer(t)
			c.setup(s)
			before := snapshot(t, s)
			err := Write(s.env(), c.version, c.user)
			if !refusal.Is(err) {
				t.Fatalf("got %v, want a refusal", err)
			}
			t.Log(err)
			if len(s.runner.Calls) != 0 {
				t.Fatalf("ran %+v", s.runner.Calls)
			}
			if after := snapshot(t, s); after != before {
				t.Fatalf("changed:\n%s\nto:\n%s", before, after)
			}
		})
	}
}

// snapshot is what a refused or failed call must leave as it was: pool.d
// and the site list, but the list's lock file.
func snapshot(t *testing.T, s *server) string {
	t.Helper()
	var b strings.Builder
	for _, dir := range []string{s.poolDir(), s.listDir()} {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Name() == ".lock" {
				continue
			}
			path := filepath.Join(dir, e.Name())
			fi, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			b.WriteString(path + " " + fi.Mode().String())
			if target, err := os.Readlink(path); err == nil {
				b.WriteString(" -> " + target)
			} else if data, err := os.ReadFile(path); err == nil {
				b.WriteString(" " + string(data))
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// TestTestFails: when php-fpm -t fails, the previous pool goes back whole,
// or the new one goes when there was none. The test's output goes to
// stderr, the list gets no POOL and nothing is reloaded.
func TestTestFails(t *testing.T) {
	failed := &program.Error{Path: "/usr/sbin/php-fpm8.4", How: "exit status 78"}
	for name, setup := range map[string]func(s *server){
		"a previous pool": func(s *server) { s.write(s.poolFile(), "; the previous pool\n[shop_example]\n") },
		"no pool yet":     func(*server) {},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			setup(s)
			before := snapshot(t, s)
			s.runner.Output = []byte("ERROR: [pool shop_example] cannot get uid for user 'shop_example'\n")
			s.runner.Err = failed
			err := s.writePool()
			if !errors.Is(err, failed) || refusal.Is(err) {
				t.Fatalf("got %v", err)
			}
			t.Log(err)
			if !reflect.DeepEqual(s.runner.Calls, []program.Program{test84}) {
				t.Fatalf("ran %+v", s.runner.Calls)
			}
			if got := s.stderr.String(); got != string(s.runner.Output) {
				t.Fatalf("stderr %q", got)
			}
			if after := snapshot(t, s); after != before {
				t.Fatalf("changed:\n%s\nto:\n%s", before, after)
			}
		})
	}
}

// TestReloadFails: the pool passed its test, so it stays, with POOL on the
// list. The reload's failure is the command's, with what systemctl printed.
func TestReloadFails(t *testing.T) {
	s := newServer(t)
	failed := &program.Error{Path: "/usr/bin/systemctl", How: "exit status 1"}
	s.runner.Func = func(p program.Program) ([]byte, error) {
		if p.Path == reload84.Path {
			return []byte("php8.4-fpm.service is not active\n"), failed
		}
		return nil, nil
	}
	err := s.writePool()
	if !errors.Is(err, failed) || refusal.Is(err) {
		t.Fatalf("got %v", err)
	}
	if s.read(s.poolFile()) != golden(t) || s.listed("shop_example") != withPool {
		t.Fatal("the pool or POOL went")
	}
	if got := s.stdout.String(); got != "php8.4-fpm.service is not active\n" {
		t.Fatalf("printed %q", got)
	}
}

// TestSocketIsTheVHosts: the pool listens on the socket the vhost names.
func TestSocketIsTheVHosts(t *testing.T) {
	sock := php.Socket("8.4", "shop_example")
	if !strings.Contains(golden(t), "\nlisten = "+sock+"\n") {
		t.Fatalf("the pool doesn't listen on %s", sock)
	}
	if v := string(vhost.Text("shop.example", "shop_example", "8.4")); !strings.Contains(v, "fastcgi_pass unix:"+sock+";\n") {
		t.Fatalf("the vhost doesn't name %s", sock)
	}
}
