package limits

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/eeploi/eehelper/internal/program"
)

// CI runs this test binary as root with -root, so TestSet can't skip there.
var asRoot = flag.Bool("root", false, "fail, not skip, when not root")

// TestMain lets the test binary be the caller: with "caller" it sets other
// limits, then Set, then prints its own limits and those of a program it
// runs.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "caller" {
		if err := caller(); err != nil {
			fmt.Println("error", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	flag.Parse()
	os.Exit(m.Run())
}

// callerLimits differ from List in every soft and every hard value.
var callerLimits = map[string][2]uint64{
	"cpu":        {600, 600},
	"fsize":      {1 << 30, 1 << 30},
	"data":       {16 << 30, 16 << 30},
	"stack":      {4 << 20, 4 << 20},
	"core":       {1 << 20, 1 << 20},
	"rss":        {1 << 30, 1 << 30},
	"nproc":      {1000, 1000},
	"nofile":     {64, 64},
	"memlock":    {64 << 10, 64 << 10},
	"as":         {64 << 30, 64 << 30},
	"locks":      {100, 100},
	"sigpending": {100, 100},
	"msgqueue":   {4096, 4096},
	"nice":       {5, 5},
	"rtprio":     {5, 5},
	"rttime":     {1000000, 1000000},
}

func caller() error {
	for _, l := range List {
		v := callerLimits[l.Name]
		if err := syscall.Setrlimit(l.Resource, &syscall.Rlimit{Cur: v[0], Max: v[1]}); err != nil {
			return fmt.Errorf("caller's %s: %w", l.Name, err)
		}
	}
	if err := Set(); err != nil {
		return err
	}
	own, err := os.ReadFile("/proc/self/limits")
	if err != nil {
		return err
	}
	// cat reads the limits it got: a program the command starts.
	child, err := program.Exec{}.Run(program.Program{Path: "/usr/bin/cat", Args: []string{"/proc/self/limits"}})
	if err != nil {
		return err
	}
	fmt.Print("self\n", string(own), "child\n", string(child))
	return nil
}

// TestSet: whatever limits the caller set, after Set the process and the
// programs it starts have List's. Raising a hard limit needs root.
func TestSet(t *testing.T) {
	if os.Geteuid() != 0 {
		if *asRoot {
			t.Fatal("-root, but not root")
		}
		t.Skip("needs root: CI runs it as root")
	}
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bin, "caller").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	self, child, ok := strings.Cut(strings.TrimPrefix(string(out), "self\n"), "child\n")
	if !ok {
		t.Fatalf("output %q", out)
	}
	values, err := Values()
	if err != nil {
		t.Fatal(err)
	}
	for who, text := range map[string]string{"the process": self, "its program": child} {
		got, err := parse(text)
		if err != nil {
			t.Fatalf("%s: %v in %q", who, err, text)
		}
		for i, l := range values {
			if got[i] != [2]uint64{l.Soft, l.Hard} {
				t.Errorf("%s: %s is %d/%d, want %d/%d", who, l.Name, got[i][0], got[i][1], l.Soft, l.Hard)
			}
		}
	}
}

// TestValues: nproc and sigpending get half of threads-max, never unlimited;
// every other limit keeps List's value.
func TestValues(t *testing.T) {
	data, err := os.ReadFile("/proc/sys/kernel/threads-max")
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	values, err := Values()
	if err != nil {
		t.Fatal(err)
	}
	for i, l := range values {
		want := [2]uint64{List[i].Soft, List[i].Hard}
		if l.Name == "nproc" || l.Name == "sigpending" {
			want = [2]uint64{n / 2, n / 2}
		}
		if [2]uint64{l.Soft, l.Hard} != want || l.Soft == Kernel {
			t.Errorf("%s: %d/%d, want %d/%d", l.Name, l.Soft, l.Hard, want[0], want[1])
		}
	}
}

func TestHalf(t *testing.T) {
	if n, err := Half([]byte("126834\n")); err != nil || n != 63417 {
		t.Fatalf("got %d, %v", n, err)
	}
	for _, text := range []string{"", "\n", "126834", "126834\n\n", " 126834\n", "0126834\n", "-1\n", "19\n", "0\n", "1e6\n", "18446744073709551615\n"} {
		if n, err := Half([]byte(text)); err == nil {
			t.Errorf("%q: took %d", text, n)
		}
	}
}

// FuzzHalf: no input panics. A number taken is at least 10, and twice it, or
// twice it plus one, is the decimal number the input holds.
func FuzzHalf(f *testing.F) {
	f.Add([]byte("126834\n"))
	f.Add([]byte("20\n"))
	f.Add([]byte("19\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		n, err := Half(data)
		if err != nil {
			return
		}
		s := strings.TrimSuffix(string(data), "\n")
		if n < 10 || (s != strconv.FormatUint(2*n, 10) && s != strconv.FormatUint(2*n+1, 10)) {
			t.Fatalf("took %q as %d", data, n)
		}
	})
}

// parse reads /proc/<pid>/limits: a heading, then one line per limit in
// Linux's order, the name in the first 26 bytes.
func parse(text string) ([][2]uint64, error) {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) != len(List)+1 || !strings.HasPrefix(lines[0], "Limit ") {
		return nil, errors.New("not one line per limit")
	}
	var got [][2]uint64
	for _, line := range lines[1:] {
		if len(line) < 26 {
			return nil, fmt.Errorf("line %q", line)
		}
		f := strings.Fields(line[26:])
		if len(f) < 2 {
			return nil, fmt.Errorf("line %q", line)
		}
		var v [2]uint64
		for i, s := range f[:2] {
			if s == "unlimited" {
				v[i] = Unlimited
				continue
			}
			n, err := strconv.ParseUint(s, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("line %q", line)
			}
			v[i] = n
		}
		got = append(got, v)
	}
	return got, nil
}

// TestListIsEveryLimit: List has each resource Linux has, in order, by its
// own number, and Linux has none after them.
func TestListIsEveryLimit(t *testing.T) {
	seen := map[string]bool{}
	for i, l := range List {
		if l.Resource != i || seen[l.Name] {
			t.Errorf("%s: resource %d at %d, or twice", l.Name, l.Resource, i)
		}
		seen[l.Name] = true
		if l.Soft > l.Hard {
			t.Errorf("%s: soft above hard", l.Name)
		}
		if _, ok := callerLimits[l.Name]; !ok {
			t.Errorf("%s: no caller's value in the test", l.Name)
		}
	}
	for name, n := range map[string]int{
		"cpu": syscall.RLIMIT_CPU, "fsize": syscall.RLIMIT_FSIZE, "data": syscall.RLIMIT_DATA,
		"stack": syscall.RLIMIT_STACK, "core": syscall.RLIMIT_CORE, "nofile": syscall.RLIMIT_NOFILE,
		"as": syscall.RLIMIT_AS,
	} {
		if List[n].Name != name {
			t.Errorf("syscall's %s is %d, List has %s there", name, n, List[n].Name)
		}
	}
	var r syscall.Rlimit
	if err := syscall.Getrlimit(len(List), &r); !errors.Is(err, syscall.EINVAL) {
		t.Errorf("resource %d: got %v, want EINVAL: Linux has a limit List lacks", len(List), err)
	}
}

// TestNames: the names are the ones /proc/self/limits shows, in its order,
// as a check on the resource numbers.
func TestNames(t *testing.T) {
	text, err := os.ReadFile("/proc/self/limits")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Max cpu time", "Max file size", "Max data size", "Max stack size",
		"Max core file size", "Max resident set", "Max processes", "Max open files",
		"Max locked memory", "Max address space", "Max file locks", "Max pending signals",
		"Max msgqueue size", "Max nice priority", "Max realtime priority", "Max realtime timeout",
	}
	lines := strings.Split(strings.TrimSuffix(string(text), "\n"), "\n")[1:]
	if len(lines) != len(want) {
		t.Fatalf("%d limits in /proc/self/limits, want %d", len(lines), len(want))
	}
	for i, line := range lines {
		if name := strings.TrimSpace(line[:26]); name != want[i] {
			t.Errorf("limit %d is %q, want %q (%s)", i, name, want[i], List[i].Name)
		}
	}
}
