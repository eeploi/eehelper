// Package nginx holds the commands for nginx.
package nginx

import (
	"io"

	"github.com/eeploi/eehelper/internal/program"
)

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
	return runAndPrint(stdout, r, testConfig)
}

// Reload reloads nginx through systemd and prints what systemctl printed.
//
// D-20: nginx-reload runs systemctl reload nginx.
func Reload(stdout io.Writer, r program.Runner) error {
	return runAndPrint(stdout, r, reload)
}

// runAndPrint prints the program's output, also when it failed, so the
// caller sees why.
func runAndPrint(stdout io.Writer, r program.Runner, p program.Program) error {
	out, err := r.Run(p)
	if _, werr := stdout.Write(out); err == nil {
		err = werr
	}
	return err
}
