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
	"slices"
	"strings"

	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/nginx"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/sites"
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
	if err := siteuser.CheckName(env, user); err != nil {
		return err
	}
	list, done, err := lockList(env, siteuser.NotListed(user))
	if err != nil {
		return err
	}
	defer done()
	owner, _, err := listed(list, domain)
	if err != nil {
		return err
	}
	if owner != user {
		return refusal.New("%s is listed for site user %s, not %s", domain, owner, user)
	}
	s, err := siteuser.Listed(env, list, user)
	if err != nil {
		return err
	}
	if err := checkLogs(env); err != nil {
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
// D-30: the vhost file must be there. The link is made under a temp name and
// renamed into place, so it is never half there.
func Enable(env Env, domain string) error {
	list, done, err := lockList(env, notListed(domain))
	if err != nil {
		return err
	}
	defer done()
	if _, _, err := listed(list, domain); err != nil {
		return err
	}
	if err := checkLogs(env); err != nil {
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
	if err := f.available.CheckFile(domain); err != nil {
		return refusal.New("no vhost for %s to enable: %v", domain, err)
	}
	if err := f.enabled.Symlink(f.target(domain), domain); err != nil {
		return err
	}
	_, err = fmt.Fprintf(env.Stdout, "enabled: vhost %s\n", domain)
	return err
}

// Disable takes the vhost of domain out of sites-enabled.
//
// D-30: only the link goes. The vhost file stays.
func Disable(env Env, domain string) error {
	list, done, err := lockList(env, notListed(domain))
	if err != nil {
		return err
	}
	defer done()
	if _, _, err := listed(list, domain); err != nil {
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
	list, done, err := lockList(env, notListed(domain))
	if err != nil {
		return err
	}
	defer done()
	user, s, err := listed(list, domain)
	if err != nil {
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

// notListed is the refusal for a domain that isn't on the site list.
func notListed(domain string) error {
	return refusal.New("%s is not on the site list", domain)
}

// lockList opens the site list and waits for its lock. done drops the lock
// and closes the list. No list folder is the refusal none: nothing is listed.
func lockList(env Env, none error) (list *sites.List, done func(), err error) {
	list, err = siteuser.OpenList(env.System, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, none
	}
	if err != nil {
		return nil, nil, refusal.New("site list: %v", err)
	}
	unlock, err := list.Lock()
	if err != nil {
		list.Close()
		return nil, nil, refusal.New("site list: %v", err)
	}
	return list, func() { unlock(); list.Close() }, nil
}

// listed returns the site user domain is listed for, and its site. A domain
// listed for two users is damage, and refused: only root writes the list.
func listed(list *sites.List, domain string) (string, sites.Site, error) {
	all, err := list.All()
	if err != nil {
		return "", sites.Site{}, refusal.New("site list: %v", err)
	}
	var found []string
	for user, s := range all {
		if s.Domain == domain {
			found = append(found, user)
		}
	}
	switch len(found) {
	case 0:
		return "", sites.Site{}, notListed(domain)
	case 1:
		return found[0], all[found[0]], nil
	}
	slices.Sort(found)
	return "", sites.Site{}, refusal.New("%s is listed for more than one site user: %s", domain, strings.Join(found, ", "))
}

// checkLogs refuses when nginx's log folder isn't a trusted folder.
//
// D-29: nginx opens the vhost's logs as root. Whoever owns the folder could
// swap a log for a link, so it is root's alone, not nginx's user's either.
func checkLogs(env Env) error {
	logs, err := trust.Open(env.System.NginxLogs, env.System.UID)
	if err != nil {
		return refusal.New("nginx's log folder: %v", err)
	}
	return logs.Close()
}

// folders are nginx's two vhost folders, held open and checked (D-13).
type folders struct {
	available, enabled *trust.Dir
}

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

// target is where the link of domain points: its vhost file.
func (f *folders) target(domain string) string {
	return filepath.Join(f.available.Path(), domain)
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
	if target != f.target(domain) {
		return false, refusal.New("%s points to %s, not to its vhost, refusing", at, target)
	}
	return true, nil
}

// written reports whether sites-available has the vhost file of domain. One
// that is there but no regular file is refused.
func (f *folders) written(domain string) (bool, error) {
	fi, err := f.available.Lstat(domain)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, refusal.Of(err)
	}
	if !fi.Mode().IsRegular() {
		return false, refusal.New("%s is not a regular file, refusing", filepath.Join(f.available.Path(), domain))
	}
	return true, nil
}
