// Package siteuser holds the site users, one Linux user per site, and their
// commands: site-user-create, run-as and releases-own.
package siteuser

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/eeploi/eehelper/internal/accounts"
	"github.com/eeploi/eehelper/internal/argtype"
	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/config"
	"github.com/eeploi/eehelper/internal/cron"
	"github.com/eeploi/eehelper/internal/nginx"
	"github.com/eeploi/eehelper/internal/php"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/sites"
	"github.com/eeploi/eehelper/internal/supervisor"
	"github.com/eeploi/eehelper/internal/trust"
)

// Env and System are what a command works with, and where it looks.
type (
	Env    = cmdenv.Env
	System = cmdenv.System
)

// The programs the commands run.
const (
	useradd = "/usr/sbin/useradd"
	setfacl = "/usr/bin/setfacl"
	runuser = "/usr/sbin/runuser"
	find    = "/usr/bin/find"
	chown   = "/usr/bin/chown"
)

// Real is the system as it is, for the effective user uid.
func Real(uid int) System {
	return System{
		UID:       uid,
		Config:    config.Dir,
		Etc:       accounts.Dir,
		Nginx:     nginx.Dir,
		NginxLogs: nginx.LogDir,
		Srv:       filepath.Dir(sites.HomeRoot),
		ProcFS:    "/proc/sys/fs",
		Setfacl:   setfacl,
		PHP:       php.Dir,
		Sbin:      php.Sbin,
		Bin:       php.Bin,
		CronD:     cron.Dir,

		Supervisor:     supervisor.Dir,
		SupervisorLogs: supervisor.LogDir,
	}
}

// MinUID is the lowest uid a site user may have: below it are the system's.
const MinUID = 1000

// refuse makes err a refusal.
//
// D-4: a check that fails before anything changed is a refusal, exit 64.
func refuse(err error) error { return refusal.Of(err) }

// openHomes opens the folder of homes, /srv/sites, in the trusted /srv. With
// create, a missing one is made.
func openHomes(sys System, create bool) (*trust.Dir, error) {
	srv, err := trust.Open(sys.Srv, sys.UID)
	if err != nil {
		return nil, err
	}
	defer srv.Close()
	return srv.Sub(filepath.Base(sites.HomeRoot), create)
}

// checkName refuses a name no site user may have, and returns nginx's user.
//
// D-22: argtype.SiteUser's _ rule already keeps out every standard user and
// group. The deploy user and nginx's user and group may have an _, so they
// are refused by name. nginx's come from nginx.conf.
func checkName(env Env, user string) (nginxUser string, err error) {
	if !argtype.SiteUser.Valid(user) {
		return "", refusal.New("%q is not a site user's name", user)
	}
	if env.DeployUser == "" {
		return "", errors.New("no deploy user")
	}
	ngUser, ngGroup, err := nginx.User(env.System.Nginx, env.System.UID)
	if err != nil {
		return "", refusal.New("nginx's user: %v", err)
	}
	switch user {
	case env.DeployUser:
		return "", refusal.New("%s is the deploy user, not a site user", user)
	case ngUser, ngGroup:
		return "", refusal.New("%s is nginx's user or group, not a site user", user)
	}
	return ngUser, nil
}

// checkAccount checks the Linux user of a site user.
//
// D-22: uid 1000 or higher, home /srv/sites/<user>, its own group as its
// group, and in no other group: none lists it, and none shares its group id.
// No other user has its uid, or its group as primary group or as member.
func checkAccount(a accounts.Accounts, user string) error {
	u, ok := a.User(user)
	if !ok {
		return fmt.Errorf("no Linux user %s", user)
	}
	if u.UID < MinUID {
		return fmt.Errorf("%s is a system user (uid %d), not a site user", user, u.UID)
	}
	if u.Home != sites.Home(user) {
		return fmt.Errorf("%s has home %s, not %s", user, u.Home, sites.Home(user))
	}
	g, ok := a.Group(user)
	if !ok || g.GID != u.GID {
		return fmt.Errorf("the group of %s is not its own group %s", user, user)
	}
	// The home is 750: a member of its group could read the whole site.
	for _, m := range g.Members {
		if m != user {
			return fmt.Errorf("the group %s lists %s, not a site user's group", user, m)
		}
	}
	for _, o := range a.Users {
		if o.Name != user && (o.UID == u.UID || o.GID == u.GID) {
			return fmt.Errorf("%s shares its user or group id with %s, not a site user", user, o.Name)
		}
	}
	var other []string
	for _, g := range a.Groups {
		if g.Name != user && (g.GID == u.GID || slices.Contains(g.Members, user)) {
			other = append(other, g.Name)
		}
	}
	if len(other) > 0 {
		return fmt.Errorf("%s is in other groups too (%s), not a site user", user, strings.Join(other, ", "))
	}
	return nil
}

// siteUser checks that user is a site user and returns its site.
//
// D-22: a site user has a name checkName takes, a list file, and an account
// checkAccount takes. Each failed check is a refusal.
func siteUser(env Env, user string) (sites.Site, error) {
	sys := env.System
	if _, err := checkName(env, user); err != nil {
		return sites.Site{}, refuse(err)
	}
	notListed := userNotListed(user)
	list, err := openList(sys, notListed)
	if err != nil {
		return sites.Site{}, err
	}
	defer list.Close()
	s, err := list.Read(user)
	if errors.Is(err, fs.ErrNotExist) {
		return sites.Site{}, notListed
	}
	if err != nil {
		return sites.Site{}, refusal.New("site list: %v", err)
	}
	_, err = loadAccount(env, user)
	return s, err
}

// Account is what Check found for a site user.
type Account struct {
	NginxUser string // nginx's user, as D-22 reads it
	GID       int    // the site user's own group
}

// Check checks the name and the account of user, a site user the caller
// found in the site list (D-22). Each failed check is a refusal.
func Check(env Env, user string) (Account, error) {
	nginxUser, err := checkName(env, user)
	if err != nil {
		return Account{}, refuse(err)
	}
	u, err := loadAccount(env, user)
	if err != nil {
		return Account{}, err
	}
	return Account{NginxUser: nginxUser, GID: int(u.GID)}, nil
}

// loadAccount reads passwd and group, checks the account of user and
// returns it.
func loadAccount(env Env, user string) (accounts.User, error) {
	a, err := accounts.Load(env.System.Etc, env.System.UID)
	if err == nil {
		err = checkAccount(a, user)
	}
	if err != nil {
		return accounts.User{}, refuse(err)
	}
	u, _ := a.User(user)
	return u, nil
}

// OpenList opens the site list in the trusted config folder. With create, a
// missing list folder is made.
func OpenList(sys System, create bool) (*sites.List, error) {
	cfg, err := trust.Open(sys.Config, sys.UID)
	if err != nil {
		return nil, err
	}
	defer cfg.Close()
	return sites.Open(cfg, create)
}

// LockDomain opens the site list, waits for its lock, and returns the site
// user domain is listed for, with its site. done drops the lock and closes
// the list. A domain that isn't listed is refused.
//
// D-26: a command for a domain holds the lock from this check until its
// change is done.
func LockDomain(sys System, domain string) (list *sites.List, user string, s sites.Site, done func(), err error) {
	notListed := refusal.New("%s is not on the site list", domain)
	list, done, err = lockList(sys, notListed)
	if err != nil {
		return nil, "", s, nil, err
	}
	user, s, err = list.Owner(domain)
	if err != nil {
		done()
		return nil, "", s, nil, refusal.New("site list: %v", err)
	}
	if user == "" {
		done()
		return nil, "", s, nil, notListed
	}
	return list, user, s, done, nil
}

// LockUser opens the site list, waits for its lock, and returns the site of
// the site user user. done drops the lock and closes the list. A user that
// isn't listed is refused.
//
// D-35: php-pool-write holds the lock from this check until its change is
// done. Every list file is read, as for a domain (D-21).
// D-39: so do supervisor-write and supervisor-remove.
// D-43: and scheduler-write and scheduler-remove.
func LockUser(sys System, user string) (list *sites.List, s sites.Site, done func(), err error) {
	notListed := userNotListed(user)
	list, done, err = lockList(sys, notListed)
	if err != nil {
		return nil, s, nil, err
	}
	all, err := list.All()
	if err != nil {
		done()
		return nil, s, nil, refusal.New("site list: %v", err)
	}
	s, ok := all[user]
	if !ok {
		done()
		return nil, s, nil, notListed
	}
	return list, s, done, nil
}

// userNotListed refuses user, a name not in the site list.
func userNotListed(user string) error {
	return refusal.New("%s is not a site user: not in the site list", user)
}

// openList opens the site list. A list folder that isn't there gives
// notListed; any other error is a refusal.
func openList(sys System, notListed error) (*sites.List, error) {
	list, err := OpenList(sys, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, notListed
	}
	if err != nil {
		return nil, refusal.New("site list: %v", err)
	}
	return list, nil
}

// lockList opens the site list as openList does, and waits for its lock.
func lockList(sys System, notListed error) (list *sites.List, done func(), err error) {
	list, err = openList(sys, notListed)
	if err != nil {
		return nil, nil, err
	}
	unlock, err := list.Lock()
	if err != nil {
		list.Close()
		return nil, nil, refusal.New("site list: %v", err)
	}
	return list, func() { unlock(); list.Close() }, nil
}
