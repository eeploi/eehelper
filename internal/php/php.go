// Package php holds where PHP-FPM lives, and the command php-fpm-reload.
//
// D-35: a site's pool is /etc/php/<version>/fpm/pool.d/<user>.conf. PHP-FPM
// counts as installed for a version when /etc/php, the version's folder, its
// fpm and pool.d are trusted folders and php-fpm<version> is there.
package php

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/trust"
)

// Env is what a command works with.
type Env = cmdenv.Env

const (
	// Dir holds a folder per PHP version.
	Dir = "/etc/php"
	// Sbin holds php-fpm<version>.
	Sbin = "/usr/sbin"
)

// PoolName is the pool file's name in pool.d, for the site user user. A
// site user's name has an _, so it is never the stock www.conf.
func PoolName(user string) string { return user + ".conf" }

// PoolFile is the pool of the site user user, for PHP version v.
func PoolFile(v, user string) string { return Dir + "/" + v + "/fpm/pool.d/" + PoolName(user) }

// Socket is where that pool listens: the socket the vhost names (D-27).
func Socket(v, user string) string { return "/run/php/php" + v + "-fpm-" + user + ".sock" }

// TestConfig is PHP-FPM's own config test, for version v.
func TestConfig(v string) program.Program {
	return program.Program{Path: Sbin + "/php-fpm" + v, Args: []string{"-t"}}
}

// ReloadFPM is the reload of PHP-FPM v, through systemd.
func ReloadFPM(v string) program.Program {
	return program.Program{Path: "/usr/bin/systemctl", Args: []string{"reload", "php" + v + "-fpm"}}
}

// OpenPool opens the pool.d of PHP version v, held open, once PHP-FPM v is
// installed. Anything else is refused.
//
// D-35: /etc/php, the version's folder, fpm and pool.d are trusted folders
// (D-13), and php-fpm<version> is there.
func OpenPool(env Env, v string) (*trust.Dir, error) {
	dir, err := openPool(env.System, v)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, refusal.New("PHP-FPM %s is not installed: no %s/%s/fpm/pool.d or %s", v, Dir, v, TestConfig(v).Path)
	case err != nil:
		return nil, refusal.New("PHP-FPM %s: %v", v, err)
	}
	return dir, nil
}

func openPool(sys cmdenv.System, v string) (*trust.Dir, error) {
	dir, err := trust.Open(sys.PHP, sys.UID)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{v, "fpm", "pool.d"} {
		sub, err := dir.Sub(name, false)
		dir.Close()
		if err != nil {
			return nil, err
		}
		dir = sub
	}
	fpm := filepath.Join(sys.Sbin, "php-fpm"+v)
	fi, err := os.Stat(fpm)
	if err == nil && !fi.Mode().IsRegular() {
		err = fmt.Errorf("%s: not a regular file", fpm)
	}
	if err != nil {
		dir.Close()
		return nil, err
	}
	return dir, nil
}

// Reload reloads PHP-FPM v and prints what systemctl printed, also when it
// failed. The error is systemctl's.
//
// D-38: php-fpm-reload runs systemctl reload php<version>-fpm, only for a
// version that is installed.
func Reload(env Env, v string) error {
	dir, err := OpenPool(env, v)
	if err != nil {
		return err
	}
	dir.Close()
	return program.RunAndPrint(env.Stdout, env.Programs, ReloadFPM(v))
}
