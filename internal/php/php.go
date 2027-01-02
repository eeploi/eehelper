// Package php holds where PHP-FPM and PHP's CLI live, and the command
// php-fpm-reload.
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
	// Bin holds php<version>, PHP's CLI.
	Bin = "/usr/bin"
)

// CLI is PHP's CLI, for version v.
func CLI(v string) string { return Bin + "/php" + v }

// CheckCLI refuses version v unless its CLI is there.
//
// D-44: /usr/bin/php<version> is a trusted file (D-13), in a trusted folder.
func CheckCLI(sys cmdenv.System, v string) error {
	bin, err := trust.Open(sys.Bin, sys.UID)
	if err == nil {
		err = bin.CheckFile("php" + v)
		bin.Close()
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return refusal.New("PHP %s's CLI is not installed: no %s", v, CLI(v))
	case err != nil:
		return refusal.New("PHP %s's CLI: %v", v, err)
	}
	return nil
}

// PoolName is the pool file's name in pool.d, for the site user user. A
// site user's name has an _, so it is never the stock www.conf.
func PoolName(user string) string { return user + ".conf" }

// PoolFile is the pool of the site user user, for PHP version v.
func PoolFile(v, user string) string { return Dir + "/" + v + "/fpm/pool.d/" + PoolName(user) }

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
func OpenPool(sys cmdenv.System, v string) (*trust.Dir, error) {
	dir, err := openPool(sys, v)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, refusal.New("PHP-FPM %s is not installed: no %s/%s/fpm/pool.d or %s", v, Dir, v, TestConfig(v).Path)
	case err != nil:
		return nil, refusal.New("PHP-FPM %s: %v", v, err)
	}
	return dir, nil
}

func openPool(sys cmdenv.System, v string) (*trust.Dir, error) {
	fpm := filepath.Join(sys.Sbin, "php-fpm"+v)
	if fi, err := os.Stat(fpm); err != nil {
		return nil, err
	} else if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", fpm)
	}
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
	return dir, nil
}

// Reload reloads PHP-FPM v and prints what systemctl printed, also when it
// failed. The error is systemctl's.
//
// D-38: php-fpm-reload runs systemctl reload php<version>-fpm, only for a
// version that is installed.
func Reload(env Env, v string) error {
	dir, err := OpenPool(env.System, v)
	if err != nil {
		return err
	}
	dir.Close()
	return program.RunAndPrint(env.Stdout, env.Programs, ReloadFPM(v))
}
