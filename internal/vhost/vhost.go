// Package vhost holds a site's nginx vhost and its commands: vhost-write,
// vhost-enable, vhost-disable and vhost-remove.
//
// D-26: the vhost is always /etc/nginx/sites-available/<domain>, and the link
// /etc/nginx/sites-enabled/<domain> points to it. /etc/nginx and both folders
// are trusted folders, and every file goes through internal/trust. Each
// command takes only a domain on the site list, and holds the list's lock
// from that check until its change is done. None tests or reloads nginx.
package vhost

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/nginx"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/siteuser"
	"github.com/eeploi/eehelper/internal/trust"
)

// Env is what a command works with.
type Env = cmdenv.Env

// Write writes the vhost of domain, for the site user user and PHP version
// php, whole, and notes it in the site list.
//
// D-27: domain must be the one listed for user, a site user (D-22). The
// file is the one text in the code, 644. The site list gets VHOST.
func Write(env Env, domain, user, php string) error {
	list, owner, s, done, err := siteuser.LockDomain(env.System, domain)
	if err != nil {
		return err
	}
	defer done()
	if owner != user {
		return refusal.New("%s is listed for site user %s, not %s", domain, owner, user)
	}
	if err := siteuser.Check(env, user); err != nil {
		return err
	}
	if err := checkLogs(env, domain); err != nil {
		return err
	}
	f, err := openFolders(env)
	if err != nil {
		return err
	}
	defer f.close()
	if _, err := f.linked(domain); err != nil {
		return err
	}
	if _, err := f.written(domain); err != nil {
		return err
	}
	if err := f.available.WriteFile(domain, Text(domain, user, php), 0o644); err != nil {
		return err
	}
	if !s.VHost {
		s.VHost = true
		if err := list.Write(user, s); err != nil {
			return fmt.Errorf("vhost written, but the site list: %w", err)
		}
	}
	_, err = fmt.Fprintf(env.Stdout, "written: vhost %s for site user %s\n", nginx.VHost(domain), user)
	return err
}

// Enable links the vhost of domain into sites-enabled.
//
// D-30: the site list must have VHOST, and the vhost file must be there. The
// link is made under a temp name and renamed into place, so it is never
// half there. A link that is there stays.
func Enable(env Env, domain string) error {
	_, _, s, done, err := siteuser.LockDomain(env.System, domain)
	if err != nil {
		return err
	}
	defer done()
	if !s.VHost {
		return refusal.New("the site list has no vhost for %s: vhost-write first", domain)
	}
	if err := checkLogs(env, domain); err != nil {
		return err
	}
	f, err := openFolders(env)
	if err != nil {
		return err
	}
	defer f.close()
	linked, err := f.linked(domain)
	if err != nil {
		return err
	}
	if err := f.available.CheckFile(domain); err != nil {
		return refusal.New("no vhost for %s to enable: %v", domain, err)
	}
	if linked {
		_, err := fmt.Fprintf(env.Stdout, "enabled already: vhost %s, nothing changed\n", domain)
		return err
	}
	if err := f.enabled.Symlink(nginx.VHost(domain), domain); err != nil {
		return err
	}
	_, err = fmt.Fprintf(env.Stdout, "enabled: vhost %s\n", domain)
	return err
}

// Disable takes the vhost of domain out of sites-enabled.
//
// D-30: only the link goes. The vhost file stays.
func Disable(env Env, domain string) error {
	_, _, _, done, err := siteuser.LockDomain(env.System, domain)
	if err != nil {
		return err
	}
	defer done()
	f, err := openFolders(env)
	if err != nil {
		return err
	}
	defer f.close()
	linked, err := f.linked(domain)
	if err != nil {
		return err
	}
	if !linked {
		_, err := fmt.Fprintf(env.Stdout, "not enabled: vhost %s, nothing changed\n", domain)
		return err
	}
	if err := f.enabled.Remove(domain); err != nil {
		return err
	}
	_, err = fmt.Fprintf(env.Stdout, "disabled: vhost %s\n", domain)
	return err
}

// Remove takes the vhost of domain away: its link, its file and VHOST in
// the site list.
//
// D-30: every check comes first. Then the link, then the file, then the
// site list, all under the list's lock.
func Remove(env Env, domain string) error {
	list, user, s, done, err := siteuser.LockDomain(env.System, domain)
	if err != nil {
		return err
	}
	defer done()
	f, err := openFolders(env)
	if err != nil {
		return err
	}
	defer f.close()
	linked, err := f.linked(domain)
	if err != nil {
		return err
	}
	written, err := f.written(domain)
	if err != nil {
		return err
	}
	if linked {
		if err := f.enabled.Remove(domain); err != nil {
			return err
		}
	}
	if written {
		if err := f.available.Remove(domain); err != nil {
			return err
		}
	}
	if s.VHost {
		s.VHost = false
		if err := list.Write(user, s); err != nil {
			return fmt.Errorf("vhost removed, but the site list: %w", err)
		}
	}
	_, err = fmt.Fprintf(env.Stdout, "removed: vhost %s\n", domain)
	return err
}

// Enabled reports whether sites-enabled has the link of domain. The caller
// holds the site list's lock. An entry that isn't that link is refused, as
// in every vhost command (D-26).
func Enabled(env Env, domain string) (bool, error) {
	f, err := openFolders(env)
	if err != nil {
		return false, err
	}
	defer f.close()
	return f.linked(domain)
}

// folders are nginx's two vhost folders, held open and checked (D-13).
type folders struct {
	available, enabled *trust.Dir
}

// checkLogs refuses when nginx's log folder isn't a trusted folder, or a log
// the vhost of domain names is there and isn't a regular file.
//
// D-29: nginx opens the vhost's logs as root. Whoever owns the folder could
// swap a log for a link, so it is root's alone, not nginx's user's either.
func checkLogs(env Env, domain string) error {
	dir, err := trust.Open(env.System.NginxLogs, env.System.UID)
	if err != nil {
		return refusal.New("nginx's log folder: %v", err)
	}
	defer dir.Close()
	for _, name := range []string{domain + "-access.log", domain + "-error.log"} {
		if _, err := dir.Regular(name); err != nil {
			return refusal.Of(err)
		}
	}
	return nil
}

// openFolders opens nginx's folder and its two vhost folders.
func openFolders(env Env) (*folders, error) {
	dir, err := trust.Open(env.System.Nginx, env.System.UID)
	if err != nil {
		return nil, refusal.New("nginx's folder: %v", err)
	}
	defer dir.Close()
	available, err := dir.Sub(nginx.Available, false)
	if err != nil {
		return nil, refusal.New("nginx's %s: %v", nginx.Available, err)
	}
	enabled, err := dir.Sub(nginx.Enabled, false)
	if err != nil {
		available.Close()
		return nil, refusal.New("nginx's %s: %v", nginx.Enabled, err)
	}
	return &folders{available, enabled}, nil
}

func (f *folders) close() {
	f.available.Close()
	f.enabled.Close()
}

// linked reports whether sites-enabled has the link of domain.
//
// D-26: an entry that is there and isn't a link to the domain's vhost file
// is refused: a regular file, a folder or a link to anywhere else.
func (f *folders) linked(domain string) (bool, error) {
	at := filepath.Join(f.enabled.Path(), domain)
	fi, err := f.enabled.Lstat(domain)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, refusal.Of(err)
	}
	if fi.Mode()&fs.ModeSymlink == 0 {
		return false, refusal.New("%s is not a link to its vhost, refusing", at)
	}
	target, err := f.enabled.Readlink(domain)
	if err != nil {
		return false, refusal.Of(err)
	}
	if target != nginx.VHost(domain) {
		return false, refusal.New("%s points to %s, not to its vhost, refusing", at, target)
	}
	return true, nil
}

// written reports whether sites-available has the vhost file of domain. One
// that is there but no regular file is refused.
func (f *folders) written(domain string) (bool, error) {
	ok, err := f.available.Regular(domain)
	return ok, refusal.Of(err)
}
