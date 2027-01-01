package siteuser

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/eeploi/eehelper/internal/accounts"
	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/sites"
	"github.com/eeploi/eehelper/internal/trust"
)

// Create makes the site user user for domain: its list file, its Linux user
// and its home.
//
// D-23: every check comes before the first change, and refuses. A domain
// listed for another user is refused. A user listed for that domain, with
// its account, changes nothing. A user, group or home of that name that
// isn't listed is refused. Then the list file, then useradd; if useradd
// fails, a list file it wrote goes again. All under the list's lock.
func Create(env Env, user, domain string) error {
	sys := env.System
	nginxUser, err := checkName(env, user)
	if err != nil {
		return refuse(err)
	}
	// D-23: the setup installs acl. Without setfacl the home would stay
	// closed to nginx, so nothing is made.
	if fi, err := os.Stat(sys.Setfacl); err != nil || !fi.Mode().IsRegular() {
		return refusal.New("no %s: the server needs the acl package", setfacl)
	}
	cfg, err := trust.Open(sys.Config, sys.UID)
	if err != nil {
		return refuse(err)
	}
	defer cfg.Close()
	list, err := sites.Open(cfg, true)
	if err != nil {
		return refusal.New("site list: %v", err)
	}
	defer list.Close()
	// D-23: /srv/sites is root's, 755, made when missing.
	srv, err := trust.Open(sys.Srv, sys.UID)
	if err != nil {
		return refuse(err)
	}
	defer srv.Close()
	homes, err := srv.Sub(filepath.Base(sites.HomeRoot), true)
	if err != nil {
		return refuse(err)
	}
	defer homes.Close()

	// D-21: one writer at a time, from the domain check until useradd ended.
	unlock, err := list.Lock()
	if err != nil {
		return refusal.New("site list: %v", err)
	}
	locked := true
	defer func() {
		if locked {
			unlock()
		}
	}()
	all, err := list.All()
	if err != nil {
		return refusal.New("site list: %v", err)
	}
	for other, s := range all {
		if s.Domain == domain && other != user {
			return refusal.New("%s is listed for site user %s", domain, other)
		}
	}
	a, err := accounts.Load(sys.Etc, sys.UID)
	if err != nil {
		return refuse(err)
	}
	if _, ok := a.User(nginxUser); !ok {
		return refusal.New("nginx's user %s is not on this server", nginxUser)
	}
	s, listed := all[user]
	_, hasUser := a.User(user)
	if listed {
		if s.Domain != domain {
			return refusal.New("site user %s is for %s, not %s", user, s.Domain, domain)
		}
		if hasUser {
			if err := checkAccount(a, user); err != nil {
				return refuse(err)
			}
			_, err := fmt.Fprintf(env.Stdout, "exists: site user %s for %s, nothing changed\n", user, domain)
			return err
		}
	}
	// Without its account, a new user or a call that stopped halfway: nothing
	// of that name may be there.
	home := sites.Home(user)
	_, hasGroup := a.Group(user)
	_, err = homes.Lstat(user)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return refuse(err)
	}
	if hasUser || hasGroup || err == nil {
		return refusal.New("%s is there (a user, group or %s) and is not a site user", user, home)
	}

	if !listed {
		if err := list.Write(user, sites.Site{Domain: domain, Home: home}); err != nil {
			return err
		}
	}
	out, err := env.Programs.Run(program.Program{
		Path: useradd,
		Args: []string{"--home-dir", home, "--create-home", "--user-group", "--shell", "/usr/sbin/nologin", user},
	})
	// Only useradd's own failure takes the list file away: a write error
	// comes back with the last line.
	_, _ = env.Stdout.Write(out)
	if err != nil {
		if !listed {
			if rerr := list.Remove(user); rerr != nil {
				return fmt.Errorf("useradd failed: %v; its list file stays: %v", err, rerr)
			}
		}
		return fmt.Errorf("useradd failed, site user %s not made: %w", user, err)
	}
	unlock()
	locked = false

	// What useradd made.
	a, err = accounts.Load(sys.Etc, sys.UID)
	if err == nil {
		err = checkAccount(a, user)
	}
	if err != nil {
		return fmt.Errorf("useradd made %s, but: %w", user, err)
	}
	if err := closeHome(homes, user); err != nil {
		return err
	}
	// D-23: nginx's user may pass through the home, and nothing more.
	out, err = env.Programs.Run(program.Program{
		Path: setfacl,
		Args: []string{"-m", "u:" + nginxUser + ":x", home},
	})
	if err := printOut(env.Stdout, out, err); err != nil {
		return err
	}
	_, err = fmt.Fprintf(env.Stdout, "created: site user %s for %s, home %s\n", user, domain, home)
	return err
}

// closeHome gives the home mode 750, on the folder it opened: no link, and
// in root's folder of homes, where the site user can't swap it.
func closeHome(homes *trust.Dir, user string) error {
	home, _, err := homes.Folder(user)
	if err != nil {
		return err
	}
	defer home.Close()
	f, err := home.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Chmod(0o750)
}
