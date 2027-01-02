// Package cmdenv is what a command works with.
package cmdenv

import (
	"io"

	"github.com/eeploi/eehelper/internal/program"
)

// Env is what a command works with.
//
// D-18: a command gets the programs it runs through Programs, and the
// system's files and folders through System, values like the checks' inputs.
// main passes the real ones; tests pass their own.
type Env struct {
	Stdin    io.Reader
	Stdout   io.Writer
	Stderr   io.Writer
	Programs program.Runner
	System   System
	// DeployUser is the config's, once the gate let the call in.
	DeployUser string
}

// System is where the commands find the system's files and folders. The
// programs are still told the real paths, such as /srv/sites/<user>.
type System struct {
	UID       int    // who owns root's folders and files: the effective user
	Config    string // the config folder, with the site list in it
	Etc       string // the folder with passwd and group
	Nginx     string // the folder with nginx.conf and the vhosts' folders
	NginxLogs string // the folder nginx writes its logs to
	Srv       string // the folder with the homes' folder, sites
	ProcFS    string // the folder with protected_hardlinks
	Setfacl   string // setfacl, which must be there
	PHP       string // the folder with a folder per PHP version
	Sbin      string // the folder with php-fpm<version>, which must be there
	Bin       string // the folder with php<version>, PHP's CLI
	CronD     string // cron's folder of system crontabs
	// Supervisor is Supervisor's folder, with conf.d.
	Supervisor string
	// SupervisorLogs is the folder Supervisor writes its logs to.
	SupervisorLogs string
}
