// Package siteuser holds the site users, one Linux user per site, and their
// commands: site-user-create, run-as and releases-own.
package siteuser

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/eeploi/eehelper/internal/accounts"
	"github.com/eeploi/eehelper/internal/argtype"
	"github.com/eeploi/eehelper/internal/config"
	"github.com/eeploi/eehelper/internal/nginx"
	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/sites"
	"github.com/eeploi/eehelper/internal/trust"
)

// System is where the commands find the system's files and folders.
//
// D-18: a value. main passes Real; tests pass their own folders. The programs
// are still told the real paths, such as /srv/sites/<user>.
type System struct {
	UID     int    // who owns root's folders and files: the effective user
	Config  string // the config folder, with the site list in it
	Etc     string // the folder with passwd and group
	Nginx   string // the folder with nginx.conf
	Srv     string // the folder with the homes' folder, sites
	ProcFS  string // the folder with protected_hardlinks
	Setfacl string // setfacl, which must be there
}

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
		UID:     uid,
		Config:  config.Dir,
		Etc:     accounts.Dir,
		Nginx:   nginx.Dir,
		Srv:     filepath.Dir(sites.HomeRoot),
		ProcFS:  "/proc/sys/fs",
		Setfacl: setfacl,
	}
}

// Env is what a command works with.
type Env struct {
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
	Programs   program.Runner
	DeployUser string
	System     System
}

// MinUID is the lowest uid a site user may have: below it are the system's.
const MinUID = 1000

// refuse makes err a refusal.
//
// D-4: a check that fails before anything changed is a refusal, exit 64.
func refuse(err error) error {
	if err == nil {
		return nil
	}
	var r *refusal.Error
	if errors.As(err, &r) {
		return err
	}
	return &refusal.Error{Reason: err.Error()}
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
	cfg, err := trust.Open(sys.Config, sys.UID)
	if err != nil {
		return sites.Site{}, refuse(err)
	}
	defer cfg.Close()
	notListed := refusal.New("%s is not a site user: not in the site list", user)
	list, err := sites.Open(cfg, false)
	if errors.Is(err, fs.ErrNotExist) {
		return sites.Site{}, notListed
	}
	if err != nil {
		return sites.Site{}, refusal.New("site list: %v", err)
	}
	defer list.Close()
	s, err := list.Read(user)
	if errors.Is(err, fs.ErrNotExist) {
		return sites.Site{}, notListed
	}
	if err != nil {
		return sites.Site{}, refusal.New("site list: %v", err)
	}
	a, err := accounts.Load(sys.Etc, sys.UID)
	if err == nil {
		err = checkAccount(a, user)
	}
	return s, refuse(err)
}

// printOut writes what a program printed, also when it failed, so the caller
// sees why. The error is the program's, else the write's.
func printOut(w io.Writer, out []byte, err error) error {
	if _, werr := w.Write(out); err == nil {
		err = werr
	}
	return err
}
