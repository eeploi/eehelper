// Package nginx holds the commands for nginx.
package nginx

import (
	"io"

	"github.com/eeploi/eehelper/internal/program"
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
