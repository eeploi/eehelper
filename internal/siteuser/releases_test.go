package siteuser

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/trust"
)

var wantFind = []string{"releases", "-depth",
	"(", "-user", "root", "-o", "-user", "deploy", ")",
	"(", "-type", "d", "-o", "-links", "1", "(", "-type", "f", "-o", "-type", "l", ")", ")",
	"-execdir", "/usr/bin/chown", "-h", "shop_example:", "--", "{}", "+"}

// withSite makes shop_example, its site folder and its releases folder.
func withSite(t *testing.T) (*server, string) {
	s := newServer(t)
	s.addSite("shop_example", "shop.example")
	site := filepath.Join(s.homes(), "shop_example", "shop.example")
	s.mkdir(filepath.Join(site, "releases", "1"))
	return s, site
}

// TestReleasesOwn: the exact find line, started in the site folder.
func TestReleasesOwn(t *testing.T) {
	s, site := withSite(t)
	want, err := os.Stat(site)
	if err != nil {
		t.Fatal(err)
	}
	var dir os.FileInfo
	s.runner.Func = func(p program.Program) ([]byte, error) {
		if p.Dir != nil {
			dir, _ = p.Dir.Stat()
		}
		return []byte("find: said\n"), nil
	}
	if err := ReleasesOwn(s.env(), "shop_example"); err != nil {
		t.Fatal(err)
	}
	if len(s.runner.Calls) != 1 || s.runner.Calls[0].Path != "/usr/bin/find" || !reflect.DeepEqual(s.runner.Calls[0].Args, wantFind) {
		t.Fatalf("ran %+v", s.runner.Calls)
	}
	if p := s.runner.Calls[0]; p.Timeout != 10*time.Minute || p.Stdin != nil || p.Stdout != nil || p.NewSession {
		t.Errorf("options %+v, want a 10 minute limit only", p)
	}
	if dir == nil || !os.SameFile(dir, want) {
		t.Errorf("find starts in %v, want the site folder", dir)
	}
	if s.stdout.String() != "find: said\n" {
		t.Errorf("printed %q", s.stdout.String())
	}
}

// TestReleasesOwnSwapped: the site user swaps the site folder for a link
// after the checks. find still starts in the folder that was checked.
func TestReleasesOwnSwapped(t *testing.T) {
	s, site := withSite(t)
	checked, err := os.Stat(site)
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	s.mkdir(filepath.Join(elsewhere, "releases"))
	var dir os.FileInfo
	s.runner.Func = func(p program.Program) ([]byte, error) {
		if err := os.Rename(site, site+".moved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(elsewhere, site); err != nil {
			t.Fatal(err)
		}
		dir, _ = p.Dir.Stat()
		return nil, nil
	}
	if err := ReleasesOwn(s.env(), "shop_example"); err != nil {
		t.Fatal(err)
	}
	if dir == nil || !os.SameFile(dir, checked) {
		t.Fatalf("find starts in %v, want the checked folder", dir)
	}
}

func TestReleasesOwnRefused(t *testing.T) {
	for name, setup := range map[string]func(s *server, site string){
		"hard link protection off": func(s *server, _ string) { s.write(filepath.Join(s.sys.ProcFS, "protected_hardlinks"), "0\n") },
		"hard link protection unknown": func(s *server, _ string) {
			os.Remove(filepath.Join(s.sys.ProcFS, "protected_hardlinks"))
		},
		"the site folder a link": func(s *server, site string) {
			os.Rename(site, site+".real")
			os.Symlink("shop.example.real", site)
		},
		"the site folder missing": func(s *server, site string) { os.RemoveAll(site) },
		"releases a link": func(s *server, site string) {
			os.Rename(filepath.Join(site, "releases"), filepath.Join(site, "old"))
			os.Symlink("old", filepath.Join(site, "releases"))
		},
		"releases a file": func(s *server, site string) {
			os.RemoveAll(filepath.Join(site, "releases"))
			s.write(filepath.Join(site, "releases"), "")
		},
		"releases missing": func(s *server, site string) { os.RemoveAll(filepath.Join(site, "releases")) },
		"the home a link": func(s *server, site string) {
			home := filepath.Dir(site)
			os.Rename(home, home+".real")
			os.Symlink("shop_example.real", home)
		},
		"the folder of homes others can write": func(s *server, _ string) { os.Chmod(s.homes(), 0o777) },
	} {
		t.Run(name, func(t *testing.T) {
			s, site := withSite(t)
			setup(s, site)
			if err := ReleasesOwn(s.env(), "shop_example"); !isRefusal(err) {
				t.Fatalf("got %v, want a refusal", err)
			}
			if len(s.runner.Calls) != 0 {
				t.Errorf("ran %+v", s.runner.Calls)
			}
		})
	}
}

// TestReleasesOwnFails: find's failure comes back, after what it printed.
func TestReleasesOwnFails(t *testing.T) {
	s, _ := withSite(t)
	failed := &program.Error{Path: "/usr/bin/find", How: "exit status 1"}
	s.runner.Output, s.runner.Err = []byte("find: x\n"), failed
	if err := ReleasesOwn(s.env(), "shop_example"); err != failed {
		t.Fatalf("got %v", err)
	}
	if s.stdout.String() != "find: x\n" {
		t.Errorf("printed %q", s.stdout.String())
	}
}

// TestRealHardlinkProtection: the kernel's setting reads through trust, on
// Linux.
func TestRealHardlinkProtection(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux only")
	}
	proc, err := trust.Open(Real(0).ProcFS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer proc.Close()
	data, err := proc.ReadFile("protected_hardlinks", 16)
	if err != nil || string(data) != "0\n" && string(data) != "1\n" {
		t.Fatalf("got %q, %v", data, err)
	}
}
