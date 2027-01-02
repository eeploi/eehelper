package sites

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eeploi/eehelper/internal/trust"
)

var uid = os.Geteuid()

const good = "# Written by eehelper.\n\nDOMAIN=shop.example\nHOME=/srv/sites/shop_example\n"

func TestParse(t *testing.T) {
	s, err := Parse("shop_example", []byte(good))
	if err != nil || s != (Site{Domain: "shop.example"}) {
		t.Fatalf("got %+v, %v", s, err)
	}
	// VHOST may come before DOMAIN.
	s, err = Parse("shop_example", []byte("VHOST=/etc/nginx/sites-available/shop.example\n"+good))
	if err != nil || s != (Site{Domain: "shop.example", VHost: true}) {
		t.Fatalf("with VHOST: got %+v, %v", s, err)
	}
	s, err = Parse("shop_example", []byte("POOL=/etc/php/8.4/fpm/pool.d/shop_example.conf\n"+good))
	if err != nil || s != (Site{Domain: "shop.example", PHP: "8.4"}) {
		t.Fatalf("with POOL: got %+v, %v", s, err)
	}
	s, err = Parse("shop_example", []byte("SCHEDULER=/etc/cron.d/site-shop_example\n"+good))
	if err != nil || s != (Site{Domain: "shop.example", Scheduler: true}) {
		t.Fatalf("with SCHEDULER: got %+v, %v", s, err)
	}
}

func TestParseRefused(t *testing.T) {
	for name, text := range map[string]string{
		"a bad line":             good + "OTHER=1\n",
		"no =":                   good + "DOMAIN\n",
		"lower case key":         "domain=shop.example\nHOME=/srv/sites/shop_example\n",
		"a space":                "DOMAIN = shop.example\nHOME=/srv/sites/shop_example\n",
		"a bad domain":           "DOMAIN=shop\nHOME=/srv/sites/shop_example\n",
		"an empty domain":        "DOMAIN=\nHOME=/srv/sites/shop_example\n",
		"a command":              "DOMAIN=$(id).example\nHOME=/srv/sites/shop_example\n",
		"carriage return":        "DOMAIN=shop.example\r\nHOME=/srv/sites/shop_example\n",
		"another home":           "DOMAIN=shop.example\nHOME=/srv/sites/shop_other\n",
		"a home with a link":     "DOMAIN=shop.example\nHOME=/srv/sites/shop_example/../x\n",
		"DOMAIN twice":           good + "DOMAIN=shop.example\n",
		"HOME twice":             good + "HOME=/srv/sites/shop_example\n",
		"no DOMAIN":              "HOME=/srv/sites/shop_example\n",
		"no HOME":                "DOMAIN=shop.example\n",
		"another domain's vhost": good + "VHOST=/etc/nginx/sites-available/blog.example\n",
		"a vhost elsewhere":      good + "VHOST=/etc/nginx/conf.d/shop.example\n",
		"an empty VHOST":         good + "VHOST=\n",
		"VHOST twice":            good + "VHOST=/etc/nginx/sites-available/shop.example\nVHOST=/etc/nginx/sites-available/shop.example\n",
		"another user's pool":    good + "POOL=/etc/php/8.4/fpm/pool.d/shop_other.conf\n",
		"a pool elsewhere":       good + "POOL=/etc/php/8.4/fpm/conf.d/shop_example.conf\n",
		"a pool with a bad PHP":  good + "POOL=/etc/php/8.40/fpm/pool.d/shop_example.conf\n",
		"a pool with ..":         good + "POOL=/etc/php/../fpm/pool.d/shop_example.conf\n",
		"a pool without .conf":   good + "POOL=/etc/php/8.4/fpm/pool.d/shop_example\n",
		"an empty POOL":          good + "POOL=\n",
		"POOL twice":             good + "POOL=/etc/php/8.4/fpm/pool.d/shop_example.conf\nPOOL=/etc/php/8.3/fpm/pool.d/shop_example.conf\n",
		"another user's cron":    good + "SCHEDULER=/etc/cron.d/site-shop_other\n",
		"a cron file elsewhere":  good + "SCHEDULER=/etc/cron.daily/site-shop_example\n",
		"no site- prefix":        good + "SCHEDULER=/etc/cron.d/shop_example\n",
		"a later cron job":       good + "SCHEDULER=/etc/cron.d/site-shop_example-check\n",
		"an empty SCHEDULER":     good + "SCHEDULER=\n",
		"SCHEDULER twice":        good + "SCHEDULER=/etc/cron.d/site-shop_example\nSCHEDULER=/etc/cron.d/site-shop_example\n",
		"empty":                  "",
		"too large":              good + strings.Repeat("#", MaxSize),
	} {
		if s, err := Parse("shop_example", []byte(text)); err == nil {
			t.Errorf("%s: took %+v", name, s)
		}
	}
}

func TestFormatParses(t *testing.T) {
	s := Site{Domain: "shop.example"}
	text := s.Format("shop_example")
	if got, err := Parse("shop_example", text); err != nil || got != s || !strings.HasSuffix(string(text), "\nHOME=/srv/sites/shop_example\n") {
		t.Fatalf("got %+v, %v from %q", got, err, text)
	}
	s.VHost = true
	text = s.Format("shop_example")
	if got, err := Parse("shop_example", text); err != nil || got != s || !strings.HasSuffix(string(text), "\nVHOST=/etc/nginx/sites-available/shop.example\n") {
		t.Fatalf("with VHOST: got %+v, %v from %q", got, err, text)
	}
	s.PHP = "8.4"
	text = s.Format("shop_example")
	if got, err := Parse("shop_example", text); err != nil || got != s || !strings.HasSuffix(string(text), "\nPOOL=/etc/php/8.4/fpm/pool.d/shop_example.conf\n") {
		t.Fatalf("with POOL: got %+v, %v from %q", got, err, text)
	}
	s.Scheduler = true
	text = s.Format("shop_example")
	if got, err := Parse("shop_example", text); err != nil || got != s || !strings.HasSuffix(string(text), "\nSCHEDULER=/etc/cron.d/site-shop_example\n") {
		t.Fatalf("with SCHEDULER: got %+v, %v from %q", got, err, text)
	}
}

// config makes a trusted config folder, with a list folder when list.
func config(t *testing.T, list bool) *trust.Dir {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "eehelper")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if list {
		if err := os.Mkdir(filepath.Join(dir, Folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	d, err := trust.Open(dir, uid)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func open(t *testing.T, c *trust.Dir, create bool) *List {
	t.Helper()
	l, err := Open(c, create)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func TestOpenMakesTheFolder(t *testing.T) {
	c := config(t, false)
	if _, err := Open(c, false); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("without create: %v", err)
	}
	open(t, c, true)
	fi, err := os.Lstat(filepath.Join(c.Path(), Folder))
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o755 {
		t.Fatalf("got %v, %v", fi, err)
	}
}

func TestWriteReadRemove(t *testing.T) {
	c := config(t, true)
	l := open(t, c, false)
	s := Site{Domain: "shop.example"}
	if err := l.Write("shop_example", s); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(filepath.Join(c.Path(), Folder, "shop_example"))
	if err != nil || fi.Mode() != 0o644 {
		t.Fatalf("got %v, %v", fi, err)
	}
	if got, err := l.Read("shop_example"); err != nil || got != s {
		t.Fatalf("read %+v, %v", got, err)
	}
	if err := l.Remove("shop_example"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Read("shop_example"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("after remove: %v", err)
	}
}

func TestNotASiteUser(t *testing.T) {
	l := open(t, config(t, true), false)
	for _, user := range []string{"", "root", ".lock", "../x", "shop_example/x"} {
		if _, err := l.Read(user); err == nil {
			t.Errorf("read %q", user)
		}
		if err := l.Write(user, Site{Domain: "a.example"}); err == nil {
			t.Errorf("wrote %q", user)
		}
	}
}

func writeFile(t *testing.T, c *trust.Dir, name, text string, mode fs.FileMode) {
	t.Helper()
	path := filepath.Join(c.Path(), Folder, name)
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestAll(t *testing.T) {
	c := config(t, true)
	l := open(t, c, false)
	writeFile(t, c, "shop_example", good, 0o644)
	writeFile(t, c, "blog_example", "DOMAIN=blog.example\nHOME=/srv/sites/blog_example\n", 0o644)
	writeFile(t, c, ".shop_example.tmp-0123", "half", 0o600)
	unlock, err := l.Lock()
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	all, err := l.All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all["shop_example"].Domain != "shop.example" || all["blog_example"].Domain != "blog.example" {
		t.Fatalf("got %+v", all)
	}
}

// TestOwner: the one user a domain is listed for, none, or damage when two
// users list it.
func TestOwner(t *testing.T) {
	c := config(t, true)
	l := open(t, c, false)
	writeFile(t, c, "shop_example", good, 0o644)
	writeFile(t, c, "blog_example", "DOMAIN=blog.example\nHOME=/srv/sites/blog_example\n", 0o644)
	if user, s, err := l.Owner("shop.example"); err != nil || user != "shop_example" || s.Domain != "shop.example" {
		t.Fatalf("got %q, %+v, %v", user, s, err)
	}
	if user, _, err := l.Owner("other.example"); err != nil || user != "" {
		t.Fatalf("not listed: got %q, %v", user, err)
	}
	writeFile(t, c, "shop_other", "DOMAIN=shop.example\nHOME=/srv/sites/shop_other\n", 0o644)
	if user, _, err := l.Owner("shop.example"); err == nil {
		t.Fatalf("listed twice: got %q", user)
	}
}

// TestAllRefused: one file that doesn't read stops every lookup.
func TestAllRefused(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T, c *trust.Dir){
		"a bad line": func(t *testing.T, c *trust.Dir) { writeFile(t, c, "blog_example", "DOMAIN=blog.example\nX=1\n", 0o644) },
		"writable by others": func(t *testing.T, c *trust.Dir) {
			writeFile(t, c, "blog_example", "DOMAIN=blog.example\nHOME=/srv/sites/blog_example\n", 0o666)
		},
		"a link": func(t *testing.T, c *trust.Dir) {
			if err := os.Symlink("shop_example", filepath.Join(c.Path(), Folder, "blog_example")); err != nil {
				t.Fatal(err)
			}
		},
		"not a site user's name": func(t *testing.T, c *trust.Dir) { writeFile(t, c, "shop_example~", good, 0o644) },
		"a folder": func(t *testing.T, c *trust.Dir) {
			if err := os.Mkdir(filepath.Join(c.Path(), Folder, "blog_example"), 0o755); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := config(t, true)
			writeFile(t, c, "shop_example", good, 0o644)
			setup(t, c)
			if all, err := open(t, c, false).All(); err == nil {
				t.Fatalf("took %+v", all)
			}
		})
	}
}

func TestUntrustedFolder(t *testing.T) {
	c := config(t, true)
	if err := os.Chmod(filepath.Join(c.Path(), Folder), 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(c, false); err == nil {
		t.Fatal("opened a list folder others can write")
	}
	if _, err := Open(c, true); err == nil {
		t.Fatal("opened a list folder others can write, with create")
	}
}

// TestLockWaits: a second writer waits until the first unlocks.
func TestLockWaits(t *testing.T) {
	c := config(t, true)
	first, second := open(t, c, false), open(t, c, false)
	unlock, err := first.Lock()
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan error, 1)
	go func() {
		unlock2, err := second.Lock()
		if err == nil {
			unlock2()
		}
		got <- err
	}()
	select {
	case err := <-got:
		t.Fatalf("the second writer did not wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	unlock()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the second writer still waits after the unlock")
	}
}

// TestLockRefusesALink: the lock file is a regular file, never a link.
func TestLockRefusesALink(t *testing.T) {
	c := config(t, true)
	writeFile(t, c, "shop_example", good, 0o644)
	if err := os.Symlink("shop_example", filepath.Join(c.Path(), Folder, lockName)); err != nil {
		t.Fatal(err)
	}
	if unlock, err := open(t, c, false).Lock(); err == nil {
		unlock()
		t.Fatal("locked through a link")
	}
}
