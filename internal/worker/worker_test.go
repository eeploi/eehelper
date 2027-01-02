package worker

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"github.com/eeploi/eehelper/internal/accounts"
	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/nginx"
	"github.com/eeploi/eehelper/internal/program/programtest"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/sites"
	"github.com/eeploi/eehelper/internal/supervisor"
)

const (
	dir     = "/srv/sites/shop_example/shop.example/current"
	command = "php artisan queue:work --sleep=3 --tries=3"
	// other is a program eehelper didn't write, which it never touches.
	other = "[program:other]\ncommand=/bin/true\n"
)

// server is a test system in its own folders: two site users, shop_example
// for shop.example and blog_example for blog.example, nginx running as
// nginx, and Supervisor with one program of its own. shop_example's group is
// the test's own, so its log folder can be given to it without root.
type server struct {
	t              *testing.T
	sys            cmdenv.System
	gid            int
	stdout, stderr strings.Builder
	runner         programtest.Runner
}

func newServer(t *testing.T) *server {
	t.Helper()
	base := t.TempDir()
	s := &server{t: t, gid: os.Getegid()}
	s.sys = cmdenv.System{
		UID:            os.Geteuid(),
		Config:         filepath.Join(base, "eehelper"),
		Etc:            filepath.Join(base, "etc"),
		Nginx:          filepath.Join(base, "nginx"),
		Supervisor:     filepath.Join(base, "supervisor"),
		SupervisorLogs: filepath.Join(base, "log"),
	}
	for _, dir := range []string{s.sys.Config, s.listDir(), s.sys.Etc, s.sys.Nginx, s.sys.Supervisor, s.confD(), s.sys.SupervisorLogs} {
		s.mkdir(dir)
	}
	// Every other user and group gets an id that isn't shop_example's group.
	g := s.gid
	s.write(filepath.Join(s.sys.Etc, accounts.Passwd), fmt.Sprintf(
		"nginx:x:101:%d:nginx:/nonexistent:/usr/sbin/nologin\n"+
			"deploy:x:1000:%d::/home/deploy:/bin/bash\n"+
			"shop_example:x:1001:%d::/srv/sites/shop_example:/usr/sbin/nologin\n"+
			"blog_example:x:1002:%d::/srv/sites/blog_example:/usr/sbin/nologin\n", g+1, g+2, g, g+3))
	s.write(filepath.Join(s.sys.Etc, accounts.Group), s.group(""))
	s.write(filepath.Join(s.sys.Nginx, nginx.Conf), "user nginx;\n")
	s.write(filepath.Join(s.confD(), "other.conf"), other)
	s.list("shop_example", sites.Site{Domain: "shop.example"})
	s.list("blog_example", sites.Site{Domain: "blog.example"})
	return s
}

// group is the group file, with more after it.
func (s *server) group(more string) string {
	g := s.gid
	return fmt.Sprintf("nginx:x:%d:\ndeploy:x:%d:\nshop_example:x:%d:\nblog_example:x:%d:\n", g+1, g+2, g, g+3) + more
}

func (s *server) listDir() string { return filepath.Join(s.sys.Config, sites.Folder) }
func (s *server) confD() string   { return filepath.Join(s.sys.Supervisor, "conf.d") }
func (s *server) program() string { return filepath.Join(s.confD(), "shop_example-queue.conf") }
func (s *server) siteLogs() string {
	return filepath.Join(s.sys.SupervisorLogs, "sites", "shop_example")
}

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

func (s *server) read(path string) string {
	s.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		s.t.Fatal(err)
	}
	return string(data)
}

func (s *server) env(stdin string) Env {
	return Env{Stdin: strings.NewReader(stdin), Stdout: &s.stdout, Stderr: &s.stderr, Programs: &s.runner,
		DeployUser: "deploy", System: s.sys}
}

func (s *server) writeWorker() error {
	return Write(s.env(command+"\n"), "shop_example", "queue", dir, "2")
}

func golden(t testing.TB) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "shop_example-queue.conf"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// snapshot is what a refused call must leave as it was: conf.d, the log
// folder and the site list, but the list's lock file, with each entry's
// mode, group, and text or link target.
func snapshot(t *testing.T, s *server) string {
	t.Helper()
	var b strings.Builder
	for _, top := range []string{s.confD(), s.sys.SupervisorLogs, s.listDir()} {
		err := filepath.WalkDir(top, func(path string, e fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil || e.Name() == ".lock" {
				return err
			}
			fi, err := os.Lstat(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(&b, "%s %s %d", path, fi.Mode(), fi.Sys().(*syscall.Stat_t).Gid)
			if target, err := os.Readlink(path); err == nil {
				b.WriteString(" -> " + target)
			} else if fi.Mode().IsRegular() {
				b.WriteString(" " + s.read(path))
			}
			b.WriteString("\n")
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

// TestWrite: the exact text, against the golden file, mode 644, and the
// site's log folder, root's with the site user's group, 750. A second call
// replaces the file whole. Nothing runs, and the other program and the site
// list stay as they were.
func TestWrite(t *testing.T) {
	s := newServer(t)
	s.write(s.program(), strings.Repeat("; old program\n", 1000))
	lists := s.read(filepath.Join(s.listDir(), "shop_example"))
	for range 2 {
		s.stdout.Reset()
		if err := s.writeWorker(); err != nil {
			t.Fatal(err)
		}
		if got := s.read(s.program()); got != golden(t) {
			t.Fatalf("got:\n%s", got)
		}
		if fi, err := os.Lstat(s.program()); err != nil || fi.Mode() != 0o644 {
			t.Fatalf("got %v, %v", fi, err)
		}
		if got := s.stdout.String(); got != "written: worker /etc/supervisor/conf.d/shop_example-queue.conf for site user shop_example\n" {
			t.Fatalf("printed %q", got)
		}
	}
	for path, want := range map[string]fs.FileMode{filepath.Dir(s.siteLogs()): fs.ModeDir | 0o755, s.siteLogs(): fs.ModeDir | 0o750} {
		fi, err := os.Lstat(path)
		if err != nil || fi.Mode() != want {
			t.Fatalf("%s: got %v, %v", path, fi, err)
		}
		if st := fi.Sys().(*syscall.Stat_t); int(st.Uid) != s.sys.UID {
			t.Fatalf("%s: owner %d", path, st.Uid)
		}
	}
	if gid := fileGID(t, s.siteLogs()); gid != s.gid {
		t.Fatalf("the site's log folder has group %d, not %d", gid, s.gid)
	}
	if len(s.runner.Calls) != 0 {
		t.Fatalf("ran %+v", s.runner.Calls)
	}
	if got := s.read(filepath.Join(s.confD(), "other.conf")); got != other {
		t.Fatalf("the other program:\n%s", got)
	}
	if got := s.read(filepath.Join(s.listDir(), "shop_example")); got != lists {
		t.Fatalf("site list:\n%s", got)
	}
	if entries, err := os.ReadDir(s.confD()); err != nil || len(entries) != 2 {
		t.Fatalf("conf.d holds %v, %v", entries, err)
	}
}

// TestStopWaitIsUpdates: the program's stopwaitsecs is the one
// supervisor-update's time limit counts on.
func TestStopWaitIsUpdates(t *testing.T) {
	want := fmt.Sprintf("\nstopwaitsecs=%d\n", int(supervisor.StopWait.Seconds()))
	if !strings.Contains(golden(t), want) {
		t.Fatalf("the program has no %q", want)
	}
}

func fileGID(t *testing.T, path string) int {
	t.Helper()
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return int(fi.Sys().(*syscall.Stat_t).Gid)
}

// TestWriteFixesTheLogFolder: a log folder that is there gets the site
// user's group and 750 again.
func TestWriteFixesTheLogFolder(t *testing.T) {
	s := newServer(t)
	s.mkdir(filepath.Dir(s.siteLogs()))
	s.mkdir(s.siteLogs())
	s.write(filepath.Join(s.siteLogs(), "shop_example-queue.log"), "a line\n")
	if err := s.writeWorker(); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(s.siteLogs()); err != nil || fi.Mode() != fs.ModeDir|0o750 || fileGID(t, s.siteLogs()) != s.gid {
		t.Fatalf("got %v, %v", fi, err)
	}
	if got := s.read(filepath.Join(s.siteLogs(), "shop_example-queue.log")); got != "a line\n" {
		t.Fatalf("the log: %q", got)
	}
}

// TestWriteRefused: each refused call changes nothing and runs nothing.
func TestWriteRefused(t *testing.T) {
	for _, c := range []struct {
		name      string
		user      string
		directory string
		stdin     string
		setup     func(s *server)
	}{
		{"a user not listed", "shop_other", dir, command, nil},
		{"the deploy user", "deploy", dir, command, nil},
		{"no site list", "shop_example", dir, command, func(s *server) {
			if err := os.RemoveAll(s.listDir()); err != nil {
				s.t.Fatal(err)
			}
		}},
		{"an account in another group", "shop_example", dir, command, func(s *server) {
			s.write(filepath.Join(s.sys.Etc, accounts.Group), s.group("sudo:x:27:shop_example\n"))
		}},
		{"nginx running as the site user", "shop_example", dir, command, func(s *server) {
			s.write(filepath.Join(s.sys.Nginx, nginx.Conf), "user shop_example;\n")
		}},
		{"a directory of another domain", "shop_example", "/srv/sites/shop_example/other.example/current", command, nil},
		{"a directory of another site", "shop_example", "/srv/sites/blog_example/blog.example/current", command, nil},
		{"the site's folder itself", "shop_example", "/srv/sites/shop_example/shop.example", command, nil},
		{"the site user's home", "shop_example", "/srv/sites/shop_example/current", command, nil},
		{"a directory outside the homes", "shop_example", "/etc", command, nil},
		{"a directory with ..", "shop_example", "/srv/sites/shop_example/shop.example/../../blog_example/blog.example", command, nil},
		{"a directory with .", "shop_example", "/srv/sites/shop_example/shop.example/./current", command, nil},
		{"a directory ending in /", "shop_example", dir + "/", command, nil},
		{"a directory with //", "shop_example", "/srv/sites/shop_example/shop.example//current", command, nil},
		{"an empty command", "shop_example", dir, "", nil},
		{"two lines", "shop_example", dir, "php a\nphp b\n", nil},
		{"a %", "shop_example", dir, "php artisan %(ENV_HOME)s", nil},
		{"no Supervisor", "shop_example", dir, command, func(s *server) {
			if err := os.RemoveAll(s.sys.Supervisor); err != nil {
				s.t.Fatal(err)
			}
		}},
		{"conf.d writable by others", "shop_example", dir, command, func(s *server) { s.chmod(s.confD(), 0o777) }},
		{"conf.d a link", "shop_example", dir, command, func(s *server) {
			if err := os.Rename(s.confD(), s.confD()+".real"); err != nil {
				s.t.Fatal(err)
			}
			s.symlink("conf.d.real", s.confD())
		}},
		{"the program file a link", "shop_example", dir, command, func(s *server) { s.symlink("/etc/passwd", s.program()) }},
		{"the program file a folder", "shop_example", dir, command, func(s *server) { s.mkdir(s.program()) }},
		{"the log folder writable by others", "shop_example", dir, command, func(s *server) { s.chmod(s.sys.SupervisorLogs, 0o777) }},
		{"the log folder a link", "shop_example", dir, command, func(s *server) {
			if err := os.Rename(s.sys.SupervisorLogs, s.sys.SupervisorLogs+".real"); err != nil {
				s.t.Fatal(err)
			}
			s.symlink("log.real", s.sys.SupervisorLogs)
		}},
		{"sites a link", "shop_example", dir, command, func(s *server) {
			s.mkdir(filepath.Join(s.sys.SupervisorLogs, "real"))
			s.symlink("real", filepath.Dir(s.siteLogs()))
		}},
		{"the site's log folder a link", "shop_example", dir, command, func(s *server) {
			s.mkdir(filepath.Dir(s.siteLogs()))
			s.symlink("/etc", s.siteLogs())
		}},
		{"the site's log folder writable by the group", "shop_example", dir, command, func(s *server) {
			s.mkdir(filepath.Dir(s.siteLogs()))
			s.mkdir(s.siteLogs())
			s.chmod(s.siteLogs(), 0o770)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newServer(t)
			if c.setup != nil {
				c.setup(s)
			}
			before := snapshot(t, s)
			err := Write(s.env(c.stdin), c.user, "queue", c.directory, "2")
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

// TestCommand: what checkCommand takes, and the command it gives.
func TestCommand(t *testing.T) {
	max := strings.Repeat("a", MaxCommand)
	for in, want := range map[string]string{
		"php artisan queue:work":          "php artisan queue:work",
		"php artisan queue:work\n":        "php artisan queue:work",
		" php a ":                         " php a ",
		"a;b":                             "a;b",
		"a#b --name=#1 --x=;":             "a#b --name=#1 --x=;",
		`php -r 'echo "$HOME";' \ @USER@`: `php -r 'echo "$HOME";' \ @USER@`,
		max:                               max,
		max + "\n":                        max,
	} {
		got, err := checkCommand([]byte(in))
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v", in, got, err)
		}
	}
}

// TestCommandRefused: each is refused, and the refusal doesn't hold the
// command.
func TestCommandRefused(t *testing.T) {
	for _, in := range []string{
		"", "\n", " ", "   \n",
		"a\nb", "a\n\n", "\na", "a\r\n", "a\rb",
		"a\tb", "a\x00b", "a\x1bb", "a\x7fb", "café", "a\xffb",
		"a%b", "%", "a %(here)s",
		"a ;b", "a #b", "a ; b", " #a",
		strings.Repeat("a", MaxCommand+1), strings.Repeat("a", MaxCommand) + "\n\n",
	} {
		_, err := checkCommand([]byte(in))
		if !refusal.Is(err) {
			t.Errorf("%q: got %v, want a refusal", in, err)
			continue
		}
		if strings.Contains(err.Error(), "a\x1bb") || len(in) > 2 && strings.Contains(err.Error(), in) {
			t.Errorf("%q: the refusal holds the command: %v", in, err)
		}
	}
}

// TestWriteReadsAtMostMax: a long stdin is refused after MaxCommand+2 bytes.
func TestWriteReadsAtMostMax(t *testing.T) {
	s := newServer(t)
	r := strings.NewReader(strings.Repeat("a", 1<<20))
	env := s.env("")
	env.Stdin = r
	if err := Write(env, "shop_example", "queue", dir, "2"); !refusal.Is(err) {
		t.Fatalf("got %v", err)
	}
	if read := 1<<20 - r.Len(); read != MaxCommand+2 {
		t.Fatalf("read %d bytes", read)
	}
}

// TestRemove: only that worker's file goes, and its log stays. Another
// worker of the site user, another site user's and Supervisor's own stay.
func TestRemove(t *testing.T) {
	s := newServer(t)
	if err := s.writeWorker(); err != nil {
		t.Fatal(err)
	}
	s.write(filepath.Join(s.siteLogs(), "shop_example-queue.log"), "a line\n")
	// Sorted, as os.ReadDir gives them. other.conf is there already.
	keep := []string{"blog_example-queue.conf", "other.conf", "shop_example-horizon.conf", "shop_example-queue.conf.bak"}
	for _, name := range keep {
		if name != "other.conf" {
			s.write(filepath.Join(s.confD(), name), "[program:x]\n")
		}
	}
	s.stdout.Reset()
	if err := Remove(s.env(""), "shop_example", "queue"); err != nil {
		t.Fatal(err)
	}
	if got := s.stdout.String(); got != "removed: worker /etc/supervisor/conf.d/shop_example-queue.conf\n" {
		t.Fatalf("printed %q", got)
	}
	var names []string
	entries, err := os.ReadDir(s.confD())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !reflect.DeepEqual(names, keep) {
		t.Fatalf("conf.d holds %q", names)
	}
	if got := s.read(filepath.Join(s.siteLogs(), "shop_example-queue.log")); got != "a line\n" {
		t.Fatalf("the log: %q", got)
	}
	// Gone already: nothing changes.
	before := snapshot(t, s)
	s.stdout.Reset()
	if err := Remove(s.env(""), "shop_example", "queue"); err != nil {
		t.Fatal(err)
	}
	if got := s.stdout.String(); got != "no worker /etc/supervisor/conf.d/shop_example-queue.conf, nothing changed\n" {
		t.Fatalf("printed %q", got)
	}
	if after := snapshot(t, s); after != before {
		t.Fatalf("changed:\n%s\nto:\n%s", before, after)
	}
	if len(s.runner.Calls) != 0 {
		t.Fatalf("ran %+v", s.runner.Calls)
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
			s.write(filepath.Join(s.sys.Etc, accounts.Group), s.group("sudo:x:27:shop_example\n"))
		}},
		{"no Supervisor", "shop_example", func(s *server) {
			if err := os.RemoveAll(s.sys.Supervisor); err != nil {
				s.t.Fatal(err)
			}
		}},
		{"conf.d writable by others", "shop_example", func(s *server) { s.chmod(s.confD(), 0o777) }},
		{"the program file a link", "shop_example", func(s *server) {
			s.remove(s.program())
			s.symlink("/etc/passwd", s.program())
		}},
		{"the program file a folder", "shop_example", func(s *server) {
			s.remove(s.program())
			s.mkdir(s.program())
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newServer(t)
			s.write(s.program(), golden(t))
			if c.setup != nil {
				c.setup(s)
			}
			before := snapshot(t, s)
			err := Remove(s.env(""), c.user, "queue")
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
