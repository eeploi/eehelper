// Package pool holds a site's own PHP-FPM pool and its command,
// php-pool-write.
//
// D-35: the pool is /etc/php/<version>/fpm/pool.d/<user>.conf, one per site.
// php-pool-write takes only a site user on the site list, and holds the
// list's lock from that check until its change is done.
package pool

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/php"
	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/siteuser"
	"github.com/eeploi/eehelper/internal/trust"
)

// Env is what a command works with.
type Env = cmdenv.Env

// maxPool caps a pool file that is there. php-pool-write writes about 450
// bytes.
const maxPool = 64 << 10

// Write writes the pool of the site user user for PHP version v, tests
// PHP-FPM's config, notes the pool in the site list and reloads PHP-FPM.
//
// D-36: every check comes first. The pool is the one text in the code, 644.
// When php-fpm -t fails, the pool is put back as it was, and the test's
// output goes to stderr. Then the site list gets POOL, then the reload.
func Write(env Env, v, user string) error {
	list, s, done, err := siteuser.LockUser(env.System, user)
	if err != nil {
		return err
	}
	defer done()
	account, err := siteuser.Check(env, user)
	if err != nil {
		return err
	}
	// D-35: one pool per site. The app never switches a site's PHP version.
	if s.PHP != "" && s.PHP != v {
		return refusal.New("site user %s has its pool in PHP %s: one pool per site", user, s.PHP)
	}
	dir, err := php.OpenPool(env.System, v)
	if err != nil {
		return err
	}
	defer dir.Close()
	name := php.PoolName(user)
	old, had, err := previous(dir, name)
	if err != nil {
		return err
	}
	if err := dir.WriteFile(name, Text(v, user, account.NginxUser), 0o644); err != nil {
		return err
	}
	if out, err := env.Programs.Run(php.TestConfig(v)); err != nil {
		_, _ = env.Stderr.Write(out)
		if rerr := putBack(dir, name, old, had); rerr != nil {
			return fmt.Errorf("php-fpm -t failed: %v; the pool could not be put back: %v", err, rerr)
		}
		return fmt.Errorf("php-fpm -t failed, the pool is as it was: %w", err)
	}
	if s.PHP != v {
		s.PHP = v
		if err := list.Write(user, s); err != nil {
			return fmt.Errorf("pool written, but the site list: %w", err)
		}
	}
	if err := program.RunAndPrint(env.Stdout, env.Programs, php.ReloadFPM(v)); err != nil {
		return fmt.Errorf("pool written, but the reload: %w", err)
	}
	_, err = fmt.Fprintf(env.Stdout, "written: pool %s for site user %s\n", php.PoolFile(v, user), user)
	return err
}

// previous reads the pool file name in dir, when it is there. One that is
// there must be a trusted file (D-13), or it is refused.
func previous(dir *trust.Dir, name string) (data []byte, had bool, err error) {
	data, err = dir.ReadFile(name, maxPool)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, refusal.Of(err)
	}
	return data, true, nil
}

// putBack puts the pool file name in dir back as previous found it: the old
// text, written whole, or no file.
func putBack(dir *trust.Dir, name string, old []byte, had bool) error {
	if had {
		return dir.WriteFile(name, old, 0o644)
	}
	return dir.Remove(name)
}
