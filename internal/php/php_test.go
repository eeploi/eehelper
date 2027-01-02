package php

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/program/programtest"
	"github.com/eeploi/eehelper/internal/refusal"
)

// newSystem is a test system with PHP-FPM 8.4: /etc/php/8.4/fpm/pool.d and
// php-fpm8.4 in their own folders.
func newSystem(t *testing.T) cmdenv.System {
	t.Helper()
	base := t.TempDir()
	sys := cmdenv.System{UID: os.Geteuid(), PHP: filepath.Join(base, "php"), Sbin: filepath.Join(base, "sbin")}
	for _, dir := range []string{sys.PHP, filepath.Join(sys.PHP, "8.4"), filepath.Join(sys.PHP, "8.4", "fpm"), poolDir(sys), sys.Sbin} {
		mkdir(t, dir)
	}
	if err := os.WriteFile(filepath.Join(sys.Sbin, "php-fpm8.4"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return sys
}

func poolDir(sys cmdenv.System) string { return filepath.Join(sys.PHP, "8.4", "fpm", "pool.d") }

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

var reload84 = program.Program{Path: "/usr/bin/systemctl", Args: []string{"reload", "php8.4-fpm"}}

// TestReload: systemctl reloads that version's PHP-FPM, and what it printed
// comes out on stdout.
func TestReload(t *testing.T) {
	r := &programtest.Runner{Output: []byte("reloaded\n")}
	var out strings.Builder
	if err := Reload(Env{Stdout: &out, Programs: r, System: newSystem(t)}, "8.4"); err != nil {
		t.Fatal(err)
	}
	if len(r.Calls) != 1 || !reflect.DeepEqual(r.Calls[0], reload84) {
		t.Fatalf("ran %+v", r.Calls)
	}
	if out.String() != "reloaded\n" {
		t.Fatalf("printed %q", out.String())
	}
}

// TestReloadFails: systemctl's failure is the command's, not a refusal, and
// what it printed still comes out.
func TestReloadFails(t *testing.T) {
	failed := &program.Error{Path: "/usr/bin/systemctl", How: "exit status 1"}
	r := &programtest.Runner{Output: []byte("php8.4-fpm.service is not active\n"), Err: failed}
	var out strings.Builder
	err := Reload(Env{Stdout: &out, Programs: r, System: newSystem(t)}, "8.4")
	if !errors.Is(err, failed) || refusal.Is(err) {
		t.Fatalf("got %v", err)
	}
	if out.String() != "php8.4-fpm.service is not active\n" {
		t.Fatalf("printed %q", out.String())
	}
}

// TestNotInstalled: without a trusted pool.d and php-fpm, OpenPool and
// Reload refuse, and nothing runs.
func TestNotInstalled(t *testing.T) {
	for _, c := range []struct {
		name    string
		version string
		setup   func(t *testing.T, sys cmdenv.System)
	}{
		{"another version", "8.3", func(*testing.T, cmdenv.System) {}},
		{"no php-fpm", "8.4", func(t *testing.T, sys cmdenv.System) {
			if err := os.Remove(filepath.Join(sys.Sbin, "php-fpm8.4")); err != nil {
				t.Fatal(err)
			}
		}},
		{"php-fpm a folder", "8.4", func(t *testing.T, sys cmdenv.System) {
			if err := os.Remove(filepath.Join(sys.Sbin, "php-fpm8.4")); err != nil {
				t.Fatal(err)
			}
			mkdir(t, filepath.Join(sys.Sbin, "php-fpm8.4"))
		}},
		{"no pool.d", "8.4", func(t *testing.T, sys cmdenv.System) {
			if err := os.Remove(poolDir(sys)); err != nil {
				t.Fatal(err)
			}
		}},
		{"pool.d writable by others", "8.4", func(t *testing.T, sys cmdenv.System) {
			if err := os.Chmod(poolDir(sys), 0o777); err != nil {
				t.Fatal(err)
			}
		}},
		{"pool.d a link", "8.4", func(t *testing.T, sys cmdenv.System) { linkAside(t, poolDir(sys)) }},
		{"fpm a link", "8.4", func(t *testing.T, sys cmdenv.System) { linkAside(t, filepath.Dir(poolDir(sys))) }},
		{"the version's folder writable by group", "8.4", func(t *testing.T, sys cmdenv.System) {
			if err := os.Chmod(filepath.Join(sys.PHP, "8.4"), 0o775); err != nil {
				t.Fatal(err)
			}
		}},
		{"/etc/php a link", "8.4", func(t *testing.T, sys cmdenv.System) { linkAside(t, sys.PHP) }},
	} {
		sys := newSystem(t)
		c.setup(t, sys)
		env := Env{Stdout: &strings.Builder{}, Programs: &programtest.Runner{}, System: sys}
		if dir, err := OpenPool(env, c.version); !refusal.Is(err) {
			if dir != nil {
				dir.Close()
			}
			t.Errorf("%s: OpenPool got %v", c.name, err)
		}
		r := &programtest.Runner{}
		env.Programs = r
		if err := Reload(env, c.version); !refusal.Is(err) || len(r.Calls) != 0 {
			t.Errorf("%s: Reload got %v, ran %+v", c.name, err, r.Calls)
		} else {
			t.Log(err)
		}
	}
}

// linkAside moves the folder at path to path.real and puts a link to it in
// its place.
func linkAside(t *testing.T, path string) {
	t.Helper()
	if err := os.Rename(path, path+".real"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Base(path)+".real", path); err != nil {
		t.Fatal(err)
	}
}
