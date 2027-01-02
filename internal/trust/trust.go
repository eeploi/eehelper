// Package trust opens the folders and files root may trust, and writes files
// in them, through os.Root.
//
// D-13: root reads only files root alone can change. A trusted folder or file
// is owned by the effective user, is no link, and is not writable by group or
// others. The checks run on what was opened, so it can't change between the
// check and the read.
package trust

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// Dir is a trusted folder, held open.
type Dir struct {
	root *os.Root
	path string
	uid  int
}

// Open opens the folder at path and checks it. uid is who must own it: main
// passes the effective user.
func Open(path string, uid int) (*Dir, error) {
	// A path like "/etc/x/" would make the link check below look through a
	// link at /etc/x.
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, fmt.Errorf("%q: not an absolute, clean path", path)
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	d := &Dir{root, path, uid}
	if err := d.checkSelf(); err != nil {
		root.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return d, nil
}

// checkSelf checks the folder the Dir holds, and that path names it itself,
// not through a link.
func (d *Dir) checkSelf() error {
	opened, err := d.root.Stat(".")
	if err != nil {
		return err
	}
	if err := closed(opened, d.uid, true); err != nil {
		return err
	}
	named, err := os.Lstat(d.path)
	if err != nil {
		return err
	}
	if named.Mode()&fs.ModeSymlink != 0 {
		return errors.New("is a link")
	}
	if !os.SameFile(named, opened) {
		return errors.New("changed while it was opened")
	}
	return nil
}

// Close closes the folder.
func (d *Dir) Close() error { return d.root.Close() }

// Path is the folder's path.
func (d *Dir) Path() string { return d.path }

// Sub opens the folder name in d, checked like d. With create, a missing one
// is made first: mode 755, owned by d's user.
func (d *Dir) Sub(name string, create bool) (*Dir, error) {
	if err := fileName(name); err != nil {
		return nil, err
	}
	at := filepath.Join(d.path, name)
	if create {
		err := d.root.Mkdir(name, 0o755)
		if err == nil {
			// Made just now, in a folder only d's user can change.
			err = d.root.Lchown(name, d.uid, -1)
			if err == nil {
				err = d.root.Chmod(name, 0o755)
			}
		}
		if err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	root, fi, err := openFolder(d.root, name)
	if err != nil {
		return nil, err
	}
	if err := closed(fi, d.uid, true); err != nil {
		root.Close()
		return nil, fmt.Errorf("%s: %w", at, err)
	}
	return &Dir{root, at, d.uid}, nil
}

// SetGroup gives the folder d, held open, to the group gid, with mode. The
// owner stays d's user. A mode that lets group or others write is refused,
// so d stays trusted.
func (d *Dir) SetGroup(gid int, mode fs.FileMode) error {
	if mode&^0o755 != 0 {
		return fmt.Errorf("%s: mode %#o: only 755 and less", d.path, mode)
	}
	if err := d.root.Chown(".", d.uid, gid); err != nil {
		return err
	}
	return d.root.Chmod(".", mode)
}

// Folder opens the folder name in parent as a new os.Root. The folder is no
// link, and it is the one name named when it was checked. Its owner and mode
// are the caller's to check: a site user's folders are opened this way too.
//
// D-13: a swap between the check and the open is refused.
func Folder(parent *os.Root, name string) (*os.Root, error) {
	root, _, err := openFolder(parent, name)
	return root, err
}

// openFolder is Folder, and also returns what it opened.
func openFolder(parent *os.Root, name string) (*os.Root, fs.FileInfo, error) {
	if err := fileName(name); err != nil {
		return nil, nil, err
	}
	at := filepath.Join(parent.Name(), name)
	named, err := parent.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if named.Mode()&fs.ModeSymlink != 0 {
		return nil, nil, fmt.Errorf("%s: is a link", at)
	}
	if !named.IsDir() {
		return nil, nil, fmt.Errorf("%s: not a folder", at)
	}
	root, err := parent.OpenRoot(name)
	if err != nil {
		return nil, nil, err
	}
	opened, err := root.Stat(".")
	if err == nil && !os.SameFile(named, opened) {
		err = fmt.Errorf("%s: changed while it was opened", at)
	}
	if err != nil {
		root.Close()
		return nil, nil, err
	}
	return root, opened, nil
}

// Folder opens the folder name in d as Folder does: no link, owner and mode
// not checked.
func (d *Dir) Folder(name string) (*os.Root, error) {
	return Folder(d.root, name)
}

// Lstat describes name in d, a link as itself.
func (d *Dir) Lstat(name string) (fs.FileInfo, error) {
	if err := fileName(name); err != nil {
		return nil, err
	}
	return d.root.Lstat(name)
}

// Names lists the names in d, sorted.
func (d *Dir) Names() ([]string, error) {
	f, err := d.root.Open(".")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	return names, nil
}

// Remove removes the file name from d.
func (d *Dir) Remove(name string) error {
	if err := fileName(name); err != nil {
		return err
	}
	return d.root.Remove(name)
}

// Lock takes an exclusive lock on the file name in d, made when missing, and
// waits for it. The lock holds until unlock is called, once or more, or the
// process ends.
func (d *Dir) Lock(name string) (unlock func(), err error) {
	if err := fileName(name); err != nil {
		return nil, err
	}
	at := filepath.Join(d.path, name)
	if _, err := d.Regular(name); err != nil {
		return nil, err
	}
	f, err := d.root.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err == nil && !fi.Mode().IsRegular() {
		err = fmt.Errorf("%s: not a regular file", at)
	}
	if err == nil {
		err = flock(f)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// flock waits for an exclusive lock on f. Closing f drops it.
func flock(f *os.File) error {
	conn, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var lerr error
	err = conn.Control(func(fd uintptr) {
		for {
			lerr = syscall.Flock(int(fd), syscall.LOCK_EX)
			if lerr != syscall.EINTR {
				return
			}
		}
	})
	if err == nil {
		err = lerr
	}
	return err
}

// openFile opens the file name in d for reading, and checks it. name is one
// file name, no path. It also returns what it opened.
func (d *Dir) openFile(name string) (*os.File, fs.FileInfo, error) {
	// Lstat first: a link, a fifo or a device is refused before it is opened.
	named, err := d.checkFile(name)
	if err != nil {
		return nil, nil, err
	}
	at := filepath.Join(d.path, name)
	f, err := d.root.Open(name)
	if err != nil {
		return nil, nil, err
	}
	opened, err := f.Stat()
	if err == nil {
		err = closed(opened, d.uid, false)
	}
	if err == nil && !os.SameFile(named, opened) {
		err = errors.New("changed while it was opened")
	}
	if err != nil {
		f.Close()
		return nil, nil, fmt.Errorf("%s: %w", at, err)
	}
	return f, opened, nil
}

// ReadFile reads the file name in the folder at path, both checked as Open
// and Dir.ReadFile do.
func ReadFile(path string, uid int, name string, max int64) ([]byte, error) {
	d, err := Open(path, uid)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	return d.ReadFile(name, max)
}

// ReadFile reads the file name in d, checked as openFile does, and refuses
// one larger than max bytes.
func (d *Dir) ReadFile(name string, max int64) ([]byte, error) {
	return d.readFile(name, max, false)
}

// ReadPrivate reads the file name in d as ReadFile does, and refuses it
// unless its mode is exactly 600: only its owner may read it.
func (d *Dir) ReadPrivate(name string, max int64) ([]byte, error) {
	return d.readFile(name, max, true)
}

func (d *Dir) readFile(name string, max int64, private bool) ([]byte, error) {
	f, fi, err := d.openFile(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if private {
		if fi.Mode() != 0o600 {
			return nil, fmt.Errorf("%s: mode %s, not -rw-------", filepath.Join(d.path, name), fi.Mode())
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("%s: larger than %d bytes", filepath.Join(d.path, name), max)
	}
	return data, nil
}

// WriteFile replaces the file name in d with data, whole.
//
// D-15: a temp file in the same folder, mode set, owned by the effective user,
// synced, then renamed over the target. The temp file is 600 before data goes
// in, so a private file is private from its first byte. A target that is
// there must be a regular file: a link, a folder or anything else is refused.
// After a failure no temp file stays.
func (d *Dir) WriteFile(name string, data []byte, mode fs.FileMode) (err error) {
	if err := fileName(name); err != nil {
		return err
	}
	at := filepath.Join(d.path, name)
	if mode&^0o755 != 0 {
		return fmt.Errorf("%s: mode %#o: only 755 and less", at, mode)
	}
	if _, err := d.Regular(name); err != nil {
		return err
	}
	tmp := tempName(name)
	f, err := d.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			d.root.Remove(tmp)
		}
	}()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Chmod(mode); err != nil {
		return err
	}
	if err = f.Chown(d.uid, -1); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return d.root.Rename(tmp, name)
}

// tempName is the name a write uses before its rename to name. It starts
// with a dot, so nginx's and the site list's * skip it.
func tempName(name string) string { return "." + name + ".tmp-" + rand.Text() }

// Symlink makes name in d a link to target, whole.
//
// D-15: a link under a temp name, owned by d's user, renamed over name. A
// name that is there must be a link: a file, a folder or anything else is
// refused.
func (d *Dir) Symlink(target, name string) (err error) {
	if err := fileName(name); err != nil {
		return err
	}
	if _, err := d.typeOrMissing(name, fs.ModeSymlink, "a link"); err != nil {
		return err
	}
	tmp := tempName(name)
	if err := d.root.Symlink(target, tmp); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			d.root.Remove(tmp)
		}
	}()
	if err = d.root.Lchown(tmp, d.uid, -1); err != nil {
		return err
	}
	return d.root.Rename(tmp, name)
}

// Readlink reads the link name in d.
func (d *Dir) Readlink(name string) (string, error) {
	if err := fileName(name); err != nil {
		return "", err
	}
	return d.root.Readlink(name)
}

// CheckFile checks the file name in d as openFile does, without opening it:
// a regular file, no link, owned by d's user, not writable by group or
// others.
func (d *Dir) CheckFile(name string) error {
	_, err := d.checkFile(name)
	return err
}

// checkFile is CheckFile, and also returns what it checked.
func (d *Dir) checkFile(name string) (fs.FileInfo, error) {
	fi, err := d.Lstat(name)
	if err != nil {
		return nil, err
	}
	if err := closed(fi, d.uid, false); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(d.path, name), err)
	}
	return fi, nil
}

// Regular reports whether the file name is in d. One that is there but no
// regular file, such as a link, a folder, a fifo or a device, gives an
// error, so a write or a lock refuses it before it is opened.
func (d *Dir) Regular(name string) (bool, error) {
	if err := fileName(name); err != nil {
		return false, err
	}
	return d.typeOrMissing(name, 0, "a regular file")
}

// typeOrMissing reports whether name is in d, and refuses it when it is
// there but not of the type kind, which what names.
func (d *Dir) typeOrMissing(name string, kind fs.FileMode, what string) (bool, error) {
	fi, err := d.root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if fi.Mode().Type() != kind {
		return false, fmt.Errorf("%s: not %s", filepath.Join(d.path, name), what)
	}
	return true, nil
}

// fileName refuses anything but one plain file name.
func fileName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
		return fmt.Errorf("%q: not a file name", name)
	}
	return nil
}

// closed checks one folder or file: its type, its owner, and that group and
// others can't write to it.
func closed(fi fs.FileInfo, uid int, dir bool) error {
	switch {
	case dir && !fi.IsDir():
		return errors.New("not a folder")
	case !dir && !fi.Mode().IsRegular():
		return errors.New("not a regular file")
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || int64(st.Uid) != int64(uid) {
		return errors.New("wrong owner")
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return errors.New("writable by group or others")
	}
	return nil
}
