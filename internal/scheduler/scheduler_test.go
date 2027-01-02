package scheduler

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
	"github.com/eeploi/eehelper/internal/cron"
	"github.com/eeploi/eehelper/internal/nginx"
	"github.com/eeploi/eehelper/internal/php"
	"github.com/eeploi/eehelper/internal/program/programtest"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/sites"
)

const (
	passwd = "root:x:0:0:root:/root:/bin/bash\n" +
		"nginx:x:101:101:nginx:/nonexistent:/usr/sbin/nologin\n" +
		"deploy:x:1000:1000::/home/deploy:/bin/bash\n" +
		"shop_example:x:1001:1001::/srv/sites/shop_example:/usr/sbin/nologin\n" +
		"blog_example:x:1002:1002::/srv/sites/blog_example:/usr/sbin/nologin\n"
	group = "root:x:0:\nnginx:x:101:\ndeploy:x:1000:\nshop_example:x:1001:\nblog_example:x:1002:\n"
	// stock is a package's own cron file, which cron-write never touches.
	stock = "17 * * * * root cd / && run-parts --report /etc/cron.hourly\n"
)

// server is a test system in its own folders: two site users, shop_example
// for shop.example and blog_example for blog.example, nginx running as
// nginx, PHP 8.4's CLI, and cron.d with a package's file.
type server struct {
	t      *testing.T
	sys    cmdenv.System
	stdout strings.Builder
	runner programtest.Runner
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
		Bin:    filepath.Join(base, "bin"),
		CronD:  filepath.Join(base, "cron.d"),
	}
	for _, dir := range []string{s.sys.Config, s.listDir(), s.sys.Etc, s.sys.Nginx, s.sys.Bin, s.sys.CronD} {
		s.mkdir(dir)
	}
	s.write(filepath.Join(s.sys.Etc, accounts.Passwd), passwd)
	s.write(filepath.Join(s.sys.Etc, accounts.Group), group)
	s.write(filepath.Join(s.sys.Nginx, nginx.Conf), "user nginx;\n")
	s.write(s.cli(), "")
	s.chmod(s.cli(), 0o755)
	s.write(filepath.Join(s.sys.CronD, "sysstat"), stock)
	s.list("shop_example", sites.Site{Domain: "shop.example"})
	s.list("blog_example", sites.Site{Domain: "blog.example"})
	return s
}

func (s *server) listDir() string  { return filepath.Join(s.sys.Config, sites.Folder) }
func (s *server) cli() string      { return filepath.Join(s.sys.Bin, "php8.4") }
func (s *server) cronFile() string { return filepath.Join(s.sys.CronD, "site-shop_example") }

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

func (s *server) remove(path string) {
	s.t.Helper()
	if err := os.Remove(path); err != nil {
		s.t.Fatal(err)
	}
}

func (s *server) symlink(target, path string) {
	s.t.Helper()
	if err := os.Symlink(target, path); err != nil {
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
	return Env{Stdout: &s.stdout, Programs: &s.runner, DeployUser: "deploy", System: s.sys}
}

func golden(t testing.TB) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "site-shop_example"))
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

// snapshot is what a refused call must leave as it was: cron.d and the site
// list, but the list's lock file.
func snapshot(t *testing.T, s *server) string {
	t.Helper()
	var b strings.Builder
	for _, dir := range []string{s.sys.CronD, s.listDir()} {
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

var (
	plain    = string(sites.Site{Domain: "shop.example"}.Format("shop_example"))
	withCron = string(sites.Site{Domain: "shop.example", Cron: true}.Format("shop_example"))
)

// TestWrite: the exact text, against the golden file, mode 644, and CRON on
// the list. A second call replaces the file whole. The package's file and
// the other site stay as they were. Nothing runs.
func TestWrite(t *testing.T) {
	s := newServer(t)
	s.write(s.cronFile(), strings.Repeat("# old\n", 1000))
	for range 2 {
		s.stdout.Reset()
		if err := Write(s.env(), "shop_example", "8.4"); err != nil {
			t.Fatal(err)
		}
		if got := s.read(s.cronFile()); got != golden(t) {
			t.Fatalf("got:\n%s", got)
		}
		if fi, err := os.Lstat(s.cronFile()); err != nil || fi.Mode() != 0o644 {
			t.Fatalf("got %v, %v", fi, err)
		}
		if got := s.stdout.String(); got != "written: cron /etc/cron.d/site-shop_example for site user shop_example\n" {
			t.Fatalf("printed %q", got)
		}
	}
	if got := s.listed("shop_example"); got != withCron {
		t.Fatalf("site list:\n%s", got)
	}
	if got := s.listed("blog_example"); got != string(sites.Site{Domain: "blog.example"}.Format("blog_example")) {
		t.Fatalf("another site's list file:\n%s", got)
	}
	if got := s.read(filepath.Join(s.sys.CronD, "sysstat")); got != stock {
		t.Fatalf("the package's file:\n%s", got)
	}
	if got := names(t, s.sys.CronD); !reflect.DeepEqual(got, []string{"site-shop_example", "sysstat"}) {
		t.Fatalf("cron.d holds %q", got)
	}
	if len(s.runner.Calls) != 0 {
		t.Fatalf("ran %+v", s.runner.Calls)
	}
}

// TestWriteKeepsTheList: a site list with VHOST and POOL keeps them.
func TestWriteKeepsTheList(t *testing.T) {
	s := newServer(t)
	s.list("shop_example", sites.Site{Domain: "shop.example", VHost: true, PHP: "8.4"})
	if err := Write(s.env(), "shop_example", "8.4"); err != nil {
		t.Fatal(err)
	}
	if got := s.listed("shop_example"); got != string(sites.Site{Domain: "shop.example", VHost: true, PHP: "8.4", Cron: true}.Format("shop_example")) {
		t.Fatalf("site list:\n%s", got)
	}
}

// TestText: the line names PHP's CLI and the site's artisan, and the file
// ends with a line feed.
func TestText(t *testing.T) {
	text := string(Text("shop_example", "8.4", "shop.example"))
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if !strings.HasSuffix(text, "\n") || len(lines) != 2 || !strings.HasPrefix(lines[0], "# ") {
		t.Fatalf("got %q", text)
	}
	want := "* * * * * shop_example " + php.CLI("8.4") + " " + sites.Home("shop_example") + "/shop.example/current/artisan schedule:run > /dev/null 2>&1"
	if lines[1] != want {
		t.Fatalf("got %q, want %q", lines[1], want)
	}
	if cron.File("shop_example") != cron.Dir+"/site-shop_example" || strings.Contains(cron.Name("shop_example"), ".") {
		t.Fatalf("file %s", cron.File("shop_example"))
	}
}

// TestWriteRefused: each refused call changes nothing and runs nothing.
func TestWriteRefused(t *testing.T) {
	for _, c := range []struct {
		name    string
		user    string
		version string
		setup   func(s *server)
	}{
		{"a user not listed", "shop_other", "8.4", nil},
		{"the deploy user", "deploy", "8.4", nil},
		{"no site list", "shop_example", "8.4", func(s *server) {
			if err := os.RemoveAll(s.listDir()); err != nil {
				s.t.Fatal(err)
			}
		}},
		{"a list file that doesn't read", "shop_example", "8.4", func(s *server) {
			s.write(filepath.Join(s.listDir(), "shop_other"), "DOMAIN=other.example\nX=1\n")
		}},
		{"a list naming another user's cron file", "shop_example", "8.4", func(s *server) {
			s.write(filepath.Join(s.listDir(), "shop_example"), plain+"CRON=/etc/cron.d/site-blog_example\n")
		}},
		{"nginx running as the site user", "shop_example", "8.4", func(s *server) {
			s.write(filepath.Join(s.sys.Nginx, nginx.Conf), "user shop_example;\n")
		}},
		{"an account in another group", "shop_example", "8.4", func(s *server) {
			s.write(filepath.Join(s.sys.Etc, accounts.Group), group+"sudo:x:27:shop_example\n")
		}},
		{"an account with a system uid", "shop_example", "8.4", func(s *server) {
			s.write(filepath.Join(s.sys.Etc, accounts.Passwd), strings.Replace(passwd, ":1001:1001:", ":998:1001:", 1))
		}},
		{"a version without its CLI", "shop_example", "8.3", nil},
		{"the CLI a link", "shop_example", "8.4", func(s *server) {
			s.write(filepath.Join(s.sys.Bin, "php-real"), "")
			s.remove(s.cli())
			s.symlink("php-real", s.cli())
		}},
		{"the CLI writable by others", "shop_example", "8.4", func(s *server) { s.chmod(s.cli(), 0o777) }},
		{"the CLI a folder", "shop_example", "8.4", func(s *server) {
			s.remove(s.cli())
			s.mkdir(s.cli())
		}},
		{"the CLI's folder writable by others", "shop_example", "8.4", func(s *server) { s.chmod(s.sys.Bin, 0o777) }},
		{"no cron.d", "shop_example", "8.4", func(s *server) {
			if err := os.RemoveAll(s.sys.CronD); err != nil {
				s.t.Fatal(err)
			}
		}},
		{"cron.d writable by others", "shop_example", "8.4", func(s *server) { s.chmod(s.sys.CronD, 0o777) }},
		{"cron.d a link", "shop_example", "8.4", func(s *server) {
			if err := os.Rename(s.sys.CronD, s.sys.CronD+"-real"); err != nil {
				s.t.Fatal(err)
			}
			s.symlink("cron.d-real", s.sys.CronD)
		}},
		{"the cron file a link", "shop_example", "8.4", func(s *server) { s.symlink("/etc/passwd", s.cronFile()) }},
		{"the cron file a folder", "shop_example", "8.4", func(s *server) { s.mkdir(s.cronFile()) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newServer(t)
			if c.setup != nil {
				c.setup(s)
			}
			before := snapshot(t, s)
			err := Write(s.env(), c.user, c.version)
			if !refusal.Is(err) {
				t.Fatalf("got %v, want a refusal", err)
			}
			t.Log(err)
			if after := snapshot(t, s); after != before {
				t.Fatalf("changed:\n%s\nto:\n%s", before, after)
			}
			if len(s.runner.Calls) != 0 {
				t.Fatalf("ran %+v", s.runner.Calls)
			}
		})
	}
}

// TestRemove: only that user's file goes, and CRON is cleared. Another
// user's file and the package's stay. A second call changes nothing.
func TestRemove(t *testing.T) {
	s := newServer(t)
	if err := Write(s.env(), "shop_example", "8.4"); err != nil {
		t.Fatal(err)
	}
	s.write(filepath.Join(s.sys.CronD, "site-blog_example"), "* * * * * blog_example true\n")
	s.stdout.Reset()
	if err := Remove(s.env(), "shop_example"); err != nil {
		t.Fatal(err)
	}
	if got := s.stdout.String(); got != "removed: cron /etc/cron.d/site-shop_example\n" {
		t.Fatalf("printed %q", got)
	}
	if got := names(t, s.sys.CronD); !reflect.DeepEqual(got, []string{"site-blog_example", "sysstat"}) {
		t.Fatalf("cron.d holds %q", got)
	}
	if got := s.listed("shop_example"); got != plain {
		t.Fatalf("site list:\n%s", got)
	}
	// Gone already: nothing changes.
	before := snapshot(t, s)
	s.stdout.Reset()
	if err := Remove(s.env(), "shop_example"); err != nil {
		t.Fatal(err)
	}
	if got := s.stdout.String(); got != "no cron /etc/cron.d/site-shop_example, nothing changed\n" {
		t.Fatalf("printed %q", got)
	}
	if after := snapshot(t, s); after != before {
		t.Fatalf("changed:\n%s\nto:\n%s", before, after)
	}
	if len(s.runner.Calls) != 0 {
		t.Fatalf("ran %+v", s.runner.Calls)
	}
}

// TestRemoveHalfDone: a file without CRON, or CRON without a file, is put
// right: both are gone after the call.
func TestRemoveHalfDone(t *testing.T) {
	for name, setup := range map[string]func(s *server){
		"a file without CRON": func(s *server) { s.write(s.cronFile(), golden(t)) },
		"CRON without a file": func(s *server) { s.list("shop_example", sites.Site{Domain: "shop.example", Cron: true}) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			setup(s)
			if err := Remove(s.env(), "shop_example"); err != nil {
				t.Fatal(err)
			}
			if got := s.stdout.String(); got != "removed: cron /etc/cron.d/site-shop_example\n" {
				t.Fatalf("printed %q", got)
			}
			if _, err := os.Lstat(s.cronFile()); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("the cron file: %v", err)
			}
			if got := s.listed("shop_example"); got != plain {
				t.Fatalf("site list:\n%s", got)
			}
		})
	}
}

// TestRemoveRefused: each refused call changes nothing and runs nothing.
func TestRemoveRefused(t *testing.T) {
	for _, c := range []struct {
		name  string
		user  string
		setup func(s *server)
	}{
		{"a user not listed", "shop_other", nil},
		{"an account in another group", "shop_example", func(s *server) {
			s.write(filepath.Join(s.sys.Etc, accounts.Group), group+"sudo:x:27:shop_example\n")
		}},
		{"no cron.d", "shop_example", func(s *server) {
			if err := os.RemoveAll(s.sys.CronD); err != nil {
				s.t.Fatal(err)
			}
		}},
		{"cron.d writable by others", "shop_example", func(s *server) { s.chmod(s.sys.CronD, 0o777) }},
		{"the cron file a link", "shop_example", func(s *server) {
			s.remove(s.cronFile())
			s.symlink("/etc/passwd", s.cronFile())
		}},
		{"the cron file a folder", "shop_example", func(s *server) {
			s.remove(s.cronFile())
			s.mkdir(s.cronFile())
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newServer(t)
			s.write(s.cronFile(), golden(t))
			s.list("shop_example", sites.Site{Domain: "shop.example", Cron: true})
			if c.setup != nil {
				c.setup(s)
			}
			before := snapshot(t, s)
			err := Remove(s.env(), c.user)
			if !refusal.Is(err) {
				t.Fatalf("got %v, want a refusal", err)
			}
			t.Log(err)
			if after := snapshot(t, s); after != before {
				t.Fatalf("changed:\n%s\nto:\n%s", before, after)
			}
		})
	}
}
