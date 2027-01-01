// Package limits gives every resource limit a fixed value, so the caller's
// limits don't count.
package limits

import (
	"fmt"
	"syscall"
)

// Limit is one resource limit and its fixed value.
type Limit struct {
	Name     string // as prlimit(1) names it
	Resource int
	Soft     uint64
	Hard     uint64
}

// Unlimited is RLIM_INFINITY.
const Unlimited = ^uint64(0)

// D-2: every resource limit Linux has, in its own order, and its fixed value:
// the one Linux and systemd give a service. nproc and sigpending, which Linux
// works out from memory, are unlimited. Core files are off.
var List = []Limit{
	{"cpu", 0, Unlimited, Unlimited},
	{"fsize", 1, Unlimited, Unlimited},
	{"data", 2, Unlimited, Unlimited},
	{"stack", 3, 8 << 20, Unlimited},
	{"core", 4, 0, 0},
	{"rss", 5, Unlimited, Unlimited},
	{"nproc", 6, Unlimited, Unlimited},
	{"nofile", 7, 1024, 524288},
	{"memlock", 8, 8 << 20, 8 << 20},
	{"as", 9, Unlimited, Unlimited},
	{"locks", 10, Unlimited, Unlimited},
	{"sigpending", 11, Unlimited, Unlimited},
	{"msgqueue", 12, 819200, 819200},
	{"nice", 13, 0, 0},
	{"rtprio", 14, 0, 0},
	{"rttime", 15, Unlimited, Unlimited},
}

// Set gives every limit in List its value. The programs a command starts
// get the same: syscall.Setrlimit tells exec not to hand a child the
// nofile limit the process started with.
func Set() error {
	for _, l := range List {
		if err := syscall.Setrlimit(l.Resource, &syscall.Rlimit{Cur: l.Soft, Max: l.Hard}); err != nil {
			return fmt.Errorf("%s: %w", l.Name, err)
		}
	}
	return nil
}
