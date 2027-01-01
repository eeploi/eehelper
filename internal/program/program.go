// Package program runs the programs a command starts, all in one way.
package program

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/eeploi/eehelper/internal/environ"
)

// Program is one program to run.
type Program struct {
	Path  string    // absolute and clean
	Args  []string  // fixed; no shell reads them
	Stdin io.Reader // nil: no stdin

	// The options a command may pass. Their zero values are D-19's way.

	// Dir is a folder the command holds open: the program starts in it, even
	// if its path names another folder by then. nil: /.
	Dir *os.File
	// Stdout and Stderr, when set, get the program's output straight, with
	// no cap; Run then returns none.
	Stdout, Stderr io.Writer
	// Timeout is the most the program may run. Zero: the runner's.
	Timeout time.Duration
	// NewSession starts the program in a session of its own, with no
	// controlling terminal. Its process group is its own either way.
	NewSession bool
}

// Runner runs a program and returns what it printed, stdout and stderr
// together. A command gets one as a value (D-18).
type Runner interface {
	Run(p Program) ([]byte, error)
}

// RunAndPrint runs p through r and writes what it printed to w, also when it
// failed, so the caller sees why. The error is the program's, else the
// write's.
func RunAndPrint(w io.Writer, r Runner, p Program) error {
	out, err := r.Run(p)
	if _, werr := w.Write(out); err == nil {
		err = werr
	}
	return err
}

// The defaults for Exec.
const (
	Timeout   = time.Minute
	WaitDelay = 5 * time.Second
	MaxOutput = 1 << 20
)

// Exec runs programs for real. A zero field takes its default.
type Exec struct {
	Timeout   time.Duration // the most a program may run
	WaitDelay time.Duration // the most its output may stay open after it ended
	MaxOutput int           // the most it may print, in bytes
}

// Error is a program that failed: which one, and how it ended.
type Error struct {
	Path string
	How  string
}

func (e *Error) Error() string { return e.Path + ": " + e.How }

// Run runs p and waits for it.
//
// D-19: an absolute path and fixed arguments, no shell. The environment is
// D-2's, the folder is /, and there is no stdin unless p has one. Stdout and
// stderr come back together, capped. A time limit ends the program and its
// process group. p's options change only what they name.
func (e Exec) Run(p Program) ([]byte, error) {
	if !filepath.IsAbs(p.Path) || filepath.Clean(p.Path) != p.Path {
		return nil, &Error{p.Path, "not an absolute, clean path"}
	}
	if (p.Stdout == nil) != (p.Stderr == nil) {
		return nil, &Error{p.Path, "stdout and stderr: both given or neither"}
	}
	timeout := cmp.Or(p.Timeout, e.Timeout, Timeout)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	out := &capped{max: cmp.Or(e.MaxOutput, MaxOutput)}
	cmd := exec.CommandContext(ctx, p.Path, p.Args...)
	cmd.Env = slices.Clone(environ.Fixed)
	cmd.Dir = "/"
	if p.Dir != nil {
		// D-19: the child changes to the folder the command holds open, by
		// its descriptor: the child has the same descriptors until it execs.
		// A path could name another folder by then.
		cmd.Dir = "/proc/self/fd/" + strconv.Itoa(int(p.Dir.Fd()))
		defer runtime.KeepAlive(p.Dir)
	}
	cmd.Stdin = p.Stdin
	if p.Stdout != nil {
		cmd.Stdout = p.Stdout
		cmd.Stderr = p.Stderr
	} else {
		// One writer for both, so one pipe and the order the program printed in.
		cmd.Stdout = out
		cmd.Stderr = out
	}
	// A new session makes the program its process group's leader too.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: !p.NewSession, Setsid: p.NewSession}
	cmd.Cancel = func() error {
		// Kill goes through a pidfd, so it never hits another process. Once
		// it hit ours, its pid is still its group's, and the group goes too.
		err := cmd.Process.Kill()
		if err == nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return err
	}
	// After the program ended, or the time limit killed it, a child that
	// still holds the output doesn't hang the call.
	cmd.WaitDelay = cmp.Or(e.WaitDelay, WaitDelay)

	err := cmd.Run()
	if err == nil {
		return out.buf.Bytes(), nil
	}
	var exitErr *exec.ExitError
	var pathErr *fs.PathError
	var how string
	switch {
	case out.over:
		how = fmt.Sprintf("printed more than %d bytes, stopped", out.max)
	case ctx.Err() != nil:
		how = fmt.Sprintf("stopped at the time limit of %s", timeout)
	case errors.As(err, &exitErr):
		how = exitErr.ProcessState.String()
	case errors.Is(err, exec.ErrWaitDelay):
		how = "ended, but its output stayed open"
	case errors.As(err, &pathErr):
		how = "could not start: " + pathErr.Err.Error()
	default:
		how = err.Error()
	}
	return out.buf.Bytes(), &Error{p.Path, how}
}

// capped keeps what a program prints, up to max bytes. More is an error, so
// exec closes the pipe and the program stops.
type capped struct {
	buf  bytes.Buffer
	max  int
	over bool
}

var errOverCap = errors.New("output over the cap")

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); len(p) > room {
		c.buf.Write(p[:room])
		c.over = true
		return room, errOverCap
	}
	return c.buf.Write(p)
}
