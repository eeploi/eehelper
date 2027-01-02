package argtype

import (
	"strings"
	"testing"
)

func check(t *testing.T, typ Type, good, bad []string) {
	t.Helper()
	for _, s := range good {
		if !typ.Valid(s) {
			t.Errorf("refused %q", s)
		}
	}
	for _, s := range bad {
		if typ.Valid(s) {
			t.Errorf("took %q", s)
		}
	}
}

func TestDomain(t *testing.T) {
	label63 := strings.Repeat("a", 63)
	// 63+1+63+1+63+1+61 = 253 bytes.
	long := label63 + "." + label63 + "." + label63 + "." + strings.Repeat("b", 61)
	check(t, Domain,
		[]string{"example.com", "a.b", "shop.example.co.uk", "x-1.example.com", "1.2", "xn--bcher-kva.example", label63 + ".com", long},
		[]string{"", "com", "Example.com", "example.com.", ".example.com", "example..com", "-a.com", "a-.com", "a.-com",
			"a_b.com", "a b.com", "a.com\n", "*.example.com", "ex/ample.com", "éxample.com", label63 + "a.com", long + "b"})
}

func TestSiteUser(t *testing.T) {
	check(t, SiteUser,
		[]string{"a_", "shop_example", "a_b_c", "x1_2", "a" + strings.Repeat("_", 31)},
		[]string{"", "a", "ab", "_ab", "1_a", "Ab_c", "a-b", "a_b-c", "a_b\n", "a" + strings.Repeat("_", 32), "www-data", "root"})
}

func TestPHPVersion(t *testing.T) {
	check(t, PHPVersion,
		[]string{"8.4", "7.0", "0.0"},
		[]string{"", "8", "8.", "84", "8.4.1", "10.1", "8,4", "a.b", "8.4\n"})
}

func TestUserName(t *testing.T) {
	check(t, UserName,
		[]string{"deploy", "ab", "a-b", "a_b", "a1", "a" + strings.Repeat("b", 31)},
		[]string{"", "a", "1a", "-a", "_a", "Deploy", "de ploy", "deploy\n", "a.b", "a" + strings.Repeat("b", 32)})
}

func TestWorkerName(t *testing.T) {
	check(t, WorkerName,
		[]string{"queue", "a", "0", "horizon-2", "a--b", "a-", strings.Repeat("a", 63)},
		[]string{"", "-a", "Queue", "a.b", "a_b", "a b", "a/b", "a\n", "é", strings.Repeat("a", 64)})
}

func TestPath(t *testing.T) {
	check(t, Path,
		[]string{"/a", "/srv/sites/shop_example/shop.example/current", "/a/.b", "/a/..b", "/a/...", "/a/b.", "/A-Z_0.9",
			"/" + strings.Repeat("a", 254)},
		[]string{"", "/", "a", "a/b", "//a", "/a/", "/a//b", "/.", "/..", "/a/.", "/a/..", "/a/../b", "/a/./b", "/a b", "/a\n",
			"/a%b", "/a;b", "/a:b", "/é", "/" + strings.Repeat("a", 255)})
}

func TestProcesses(t *testing.T) {
	check(t, Processes,
		[]string{"1", "9", "10", "19", "20", "29", "30", "32"},
		[]string{"", "0", "00", "01", "33", "40", "99", "100", "-1", "+1", "1 ", "1\n", "a"})
}

func TestZeroTypeTakesNothing(t *testing.T) {
	var zero Type
	if zero.Valid("") || zero.Valid("a") {
		t.Fatal("the zero Type took a value")
	}
}

// TestNewRefusesStrayParen: an expr that closes the anchored group early would
// match anything after its "|".
func TestNewRefusesStrayParen(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("New took an expr with a stray )")
		}
	}()
	New(`[a-z]+)|(?:.*`, 10)
}

// TestNewRefusesACapOver255: no type takes an argument longer than MaxLen.
func TestNewRefusesACapOver255(t *testing.T) {
	for _, max := range []int{0, MaxLen + 1} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("New took max %d", max)
				}
			}()
			New(`a`, max)
		}()
	}
	New(`a`, MaxLen)
}

func TestNewAnchorsEveryBranch(t *testing.T) {
	typ := New(`a|b`, 10)
	for _, s := range []string{"xa", "ax", "bx", "xb"} {
		if typ.Valid(s) {
			t.Errorf("took %q", s)
		}
	}
}
