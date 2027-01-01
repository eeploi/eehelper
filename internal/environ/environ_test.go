package environ

import (
	"archive/tar"
	"bytes"
	"errors"
	"math"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// restore puts back the test process's own environment, umask, working folder
// and runtime settings.
func restore(t *testing.T) {
	env := os.Environ()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		os.Chdir(wd)
		os.Clearenv()
		for _, kv := range env {
			k, v, _ := strings.Cut(kv, "=")
			os.Setenv(k, v)
		}
		syscall.Umask(0o022)
		debug.SetGCPercent(100)
		debug.SetMemoryLimit(math.MaxInt64)
		runtime.SetDefaultGOMAXPROCS()
	})
}

func TestResetLeavesOnlyFixedEnvironment(t *testing.T) {
	restore(t)
	for k, v := range map[string]string{
		"PATH":       "/tmp/evil:/usr/bin",
		"HOME":       "/home/someone",
		"TMPDIR":     "/home/someone/tmp",
		"LC_ALL":     "tr_TR.UTF-8",
		"LD_PRELOAD": "/tmp/evil.so",
		"IFS":        "x",
		"GODEBUG":    "tarinsecurepath=1",
		"GOGC":       "off",
	} {
		os.Setenv(k, v)
	}
	if err := Reset(); err != nil {
		t.Fatal(err)
	}
	got := os.Environ()
	want := slices.Clone(Fixed)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("environment %q, want %q", got, want)
	}
}

func TestResetSetsUmask(t *testing.T) {
	restore(t)
	syscall.Umask(0)
	if err := Reset(); err != nil {
		t.Fatal(err)
	}
	if got := syscall.Umask(Umask); got != Umask {
		t.Fatalf("umask %#o, want %#o", got, Umask)
	}
}

func TestResetLeavesCallerFolder(t *testing.T) {
	restore(t)
	t.Chdir(t.TempDir())
	if err := Reset(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Getwd(); err != nil || got != "/" {
		t.Fatalf("working folder %q (%v), want /", got, err)
	}
}

func TestResetRestoresRuntimeSettings(t *testing.T) {
	// Without GOMAXPROCS set, the test started with the default.
	procs, procsSet := runtime.GOMAXPROCS(0), os.Getenv("GOMAXPROCS") != ""
	restore(t)
	debug.SetGCPercent(-1)
	debug.SetMemoryLimit(1 << 20)
	runtime.GOMAXPROCS(1)
	if err := Reset(); err != nil {
		t.Fatal(err)
	}
	if got := debug.SetGCPercent(100); got != 100 {
		t.Errorf("GC percent %d, want 100", got)
	}
	if got := debug.SetMemoryLimit(-1); got != math.MaxInt64 {
		t.Errorf("memory limit %d, want none", got)
	}
	if got := runtime.GOMAXPROCS(0); !procsSet && got != procs {
		t.Errorf("GOMAXPROCS %d, want the default %d", got, procs)
	}
}

// TestResetDropsCallerGODEBUG: a GODEBUG the caller sets stops counting. This
// test binary has no //go:debug lines, so tar's default here allows a path
// with "..", and the caller's tarinsecurepath=0 must stop refusing it.
func TestResetDropsCallerGODEBUG(t *testing.T) {
	restore(t)
	os.Setenv("GODEBUG", "tarinsecurepath=0")
	if err := readTar(); !errors.Is(err, tar.ErrInsecurePath) {
		t.Fatalf("with the caller's GODEBUG: got %v, want ErrInsecurePath", err)
	}
	if err := Reset(); err != nil {
		t.Fatal(err)
	}
	if err := readTar(); err != nil {
		t.Fatalf("after Reset: got %v, want the default", err)
	}
}

func readTar() error {
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	if err := w.WriteHeader(&tar.Header{Name: "../x", Mode: 0o644, Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	w.Close()
	_, err := tar.NewReader(&buf).Next()
	return err
}
