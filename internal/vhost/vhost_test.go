package vhost

import (
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eeploi/eehelper/internal/accounts"
	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/nginx"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/sites"
)

// CI runs this test binary as root with -root, so a test that needs root
// can't skip there.
var asRoot = flag.Bool("root", false, "fail, not skip, when not root")

const (
	passwd = "root:x:0:0:root:/root:/bin/bash\n" +
		"www-data:x:33:33:www-data:/var/www:/usr/sbin/nologin\n" +
		"deploy:x:1000:1000::/home/deploy:/bin/bash\n" +
		"shop_example:x:1001:1001::/srv/sites/shop_example:/usr/sbin/nologin\n" +
		"blog_example:x:1002:1002::/srv/sites/blog_example:/usr/sbin/nologin\n"
	group = "root:x:0:\nwww-data:x:33:\ndeploy:x:1000:\nshop_example:x:1001:\nblog_example:x:1002:\n"
)

// server is a test system in its own folders: two site users, shop_example
// for shop.example and blog_example for blog.example, and nginx's folders
// with no vhost yet.
type server struct {
	t      *testing.T
	sys    cmdenv.System
	stdout strings.Builder
}

func newServer(t *testing.T) *server {
	t.Helper()
	base := t.TempDir()
	s := &server{t: t}
	s.sys = cmdenv.System{
		UID:       os.Geteuid(),
		Config:    filepath.Join(base, "eehelper"),
		Etc:       filepath.Join(base, "etc"),
		Nginx:     filepath.Join(base, "nginx"),
		NginxLogs: filepath.Join(base, "log"),
	}
	for _, dir := range []string{s.sys.Config, s.listDir(), s.sys.Etc, s.sys.Nginx, s.available(), s.enabled(), s.sys.NginxLogs} {
		s.mkdir(dir)
	}
	s.write(filepath.Join(s.sys.Etc, accounts.Passwd), passwd)
	s.write(filepath.Join(s.sys.Etc, accounts.Group), group)
	s.write(filepath.Join(s.sys.Nginx, nginx.Conf), "worker_processes auto;\n")
	s.list("shop_example", sites.Site{Domain: "shop.example"})
	s.list("blog_example", sites.Site{Domain: "blog.example"})
	return s
}

func (s *server) listDir() string   { return filepath.Join(s.sys.Config, sites.Folder) }
func (s *server) available() string { return filepath.Join(s.sys.Nginx, nginx.Available) }
func (s *server) enabled() string   { return filepath.Join(s.sys.Nginx, nginx.Enabled) }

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

func (s *server) symlink(target, path string) {
	s.t.Helper()
	if err := os.Symlink(target, path); err != nil {
		s.t.Fatal(err)
	}
}

func (s *server) remove(path string) {
	s.t.Helper()
	if err := os.Remove(path); err != nil {
		s.t.Fatal(err)
	}
}

// linkAside moves the folder at path to path.real and puts a link to it in
// its place.
func (s *server) linkAside(path string) {
	s.t.Helper()
	if err := os.Rename(path, path+".real"); err != nil {
		s.t.Fatal(err)
	}
	s.symlink(filepath.Base(path)+".real", path)
}

// list writes user's list file.
func (s *server) list(user string, site sites.Site) {
	s.t.Helper()
	s.write(filepath.Join(s.listDir(), user), string(site.Format(user)))
}

// listed reads user's list file.
func (s *server) listed(user string) string {
	s.t.Helper()
	data, err := os.ReadFile(filepath.Join(s.listDir(), user))
	if err != nil {
		s.t.Fatal(err)
	}
	return string(data)
}

func (s *server) env() Env {
	return Env{Stdout: &s.stdout, DeployUser: "deploy", System: s.sys}
}

func (s *server) writeVHost() {
	s.t.Helper()
	if err := Write(s.env(), "shop.example", "shop_example", "8.4"); err != nil {
		s.t.Fatal(err)
	}
}

func (s *server) enable() {
	s.t.Helper()
	if err := Enable(s.env(), "shop.example"); err != nil {
		s.t.Fatal(err)
	}
}

func golden(t testing.TB) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "shop.example"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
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

var withVHost = string(sites.Site{Domain: "shop.example", VHost: true}.Format("shop_example"))
var withoutVHost = string(sites.Site{Domain: "shop.example"}.Format("shop_example"))

// TestWrite: the exact text, against the golden file, mode 644, and VHOST on
// the list. A second call replaces the file whole.
func TestWrite(t *testing.T) {
	s := newServer(t)
	file := filepath.Join(s.available(), "shop.example")
	s.write(file, strings.Repeat("old vhost\n", 1000))
	s.writeVHost()
	data, err := os.ReadFile(file)
	if err != nil || string(data) != golden(t) {
		t.Fatalf("got %v:\n%s", err, data)
	}
	if fi, err := os.Lstat(file); err != nil || fi.Mode() != 0o644 {
		t.Fatalf("got %v, %v", fi, err)
	}
	if got := s.listed("shop_example"); got != withVHost {
		t.Fatalf("site list:\n%s", got)
	}
	if got := s.stdout.String(); got != "written: vhost /etc/nginx/sites-available/shop.example for site user shop_example\n" {
		t.Fatalf("printed %q", got)
	}
	s.writeVHost()
	if data, _ := os.ReadFile(file); string(data) != golden(t) {
		t.Fatalf("second call:\n%s", data)
	}
	if got := names(t, s.available()); len(got) != 1 {
		t.Fatalf("left %q", got)
	}
}

// TestWriteRefused: a domain that isn't the site user's, or a user that
// isn't a site user, writes nothing.
func TestWriteRefused(t *testing.T) {
	for _, c := range []struct{ name, domain, user string }{
		{"a domain listed for another user", "blog.example", "shop_example"},
		{"a domain not listed", "other.example", "shop_example"},
		{"a user not listed", "shop.example", "shop_other"},
		{"the deploy user", "shop.example", "deploy"},
		{"nginx's user", "shop.example", "www-data"},
	} {
		s := newServer(t)
		err := Write(s.env(), c.domain, c.user, "8.4")
		if !refusal.Is(err) || len(names(t, s.available())) != 0 || s.listed("shop_example") != withoutVHost {
			t.Errorf("%s: got %v", c.name, err)
		}
	}
	s := newServer(t)
	if err := os.RemoveAll(s.listDir()); err != nil {
		t.Fatal(err)
	}
	if err := Write(s.env(), "shop.example", "shop_example", "8.4"); !refusal.Is(err) {
		t.Errorf("no site list: got %v", err)
	}
}

// TestWriteChecksTheAccount: a listed user whose account isn't a site
// user's gets no vhost (D-22).
func TestWriteChecksTheAccount(t *testing.T) {
	s := newServer(t)
	s.write(filepath.Join(s.sys.Etc, accounts.Group), group+"sudo:x:27:shop_example\n")
	if err := Write(s.env(), "shop.example", "shop_example", "8.4"); !refusal.Is(err) || len(names(t, s.available())) != 0 {
		t.Fatalf("got %v", err)
	}
}

// commands runs each vhost command for shop.example.
var commands = map[string]func(env Env) error{
	"vhost-write":   func(env Env) error { return Write(env, "shop.example", "shop_example", "8.4") },
	"vhost-enable":  func(env Env) error { return Enable(env, "shop.example") },
	"vhost-disable": func(env Env) error { return Disable(env, "shop.example") },
	"vhost-remove":  func(env Env) error { return Remove(env, "shop.example") },
}

// TestUntrusted: each untrusted case refuses every command it concerns,
// and the vhost, its link and the site list stay as they were.
func TestUntrusted(t *testing.T) {
	all := []string{"vhost-write", "vhost-enable", "vhost-disable", "vhost-remove"}
	for _, c := range []struct {
		name  string
		setup func(s *server)
		cmds  []string
	}{
		{"nginx's folder writable by others", func(s *server) { s.chmod(s.sys.Nginx, 0o777) }, all},
		{"sites-available writable by group", func(s *server) { s.chmod(s.available(), 0o775) }, all},
		{"sites-available a link", func(s *server) { s.linkAside(s.available()) }, all},
		{"sites-enabled a link", func(s *server) { s.linkAside(s.enabled()) }, all},
		{"the log folder writable by others", func(s *server) { s.chmod(s.sys.NginxLogs, 0o777) }, []string{"vhost-write", "vhost-enable"}},
		{"the log folder a link", func(s *server) { s.linkAside(s.sys.NginxLogs) }, []string{"vhost-write", "vhost-enable"}},
		{"the access log a link", func(s *server) {
			s.symlink("/etc/passwd", filepath.Join(s.sys.NginxLogs, "shop.example-access.log"))
		}, []string{"vhost-write", "vhost-enable"}},
		{"the error log a folder", func(s *server) {
			s.mkdir(filepath.Join(s.sys.NginxLogs, "shop.example-error.log"))
		}, []string{"vhost-write", "vhost-enable"}},
		{"a sites-enabled entry that is a file", func(s *server) {
			s.write(filepath.Join(s.enabled(), "shop.example"), "server {}\n")
		}, all},
		{"a sites-enabled entry that is a folder", func(s *server) {
			s.mkdir(filepath.Join(s.enabled(), "shop.example"))
		}, all},
		{"a sites-enabled link to elsewhere", func(s *server) {
			s.symlink("/etc/passwd", filepath.Join(s.enabled(), "shop.example"))
		}, all},
		{"a sites-enabled link to another vhost", func(s *server) {
			s.symlink(nginx.VHost("blog.example"), filepath.Join(s.enabled(), "shop.example"))
		}, all},
		{"a sites-enabled link to the test folder's vhost", func(s *server) {
			s.symlink(filepath.Join(s.available(), "shop.example"), filepath.Join(s.enabled(), "shop.example"))
		}, all},
		{"a relative sites-enabled link", func(s *server) {
			s.symlink("../"+nginx.Available+"/shop.example", filepath.Join(s.enabled(), "shop.example"))
		}, all},
		{"the vhost a link", func(s *server) {
			s.remove(filepath.Join(s.available(), "shop.example"))
			s.symlink("/etc/passwd", filepath.Join(s.available(), "shop.example"))
		}, []string{"vhost-write", "vhost-enable", "vhost-remove"}},
		{"the vhost a folder", func(s *server) {
			s.remove(filepath.Join(s.available(), "shop.example"))
			s.mkdir(filepath.Join(s.available(), "shop.example"))
		}, []string{"vhost-write", "vhost-enable", "vhost-remove"}},
		{"the vhost writable by others", func(s *server) {
			s.chmod(filepath.Join(s.available(), "shop.example"), 0o666)
		}, []string{"vhost-enable"}},
	} {
		for _, cmd := range c.cmds {
			t.Run(c.name+"/"+cmd, func(t *testing.T) {
				s := newServer(t)
				s.writeVHost()
				c.setup(s)
				before := snapshot(t, s)
				err := commands[cmd](s.env())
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
}

// snapshot is what a refused command must leave as it was: both vhost
// folders and shop_example's list file.
func snapshot(t *testing.T, s *server) string {
	t.Helper()
	var b strings.Builder
	for _, dir := range []string{s.available(), s.enabled()} {
		for _, name := range names(t, dir) {
			path := filepath.Join(dir, name)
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
	b.WriteString(s.listed("shop_example"))
	return b.String()
}

// TestLogsOwnedByNginx: a log folder nginx's user owns is refused, also
// when nobody else can write to it (D-29). Giving it away needs root.
func TestLogsOwnedByNginx(t *testing.T) {
	if os.Geteuid() != 0 {
		if *asRoot {
			t.Fatal("-root, but not root")
		}
		t.Skip("needs root: CI runs it as root")
	}
	s := newServer(t)
	s.writeVHost()
	if err := os.Chown(s.sys.NginxLogs, 33, 33); err != nil {
		t.Fatal(err)
	}
	s.chmod(s.sys.NginxLogs, 0o755)
	for _, cmd := range []string{"vhost-write", "vhost-enable"} {
		if err := commands[cmd](s.env()); !refusal.Is(err) {
			t.Errorf("%s: got %v, want a refusal", cmd, err)
		}
	}
	if exists(filepath.Join(s.enabled(), "shop.example")) {
		t.Error("enabled")
	}
}

// TestEnable: the link points to the vhost by its absolute path, and no
// temp link stays. A second call keeps it.
func TestEnable(t *testing.T) {
	s := newServer(t)
	s.writeVHost()
	s.stdout.Reset()
	link := filepath.Join(s.enabled(), "shop.example")
	for range 2 {
		s.enable()
		target, err := os.Readlink(link)
		if err != nil || target != "/etc/nginx/sites-available/shop.example" {
			t.Fatalf("got %q, %v", target, err)
		}
		if got := names(t, s.enabled()); len(got) != 1 {
			t.Fatalf("left %q", got)
		}
	}
	if got := s.stdout.String(); got != "enabled: vhost shop.example\nenabled already: vhost shop.example, nothing changed\n" {
		t.Fatalf("printed %q", got)
	}
}

// TestEnableWithoutVHost: no vhost file, or no VHOST on the site list, no
// link.
func TestEnableWithoutVHost(t *testing.T) {
	for name, setup := range map[string]func(s *server){
		"neither":        func(s *server) {},
		"no vhost file":  func(s *server) { s.writeVHost(); s.remove(filepath.Join(s.available(), "shop.example")) },
		"no VHOST line":  func(s *server) { s.writeVHost(); s.list("shop_example", sites.Site{Domain: "shop.example"}) },
		"a file of root": func(s *server) { s.write(filepath.Join(s.available(), "shop.example"), golden(s.t)) },
	} {
		s := newServer(t)
		setup(s)
		if err := Enable(s.env(), "shop.example"); !refusal.Is(err) || len(names(t, s.enabled())) != 0 {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// TestDisable: only the link goes; without one nothing changes.
func TestDisable(t *testing.T) {
	s := newServer(t)
	s.writeVHost()
	s.enable()
	if err := Disable(s.env(), "shop.example"); err != nil {
		t.Fatal(err)
	}
	if len(names(t, s.enabled())) != 0 || !exists(filepath.Join(s.available(), "shop.example")) {
		t.Fatal("not only the link went")
	}
	if s.listed("shop_example") != withVHost {
		t.Fatal("the site list changed")
	}
	s.stdout.Reset()
	if err := Disable(s.env(), "shop.example"); err != nil || s.stdout.String() != "not enabled: vhost shop.example, nothing changed\n" {
		t.Fatalf("second call: %v, %q", err, s.stdout.String())
	}
}

// TestRemove: the link, the file and VHOST go. A second call changes
// nothing more.
func TestRemove(t *testing.T) {
	s := newServer(t)
	s.writeVHost()
	s.enable()
	for range 2 {
		if err := Remove(s.env(), "shop.example"); err != nil {
			t.Fatal(err)
		}
		if len(names(t, s.enabled())) != 0 || len(names(t, s.available())) != 0 {
			t.Fatal("the vhost or its link stays")
		}
		if got := s.listed("shop_example"); got != withoutVHost {
			t.Fatalf("site list:\n%s", got)
		}
	}
	if got := s.listed("blog_example"); got != string(sites.Site{Domain: "blog.example"}.Format("blog_example")) {
		t.Fatalf("another site's list file:\n%s", got)
	}
}

// TestNotListed: a domain that isn't on the site list changes nothing.
func TestNotListed(t *testing.T) {
	for cmd, run := range map[string]func(env Env, domain string) error{
		"vhost-enable":  Enable,
		"vhost-disable": Disable,
		"vhost-remove":  Remove,
	} {
		s := newServer(t)
		other := filepath.Join(s.available(), "other.example")
		s.write(other, "server {}\n")
		s.symlink(other, filepath.Join(s.enabled(), "other.example"))
		if err := run(s.env(), "other.example"); !refusal.Is(err) {
			t.Errorf("%s: got %v", cmd, err)
		}
		if err := os.RemoveAll(s.listDir()); err != nil {
			t.Fatal(err)
		}
		if err := run(s.env(), "shop.example"); !refusal.Is(err) {
			t.Errorf("%s without a site list: got %v", cmd, err)
		}
		if len(names(t, s.enabled())) != 1 || len(names(t, s.available())) != 1 {
			t.Errorf("%s changed nginx's folders", cmd)
		}
	}
}

// TestBrokenList: a list file that doesn't read, or a domain listed for two
// site users, stops every command.
func TestBrokenList(t *testing.T) {
	for name, text := range map[string]string{
		"a bad line":              "DOMAIN=bad.example\nX=1\n",
		"the domain listed twice": string(sites.Site{Domain: "shop.example"}.Format("shop_other")),
	} {
		for cmd, run := range commands {
			s := newServer(t)
			s.write(filepath.Join(s.listDir(), "shop_other"), text)
			if err := run(s.env()); !refusal.Is(err) || len(names(t, s.available())) != 0 {
				t.Errorf("%s, %s: got %v", name, cmd, err)
			}
		}
	}
}
