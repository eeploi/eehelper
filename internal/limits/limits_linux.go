// Package limits gives every resource limit a fixed value, so the caller's
// limits don't count.
package limits

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"syscall"

	"github.com/eeploi/eehelper/internal/trust"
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

// Kernel marks nproc and sigpending: each call gives them the kernel's own
// default, half of threads-max.
const Kernel = Unlimited - 1

// The file with threads-max, root's.
const (
	threadsDir = "/proc/sys/kernel"
	threadsMax = "threads-max"
)

// D-2: every resource limit Linux has, in its own order, and its fixed value:
// the one Linux and systemd give a service. nproc and sigpending get the
// kernel's default, never unlimited: a site user's script keeps them, and
// must not starve the other sites. Core files are off.
var List = []Limit{
	{"cpu", 0, Unlimited, Unlimited},
	{"fsize", 1, Unlimited, Unlimited},
	{"data", 2, Unlimited, Unlimited},
	{"stack", 3, 8 << 20, Unlimited},
	{"core", 4, 0, 0},
	{"rss", 5, Unlimited, Unlimited},
	{"nproc", 6, Kernel, Kernel},
	{"nofile", 7, 1024, 524288},
	{"memlock", 8, 8 << 20, 8 << 20},
	{"as", 9, Unlimited, Unlimited},
	{"locks", 10, Unlimited, Unlimited},
	{"sigpending", 11, Kernel, Kernel},
	{"msgqueue", 12, 819200, 819200},
	{"nice", 13, 0, 0},
	{"rtprio", 14, 0, 0},
	{"rttime", 15, Unlimited, Unlimited},
}

// Set gives every limit its value from Values. The programs a command starts
// get the same: syscall.Setrlimit tells exec not to hand a child the
// nofile limit the process started with.
func Set() error {
	values, err := Values()
	if err != nil {
		return err
	}
	for _, l := range values {
		if err := syscall.Setrlimit(l.Resource, &syscall.Rlimit{Cur: l.Soft, Max: l.Hard}); err != nil {
			return fmt.Errorf("%s: %w", l.Name, err)
		}
	}
	return nil
}

// Values is List with Kernel replaced by half of threads-max, as Linux gives
// its first process. threads-max is read through trust, owned by root.
func Values() ([]Limit, error) {
	data, err := trust.ReadFile(threadsDir, 0, threadsMax, 32)
	if err != nil {
		return nil, err
	}
	half, err := Half(data)
	if err != nil {
		return nil, fmt.Errorf("%s/%s: %w", threadsDir, threadsMax, err)
	}
	values := make([]Limit, len(List))
	for i, l := range List {
		if l.Soft == Kernel {
			l.Soft, l.Hard = half, half
		}
		values[i] = l
	}
	return values, nil
}

// Half reads threads-max, a decimal number and a newline, and returns half of
// it. Linux never has less than 20.
func Half(data []byte) (uint64, error) {
	s, ok := strings.CutSuffix(string(data), "\n")
	if !ok || s == "" || s[0] < '1' || s[0] > '9' {
		return 0, errors.New("not a number")
	}
	n, err := strconv.ParseUint(s, 10, 63)
	if err != nil {
		return 0, errors.New("not a number")
	}
	if n < 20 {
		return 0, fmt.Errorf("%d: below 20", n)
	}
	return n / 2, nil
}
