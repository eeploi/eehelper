package program

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eeploi/eehelper/internal/environ"
)

// TestMain lets the test binary be the program the tests run: its first
// argument names what it does.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "report":
			// Its environment, its folder and its stdin.
			for _, kv := range os.Environ() {
				fmt.Println(kv)
			}
			wd, _ := os.Getwd()
			fmt.Println("wd " + wd)
			in, _ := io.ReadAll(os.Stdin)
			fmt.Printf("stdin %q\n", in)
			os.Exit(0)
		case "both":
			fmt.Fprint(os.Stdout, "out 1\n")
			fmt.Fprint(os.Stderr, "err 2\n")
			fmt.Fprint(os.Stdout, "out 3\n")
			os.Exit(3)
		case "hang":
			time.Sleep(30 * time.Second)
			os.Exit(0)
		case "flood":
			line := []byte(strings.Repeat("x", 99) + "\n")
			for {
				if _, err := os.Stdout.Write(line); err != nil {
					os.Exit(1)
				}
			}
		case "leave":
			// A child that keeps the output open, then it ends itself.
			child := exec.Command(os.Args[0], "hang")
			child.Stdout = os.Stdout
			if err := child.Start(); err != nil {
				os.Exit(1)
			}
			fmt.Printf("child %d\n", child.Process.Pid)
			os.Exit(0)
		case "big":
			// More than a test's cap, on both.
			fmt.Fprint(os.Stdout, strings.Repeat("x", 5000))
			fmt.Fprint(os.Stderr, "err\n")
			os.Exit(0)
		case "session":
			sid, _, _ := syscall.RawSyscall(syscall.SYS_GETSID, 0, 0, 0)
			fmt.Printf("pid %d pgid %d sid %d\n", os.Getpid(), syscall.Getpgrp(), sid)
			os.Exit(0)
		case "group":
			// A child in its process group, then it hangs.
			child := exec.Command(os.Args[0], "hang")
			if err := child.Start(); err != nil {
				os.Exit(1)
			}
			fmt.Printf("child %d\n", child.Process.Pid)
			os.Stdout.Sync()
			time.Sleep(30 * time.Second)
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}

// self is the test binary, by its absolute path.
func self(t *testing.T, args ...string) Program {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Program{Path: path, Args: args}
}

// TestEnvironment: the program gets exactly D-2's environment, starts in /,
// and reads nothing on stdin, whatever this process has.
func TestEnvironment(t *testing.T) {
	t.Setenv("LD_PRELOAD", "/tmp/evil.so")
	t.Setenv("PATH", "/tmp/evil:"+os.Getenv("PATH"))
	t.Chdir(t.TempDir())
	out, err := Exec{}.Run(self(t, "report"))
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	want := slices.Sorted(slices.Values(environ.Fixed))
	want = append(want, "wd /", `stdin ""`)
	got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	slices.Sort(got[:len(got)-2])
	if !slices.Equal(got, want) {
		t.Fatalf("the program saw %q, want %q", got, want)
	}
}

func TestStdin(t *testing.T) {
	p := self(t, "report")
	p.Stdin = strings.NewReader("given\n")
	out, err := Exec{}.Run(p)
	if err != nil || !strings.HasSuffix(string(out), "stdin \"given\\n\"\n") {
		t.Fatalf("%v: %s", err, out)
	}
}

// TestFailure: stdout and stderr together, in order, and the error names the
// program and how it ended.
func TestFailure(t *testing.T) {
	p := self(t, "both")
	out, err := Exec{}.Run(p)
	if string(out) != "out 1\nerr 2\nout 3\n" {
		t.Errorf("output %q", out)
	}
	var e *Error
	if !errors.As(err, &e) || err.Error() != p.Path+": exit status 3" {
		t.Errorf("got %v", err)
	}
}

func TestNotFound(t *testing.T) {
	path := "/nonexistent/program"
	_, err := Exec{}.Run(Program{Path: path})
	if err == nil || err.Error() != path+": could not start: no such file or directory" {
		t.Fatalf("got %v", err)
	}
}

func TestPathNotAbsolute(t *testing.T) {
	for _, path := range []string{"", "nginx", "./nginx", "usr/sbin/nginx", "/usr/sbin/../sbin/nginx", "/usr/sbin//nginx", "/usr/sbin/nginx/"} {
		if _, err := (Exec{}).Run(Program{Path: path}); err == nil || err.Error() != path+": not an absolute, clean path" {
			t.Errorf("%q: got %v", path, err)
		}
	}
}

// TestTimeLimit: a program that hangs is killed at the time limit, and so is
// the child in its process group.
func TestTimeLimit(t *testing.T) {
	p := self(t, "group")
	start := time.Now()
	out, err := Exec{Timeout: 500 * time.Millisecond, WaitDelay: time.Second}.Run(p)
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("took %s", took)
	}
	if err == nil || err.Error() != p.Path+": stopped at the time limit of 500ms" {
		t.Fatalf("got %v", err)
	}
	pid := childPid(t, out)
	for i := 0; ; i++ {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			break
		}
		if i == 50 {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("the child %d lives on", pid)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// TestOutputLeftOpen: a program that ends, but leaves a child holding its
// output, doesn't hang the call.
func TestOutputLeftOpen(t *testing.T) {
	p := self(t, "leave")
	start := time.Now()
	out, err := Exec{WaitDelay: 500 * time.Millisecond}.Run(p)
	if pid := childPid(t, out); pid > 0 {
		syscall.Kill(pid, syscall.SIGKILL)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("took %s", took)
	}
	if err == nil || err.Error() != p.Path+": ended, but its output stayed open" {
		t.Fatalf("got %v", err)
	}
}

// TestOutputCap: what a program prints is capped, and more stops it.
func TestOutputCap(t *testing.T) {
	p := self(t, "flood")
	start := time.Now()
	out, err := Exec{MaxOutput: 1000}.Run(p)
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("took %s", took)
	}
	if len(out) != 1000 {
		t.Errorf("kept %d bytes, want 1000", len(out))
	}
	if err == nil || err.Error() != p.Path+": printed more than 1000 bytes, stopped" {
		t.Fatalf("got %v", err)
	}
}

func TestDefaults(t *testing.T) {
	if Timeout != time.Minute || WaitDelay != 5*time.Second || MaxOutput != 1<<20 {
		t.Fatalf("defaults %s, %s, %d", Timeout, WaitDelay, MaxOutput)
	}
}

// childPid reads the "child <pid>" line a program printed.
func childPid(t *testing.T, out []byte) int {
	t.Helper()
	for _, line := range strings.Split(string(out), "\n") {
		if s, ok := strings.CutPrefix(line, "child "); ok {
			pid, err := strconv.Atoi(s)
			if err == nil && pid > 0 {
				return pid
			}
		}
	}
	t.Fatalf("no child line in %q", out)
	return 0
}

// TestDir: the program starts in the folder held open, also after its path
// was swapped for a link to another folder.
func TestDir(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the folder is passed through /proc: Linux only")
	}
	base := t.TempDir()
	dir, other := filepath.Join(base, "site"), filepath.Join(base, "other")
	for _, d := range []string{dir, other} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	held, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+".moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, dir); err != nil {
		t.Fatal(err)
	}
	p := self(t, "report")
	p.Dir = f
	out, err := Exec{}.Run(p)
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var wd string
	for _, line := range strings.Split(string(out), "\n") {
		if s, ok := strings.CutPrefix(line, "wd "); ok {
			wd = s
		}
	}
	got, err := os.Stat(wd)
	if err != nil || !os.SameFile(got, held) {
		t.Fatalf("started in %q, want the folder held open", wd)
	}
}

// TestPassThrough: output given to the program goes there whole, past the
// cap, and Run returns none.
func TestPassThrough(t *testing.T) {
	var stdout, stderr strings.Builder
	p := self(t, "big")
	p.Stdout, p.Stderr = &stdout, &stderr
	out, err := Exec{MaxOutput: 1000}.Run(p)
	if err != nil || len(out) != 0 {
		t.Fatalf("%v, returned %d bytes", err, len(out))
	}
	if stdout.Len() != 5000 || stderr.String() != "err\n" {
		t.Fatalf("stdout %d bytes, stderr %q", stdout.Len(), stderr.String())
	}
}

// TestPassThroughFiles: files go to the program as they are.
func TestPassThroughFiles(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p := self(t, "big")
	p.Stdout, p.Stderr = f, f
	if _, err := (Exec{MaxOutput: 1000}).Run(p); err != nil {
		t.Fatal(err)
	}
	if fi, err := f.Stat(); err != nil || fi.Size() != 5004 {
		t.Fatalf("wrote %v, %v", fi.Size(), err)
	}
}

func TestStdoutWithoutStderr(t *testing.T) {
	p := self(t, "big")
	p.Stdout = io.Discard
	if _, err := (Exec{}).Run(p); err == nil {
		t.Fatal("ran with stdout and no stderr")
	}
}

// TestProgramTimeout: a program's own time limit counts over the runner's.
func TestProgramTimeout(t *testing.T) {
	p := self(t, "hang")
	p.Timeout = 300 * time.Millisecond
	start := time.Now()
	_, err := Exec{Timeout: time.Hour}.Run(p)
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("took %s", took)
	}
	if err == nil || err.Error() != p.Path+": stopped at the time limit of 300ms" {
		t.Fatalf("got %v", err)
	}
}

// TestNewSession: the program leads a session of its own, and its process
// group. Without the option it leads only its process group.
func TestNewSession(t *testing.T) {
	for _, session := range []bool{false, true} {
		p := self(t, "session")
		p.NewSession = session
		out, err := Exec{}.Run(p)
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		var pid, pgid, sid int
		if _, err := fmt.Sscanf(string(out), "pid %d pgid %d sid %d", &pid, &pgid, &sid); err != nil {
			t.Fatalf("%q: %v", out, err)
		}
		if pgid != pid || (sid == pid) != session {
			t.Errorf("new session %v: pid %d, pgid %d, sid %d", session, pid, pgid, sid)
		}
	}
}

// TestNewSessionTimeLimit: the time limit kills a child of a program in a
// session of its own too.
func TestNewSessionTimeLimit(t *testing.T) {
	p := self(t, "group")
	p.NewSession = true
	out, err := Exec{Timeout: 500 * time.Millisecond, WaitDelay: time.Second}.Run(p)
	if err == nil || err.Error() != p.Path+": stopped at the time limit of 500ms" {
		t.Fatalf("got %v", err)
	}
	pid := childPid(t, out)
	for i := 0; ; i++ {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			break
		}
		if i == 50 {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("the child %d lives on", pid)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
