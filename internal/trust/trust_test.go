package trust

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

var uid = os.Geteuid()

// folder makes a trusted folder with one file, f, in it.
func folder(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "etc")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "f"), "content\n", 0o644)
	return dir
}

func write(t *testing.T, path, text string, mode fs.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func open(t *testing.T, dir string) *Dir {
	t.Helper()
	d, err := Open(dir, uid)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

// entries lists the names in dir.
func entries(t *testing.T, dir string) []string {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range list {
		names = append(names, e.Name())
	}
	return names
}

func TestReadTrustedFile(t *testing.T) {
	d := open(t, folder(t))
	data, err := d.ReadFile("f", 100)
	if err != nil || string(data) != "content\n" {
		t.Fatalf("got %q, %v", data, err)
	}
}

func TestFolderRefused(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T, dir string) string{
		"a link": func(t *testing.T, dir string) string {
			link := dir + "-link"
			if err := os.Symlink(dir, link); err != nil {
				t.Fatal(err)
			}
			return link
		},
		"writable by group":  chmod(0o775),
		"writable by others": chmod(0o757),
		"a file": func(t *testing.T, dir string) string {
			return filepath.Join(dir, "f")
		},
	} {
		t.Run(name, func(t *testing.T) {
			path := setup(t, folder(t))
			if d, err := Open(path, uid); err == nil {
				d.Close()
				t.Fatal("opened")
			}
		})
	}
}

func chmod(mode fs.FileMode) func(t *testing.T, dir string) string {
	return func(t *testing.T, dir string) string {
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
		return dir
	}
}

// TestFolderPathNotClean: "link/" and "link/." would get past the link check.
func TestFolderPathNotClean(t *testing.T) {
	dir := folder(t)
	link := dir + "-link"
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{link + "/", link + "/.", dir + "/", dir + "/.", dir + "/../etc", "etc"} {
		if d, err := Open(path, uid); err == nil {
			d.Close()
			t.Errorf("opened %q", path)
		}
	}
}

func TestFolderWrongOwner(t *testing.T) {
	if d, err := Open(folder(t), uid+1); err == nil || !strings.Contains(err.Error(), "wrong owner") {
		if d != nil {
			d.Close()
		}
		t.Fatalf("got %v, want wrong owner", err)
	}
}

func TestFolderMissing(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "none"), uid); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("got %v, want not exist", err)
	}
}

func TestFileRefused(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T, dir string){
		"a link to a trusted file": func(t *testing.T, dir string) {
			write(t, filepath.Join(dir, "g"), "other\n", 0o644)
			os.Remove(filepath.Join(dir, "f"))
			if err := os.Symlink("g", filepath.Join(dir, "f")); err != nil {
				t.Fatal(err)
			}
		},
		"writable by group":  func(t *testing.T, dir string) { os.Chmod(filepath.Join(dir, "f"), 0o664) },
		"writable by others": func(t *testing.T, dir string) { os.Chmod(filepath.Join(dir, "f"), 0o646) },
		"a folder": func(t *testing.T, dir string) {
			os.Remove(filepath.Join(dir, "f"))
			os.Mkdir(filepath.Join(dir, "f"), 0o755)
		},
		// A fifo would block the open: it is refused before.
		"a fifo": func(t *testing.T, dir string) {
			os.Remove(filepath.Join(dir, "f"))
			if err := syscall.Mkfifo(filepath.Join(dir, "f"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"missing": func(t *testing.T, dir string) { os.Remove(filepath.Join(dir, "f")) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := folder(t)
			setup(t, dir)
			d := open(t, dir)
			done := make(chan error, 1)
			go func() {
				_, err := d.ReadFile("f", 100)
				done <- err
			}()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("read")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the read blocked")
			}
		})
	}
}

func TestFileNames(t *testing.T) {
	d := open(t, folder(t))
	for _, name := range []string{"", ".", "..", "../f", "sub/f", "/f", "f\x00"} {
		if _, err := d.ReadFile(name, 100); err == nil {
			t.Errorf("read %q", name)
		}
		if err := d.WriteFile(name, nil, 0o644); err == nil {
			t.Errorf("wrote %q", name)
		}
	}
}

func TestFileTooLarge(t *testing.T) {
	d := open(t, folder(t))
	if _, err := d.ReadFile("f", 7); err == nil {
		t.Fatal("read 8 bytes with a cap of 7")
	}
	if data, err := d.ReadFile("f", 8); err != nil || len(data) != 8 {
		t.Fatalf("a file of exactly the cap: %q, %v", data, err)
	}
}

// TestReadPrivate: only mode 600 reads; readable by group or others, or
// with more bits, is refused.
func TestReadPrivate(t *testing.T) {
	dir := folder(t)
	d := open(t, dir)
	f := filepath.Join(dir, "f")
	for mode, ok := range map[fs.FileMode]bool{0o600: true, 0o400: false, 0o640: false, 0o604: false, 0o644: false, 0o700: false} {
		if err := os.Chmod(f, mode); err != nil {
			t.Fatal(err)
		}
		data, err := d.ReadPrivate("f", 100)
		if ok != (err == nil) || ok && string(data) != "content\n" {
			t.Errorf("mode %#o: %q, %v", mode, data, err)
		}
	}
}

func TestCheckOwner(t *testing.T) {
	dir := folder(t)
	for _, c := range []struct {
		path string
		dir  bool
	}{{dir, true}, {filepath.Join(dir, "f"), false}} {
		fi, err := os.Lstat(c.path)
		if err != nil {
			t.Fatal(err)
		}
		if err := closed(fi, uid, c.dir); err != nil {
			t.Errorf("%s: %v", c.path, err)
		}
		if err := closed(fi, uid+1, c.dir); err == nil || err.Error() != "wrong owner" {
			t.Errorf("%s with another owner: %v", c.path, err)
		}
	}
}

func TestWriteReplacesWhole(t *testing.T) {
	dir := folder(t)
	d := open(t, dir)
	if err := d.WriteFile("f", []byte("new"), 0o640); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "f"))
	if err != nil || string(data) != "new" {
		t.Fatalf("got %q, %v", data, err)
	}
	fi, err := os.Lstat(filepath.Join(dir, "f"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode() != 0o640 {
		t.Errorf("mode %v, want 0640", fi.Mode())
	}
	if st := fi.Sys().(*syscall.Stat_t); int(st.Uid) != uid {
		t.Errorf("owner %d, want %d", st.Uid, uid)
	}
	if got := entries(t, dir); len(got) != 1 || got[0] != "f" {
		t.Errorf("folder holds %q, want only f", got)
	}
}

func TestWriteNewFile(t *testing.T) {
	dir := folder(t)
	d := open(t, dir)
	if err := d.WriteFile("g", []byte("g\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := d.ReadFile("g", 100); err != nil || string(data) != "g\n" {
		t.Fatalf("got %q, %v", data, err)
	}
}

func TestWriteRefused(t *testing.T) {
	for name, c := range map[string]struct {
		setup func(t *testing.T, dir string)
		mode  fs.FileMode
	}{
		"a link target": {func(t *testing.T, dir string) {
			if err := os.Symlink("f", filepath.Join(dir, "g")); err != nil {
				t.Fatal(err)
			}
		}, 0o644},
		"a folder target":    {func(t *testing.T, dir string) { os.Mkdir(filepath.Join(dir, "g"), 0o755) }, 0o644},
		"writable by group":  {func(*testing.T, string) {}, 0o664},
		"writable by others": {func(*testing.T, string) {}, 0o646},
		"setuid":             {func(*testing.T, string) {}, 0o755 | fs.ModeSetuid},
	} {
		t.Run(name, func(t *testing.T) {
			dir := folder(t)
			c.setup(t, dir)
			before := entries(t, dir)
			d := open(t, dir)
			if err := d.WriteFile("g", []byte("new"), c.mode); err == nil {
				t.Fatal("wrote")
			}
			if data, _ := os.ReadFile(filepath.Join(dir, "f")); string(data) != "content\n" {
				t.Errorf("f changed: %q", data)
			}
			if after := entries(t, dir); strings.Join(after, " ") != strings.Join(before, " ") {
				t.Errorf("folder holds %q, was %q", after, before)
			}
		})
	}
}

// TestWriteFailureLeavesNoTempFile: the owner can't be set to another user,
// so the write fails after the temp file was made.
func TestWriteFailureLeavesNoTempFile(t *testing.T) {
	if uid == 0 {
		t.Skip("root may give a file to anyone")
	}
	dir := folder(t)
	d := open(t, dir)
	d.uid = uid + 1
	if err := d.WriteFile("f", []byte("new"), 0o644); err == nil {
		t.Fatal("wrote a file for another user")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "f")); string(data) != "content\n" {
		t.Errorf("f changed: %q", data)
	}
	if got := entries(t, dir); len(got) != 1 {
		t.Errorf("folder holds %q, want only f", got)
	}
}

func TestSub(t *testing.T) {
	dir := folder(t)
	d := open(t, dir)
	sub, err := d.Sub("sites", true)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	fi, err := os.Lstat(filepath.Join(dir, "sites"))
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o755 || sub.Path() != filepath.Join(dir, "sites") {
		t.Fatalf("got %v, %v, path %s", fi, err, sub.Path())
	}
	// There already: opened as it is.
	again, err := d.Sub("sites", true)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
	if _, err := d.Sub("none", false); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a missing folder without create: %v", err)
	}
}

func TestSubRefused(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T, dir string){
		"a link": func(t *testing.T, dir string) {
			os.Mkdir(filepath.Join(dir, "real"), 0o755)
			if err := os.Symlink("real", filepath.Join(dir, "sites")); err != nil {
				t.Fatal(err)
			}
		},
		"writable by others": func(t *testing.T, dir string) {
			os.Mkdir(filepath.Join(dir, "sites"), 0o755)
			os.Chmod(filepath.Join(dir, "sites"), 0o757)
		},
		"a file": func(t *testing.T, dir string) { write(t, filepath.Join(dir, "sites"), "", 0o644) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := folder(t)
			setup(t, dir)
			for _, create := range []bool{false, true} {
				if sub, err := open(t, dir).Sub("sites", create); err == nil {
					sub.Close()
					t.Errorf("create %v: opened", create)
				}
			}
		})
	}
}

// TestSetGroup: the folder held open gets the group and the mode, and stays
// trusted. A mode that lets the group or others write is refused.
func TestSetGroup(t *testing.T) {
	dir := folder(t)
	d := open(t, dir)
	if err := d.SetGroup(os.Getegid(), 0o750); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st := fi.Sys().(*syscall.Stat_t); fi.Mode().Perm() != 0o750 || int(st.Gid) != os.Getegid() || int(st.Uid) != uid {
		t.Fatalf("got %v, owner %d, group %d", fi.Mode(), st.Uid, st.Gid)
	}
	open(t, dir)
	for _, mode := range []fs.FileMode{0o770, 0o757, fs.ModeSetgid | 0o750} {
		if err := d.SetGroup(os.Getegid(), mode); err == nil {
			t.Errorf("took mode %#o", mode)
		}
	}
	if fi, err := os.Lstat(dir); err != nil || fi.Mode().Perm() != 0o750 {
		t.Fatalf("got %v, %v", fi, err)
	}
}

// TestFolder: any owner and mode, but no link and a folder.
func TestFolder(t *testing.T) {
	dir := folder(t)
	if err := os.Mkdir(filepath.Join(dir, "home"), 0o777); err != nil {
		t.Fatal(err)
	}
	os.Chmod(filepath.Join(dir, "home"), 0o777)
	if err := os.Symlink("home", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	d := open(t, dir)
	home, err := d.Folder("home")
	if err != nil {
		t.Fatal(err)
	}
	// A folder in it, through the Root it gave.
	if err := os.Mkdir(filepath.Join(dir, "home", "site"), 0o755); err != nil {
		t.Fatal(err)
	}
	site, err := Folder(home, "site")
	if err != nil {
		t.Fatal(err)
	}
	site.Close()
	home.Close()
	for _, name := range []string{"link", "f", "none", "..", "home/site", ""} {
		if r, err := d.Folder(name); err == nil {
			r.Close()
			t.Errorf("opened %q", name)
		}
	}
}

func TestNamesAndRemove(t *testing.T) {
	dir := folder(t)
	write(t, filepath.Join(dir, "b"), "", 0o644)
	d := open(t, dir)
	if names, err := d.Names(); err != nil || strings.Join(names, " ") != "b f" {
		t.Fatalf("got %q, %v", names, err)
	}
	if err := d.Remove("b"); err != nil {
		t.Fatal(err)
	}
	if names, err := d.Names(); err != nil || strings.Join(names, " ") != "f" {
		t.Fatalf("got %q, %v", names, err)
	}
	if err := d.Remove("../f"); err == nil {
		t.Fatal("removed a path")
	}
}

// TestLockRefused: a link or a fifo is never opened as the lock.
func TestLockRefused(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T, dir string){
		"a link": func(t *testing.T, dir string) {
			if err := os.Symlink("f", filepath.Join(dir, ".lock")); err != nil {
				t.Fatal(err)
			}
		},
		"a fifo": func(t *testing.T, dir string) {
			if err := syscall.Mkfifo(filepath.Join(dir, ".lock"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"a folder": func(t *testing.T, dir string) { os.Mkdir(filepath.Join(dir, ".lock"), 0o700) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := folder(t)
			setup(t, dir)
			if unlock, err := open(t, dir).Lock(".lock"); err == nil {
				unlock()
				t.Fatal("locked")
			}
		})
	}
}

// TestSymlink: a new link, a link replaced, and no temp link left.
func TestSymlink(t *testing.T) {
	dir := folder(t)
	d := open(t, dir)
	for _, target := range []string{"/a/b", "/c/d"} {
		if err := d.Symlink(target, "l"); err != nil {
			t.Fatal(err)
		}
		if got, err := d.Readlink("l"); err != nil || got != target {
			t.Fatalf("got %q, %v", got, err)
		}
		if got := entries(t, dir); len(got) != 2 {
			t.Fatalf("left %q", got)
		}
	}
}

// TestSymlinkRefused: a file, a folder or a path is never replaced by a
// link, and no temp link stays.
func TestSymlinkRefused(t *testing.T) {
	dir := folder(t)
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	d := open(t, dir)
	for _, name := range []string{"f", "sub", "sub/l", "..", ""} {
		if err := d.Symlink("/a/b", name); err == nil {
			t.Errorf("%q: replaced", name)
		}
	}
	if got := entries(t, dir); len(got) != 2 {
		t.Fatalf("left %q", got)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "f")); err != nil || string(data) != "content\n" {
		t.Fatalf("f: %q, %v", data, err)
	}
}

// TestCheckFile: a trusted file passes; a missing one, a link, a folder and
// a file others can write don't.
func TestCheckFile(t *testing.T) {
	dir := folder(t)
	write(t, filepath.Join(dir, "open"), "", 0o666)
	if err := os.Symlink("f", filepath.Join(dir, "l")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	d := open(t, dir)
	if err := d.CheckFile("f"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"missing", "open", "l", "sub", "../etc/f"} {
		if err := d.CheckFile(name); err == nil {
			t.Errorf("%q: passed", name)
		}
	}
}
