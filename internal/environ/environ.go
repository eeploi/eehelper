// Package environ gives the process its own fixed environment.
package environ

import (
	"math"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
)

// Fixed is the whole environment after Reset.
var Fixed = []string{
	"PATH=/usr/sbin:/usr/bin:/sbin:/bin",
	"HOME=/root",
	"TMPDIR=/tmp",
	"LC_ALL=C",
}

// Umask is the file mode mask after Reset.
const Umask = 0o022

// Reset runs first in main.
//
// D-2: nothing the caller sets in the environment changes what runs: the
// environment, the umask and the working folder are eehelper's own.
func Reset() error {
	if err := os.Chdir("/"); err != nil {
		return err
	}
	os.Clearenv()
	for _, kv := range Fixed {
		k, v, _ := strings.Cut(kv, "=")
		if err := os.Setenv(k, v); err != nil {
			return err
		}
	}
	syscall.Umask(Umask)
	// D-3: the runtime read GOGC, GOMEMLIMIT and GOMAXPROCS before main ran.
	// Back to the defaults. Clearing GODEBUG above put back the defaults of
	// the //go:debug lines.
	debug.SetGCPercent(100)
	debug.SetMemoryLimit(math.MaxInt64)
	runtime.SetDefaultGOMAXPROCS()
	return nil
}
