// Package sites keeps the site list: one file per site user, in root's
// config folder.
package sites

import (
	"fmt"
	"slices"
	"strings"

	"github.com/eeploi/eehelper/internal/argtype"
	"github.com/eeploi/eehelper/internal/cron"
	"github.com/eeploi/eehelper/internal/nginx"
	"github.com/eeploi/eehelper/internal/php"
	"github.com/eeploi/eehelper/internal/trust"
)

const (
	// Folder is the site list's folder, in the config folder.
	Folder = "sites"
	// HomeRoot holds the site users' homes.
	HomeRoot = "/srv/sites"
	// MaxSize caps a list file.
	MaxSize = 16 << 10
	// lockName is the writers' lock, in Folder. A site user's name starts
	// with a letter, so no list file has it.
	lockName = ".lock"
	header   = "# Written by eehelper: this site's domain and places. Do not edit.\n"
)

// Home is a site user's home.
func Home(user string) string { return HomeRoot + "/" + user }

// Site is what one list file holds, but its HOME line: that is always the
// user's home.
type Site struct {
	Domain string
	// VHost is set once vhost-write wrote the domain's vhost: the line
	// VHOST=<the vhost file of Domain>.
	VHost bool
	// PHP is the PHP version of the site's pool, once php-pool-write wrote
	// it: the line POOL=<the pool file of the user for that version>.
	PHP string
	// Scheduler is set once scheduler-write wrote the site's cron file: the
	// line SCHEDULER=<the cron file of the user>.
	Scheduler bool
}

// Parse reads the list file of the site user user.
//
// D-21: line by line, never run, like the config. Empty lines and lines that
// start with # are skipped. Every other line is KEY=value with a known key,
// each at most once, its value checked: DOMAIN a domain, HOME the user's
// home, VHOST the vhost file of DOMAIN, POOL the user's pool file for a PHP
// version, SCHEDULER the user's cron file. DOMAIN and HOME must be there.
func Parse(user string, data []byte) (Site, error) {
	if len(data) > MaxSize {
		return Site{}, fmt.Errorf("larger than %d bytes", MaxSize)
	}
	var s Site
	var vhost string
	seen := map[string]bool{}
	for i, line := range strings.Split(string(data), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, _ := strings.Cut(line, "=")
		var valid bool
		switch key {
		case "DOMAIN":
			valid, s.Domain = argtype.Domain.Valid(value), value
		case "HOME":
			valid = value == Home(user)
		case "VHOST":
			// Checked against DOMAIN below, which may come after it.
			valid, vhost, s.VHost = true, value, true
		case "POOL":
			s.PHP, valid = poolVersion(user, value)
		case "SCHEDULER":
			valid, s.Scheduler = value == cron.SchedulerFile(user), true
		default:
			return Site{}, fmt.Errorf("line %d is not DOMAIN=<domain>, HOME=%s, VHOST=<file>, POOL=<file> or SCHEDULER=<file>", i+1, Home(user))
		}
		if !valid {
			return Site{}, fmt.Errorf("line %d: %s is not valid", i+1, key)
		}
		if seen[key] {
			return Site{}, fmt.Errorf("line %d sets %s again", i+1, key)
		}
		seen[key] = true
	}
	for _, key := range []string{"DOMAIN", "HOME"} {
		if !seen[key] {
			return Site{}, fmt.Errorf("no %s line", key)
		}
	}
	if s.VHost && vhost != nginx.VHost(s.Domain) {
		return Site{}, fmt.Errorf("VHOST is not %s", nginx.VHost(s.Domain))
	}
	return s, nil
}

// Format is the text of the list file of user for s.
func (s Site) Format(user string) []byte {
	text := header + "DOMAIN=" + s.Domain + "\nHOME=" + Home(user) + "\n"
	if s.VHost {
		text += "VHOST=" + nginx.VHost(s.Domain) + "\n"
	}
	if s.PHP != "" {
		text += "POOL=" + php.PoolFile(s.PHP, user) + "\n"
	}
	if s.Scheduler {
		text += "SCHEDULER=" + cron.SchedulerFile(user) + "\n"
	}
	return []byte(text)
}

// poolVersion reads the PHP version from file, the pool file of user for
// that version. ok is false when file is no such pool file.
func poolVersion(user, file string) (v string, ok bool) {
	rest, _ := strings.CutPrefix(file, php.Dir+"/")
	v, _, _ = strings.Cut(rest, "/")
	if !argtype.PHPVersion.Valid(v) || file != php.PoolFile(v, user) {
		return "", false
	}
	return v, true
}

// List is the site list's folder, held open.
type List struct {
	dir *trust.Dir
}

// Open opens the site list in the trusted config folder config. With create,
// a missing list folder is made.
func Open(config *trust.Dir, create bool) (*List, error) {
	dir, err := config.Sub(Folder, create)
	if err != nil {
		return nil, err
	}
	return &List{dir}, nil
}

// Close closes the folder.
func (l *List) Close() error { return l.dir.Close() }

// Lock waits until no other call writes the list, then holds it until unlock.
//
// D-21: one writer at a time.
func (l *List) Lock() (unlock func(), err error) {
	return l.dir.Lock(lockName)
}

// Read reads the list file of user. One that isn't there gives an error
// that is fs.ErrNotExist.
func (l *List) Read(user string) (Site, error) {
	if err := siteUser(user); err != nil {
		return Site{}, err
	}
	data, err := l.dir.ReadFile(user, MaxSize)
	if err != nil {
		return Site{}, err
	}
	s, err := Parse(user, data)
	if err != nil {
		return Site{}, fmt.Errorf("%s/%s: %w", l.dir.Path(), user, err)
	}
	return s, nil
}

// All reads every list file, by site user.
//
// D-21: a name that starts with . is skipped: the lock and a temp file. Any
// other name must be a site user's, with a list file that reads. One that
// doesn't stops the call.
func (l *List) All() (map[string]Site, error) {
	names, err := l.dir.Names()
	if err != nil {
		return nil, err
	}
	all := map[string]Site{}
	for _, name := range names {
		if strings.HasPrefix(name, ".") {
			continue
		}
		s, err := l.Read(name)
		if err != nil {
			return nil, err
		}
		all[name] = s
	}
	return all, nil
}

// Owner reads every list file, as All does, and returns the site user
// domain is listed for, with its site. user is "" when none is. A domain
// listed for two users is damage: only root writes the list.
func (l *List) Owner(domain string) (user string, s Site, err error) {
	all, err := l.All()
	if err != nil {
		return "", Site{}, err
	}
	var found []string
	for u, s := range all {
		if s.Domain == domain {
			found = append(found, u)
		}
	}
	if len(found) > 1 {
		slices.Sort(found)
		return "", Site{}, fmt.Errorf("%s is listed for more than one site user: %s", domain, strings.Join(found, ", "))
	}
	if len(found) == 0 {
		return "", Site{}, nil
	}
	return found[0], all[found[0]], nil
}

// Write writes the list file of user, whole (D-15).
func (l *List) Write(user string, s Site) error {
	if err := siteUser(user); err != nil {
		return err
	}
	return l.dir.WriteFile(user, s.Format(user), 0o644)
}

// Remove removes the list file of user.
func (l *List) Remove(user string) error {
	if err := siteUser(user); err != nil {
		return err
	}
	return l.dir.Remove(user)
}

// siteUser refuses a name that isn't a site user's: no list file has one.
func siteUser(user string) error {
	if !argtype.SiteUser.Valid(user) {
		return fmt.Errorf("%q: not a site user's name", user)
	}
	return nil
}
