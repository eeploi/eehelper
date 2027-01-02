// Package nginx holds the commands for nginx.
package nginx

import (
	"errors"
	"io"
	"io/fs"
	"path/filepath"

	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/trust"
)

const (
	// Available holds the vhosts, and Enabled the links nginx reads, in Dir.
	Available = "sites-available"
	Enabled   = "sites-enabled"
	// SSL holds the sites' certificates and keys, in Dir.
	SSL = "ssl"
	// LogDir is where nginx writes its logs, as root.
	LogDir = "/var/log/nginx"
)

// VHost is the vhost file of domain.
func VHost(domain string) string { return Dir + "/" + Available + "/" + domain }

// Linked reports whether enabled, nginx's sites-enabled held open, has the
// link of domain.
//
// D-26: an entry that is there and isn't a link to the domain's vhost file
// is refused: a regular file, a folder or a link to anywhere else.
func Linked(enabled *trust.Dir, domain string) (bool, error) {
	at := filepath.Join(enabled.Path(), domain)
	fi, err := enabled.Lstat(domain)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, refusal.Of(err)
	}
	if fi.Mode()&fs.ModeSymlink == 0 {
		return false, refusal.New("%s is not a link to its vhost, refusing", at)
	}
	target, err := enabled.Readlink(domain)
	if err != nil {
		return false, refusal.Of(err)
	}
	if target != VHost(domain) {
		return false, refusal.New("%s points to %s, not to its vhost, refusing", at, target)
	}
	return true, nil
}

// The programs the commands run.
var (
	testConfig = program.Program{Path: "/usr/sbin/nginx", Args: []string{"-t"}}
	reload     = program.Program{Path: "/usr/bin/systemctl", Args: []string{"reload", "nginx"}}
)

// Test runs nginx's own config test and prints what it printed. The error
// is the test's.
//
// D-20: nginx-test runs nginx -t.
func Test(stdout io.Writer, r program.Runner) error {
	return program.RunAndPrint(stdout, r, testConfig)
}

// Reload reloads nginx through systemd and prints what systemctl printed.
//
// D-20: nginx-reload runs systemctl reload nginx.
func Reload(stdout io.Writer, r program.Runner) error {
	return program.RunAndPrint(stdout, r, reload)
}
