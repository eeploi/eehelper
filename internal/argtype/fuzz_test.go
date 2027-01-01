package argtype

import (
	"strings"
	"testing"
)

// Each fuzz test holds a type to a plain, hand-written check of the same rule.

func lowerDigit(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' }

func allBytes(s string, ok func(byte) bool) bool {
	for i := 0; i < len(s); i++ {
		if !ok(s[i]) {
			return false
		}
	}
	return true
}

func domainRule(s string) bool {
	labels := strings.Split(s, ".")
	if len(s) > 253 || len(labels) < 2 {
		return false
	}
	for _, l := range labels {
		if len(l) == 0 || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		if !allBytes(l, func(c byte) bool { return lowerDigit(c) || c == '-' }) {
			return false
		}
	}
	return true
}

func siteUserRule(s string) bool {
	return len(s) >= 2 && len(s) <= 32 && s[0] >= 'a' && s[0] <= 'z' &&
		strings.Contains(s[1:], "_") && allBytes(s, func(c byte) bool { return lowerDigit(c) || c == '_' })
}

func phpVersionRule(s string) bool {
	digit := func(c byte) bool { return c >= '0' && c <= '9' }
	return len(s) == 3 && digit(s[0]) && s[1] == '.' && digit(s[2])
}

func userNameRule(s string) bool {
	return len(s) >= 2 && len(s) <= 32 && s[0] >= 'a' && s[0] <= 'z' &&
		allBytes(s, func(c byte) bool { return lowerDigit(c) || c == '_' || c == '-' })
}

func fuzzType(f *testing.F, typ Type, rule func(string) bool, seeds ...string) {
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if got, want := typ.Valid(s), rule(s); got != want {
			t.Fatalf("%q: Valid %v, the rule says %v", s, got, want)
		}
	})
}

func FuzzDomain(f *testing.F) {
	fuzzType(f, Domain, domainRule, "example.com", "a-.com", "a..b", strings.Repeat("a", 64)+".com")
}

func FuzzSiteUser(f *testing.F) {
	fuzzType(f, SiteUser, siteUserRule, "shop_example", "_a", "ab", "a"+strings.Repeat("_", 32))
}

func FuzzPHPVersion(f *testing.F) {
	fuzzType(f, PHPVersion, phpVersionRule, "8.4", "84", "8.4.1")
}

func FuzzUserName(f *testing.F) {
	fuzzType(f, UserName, userNameRule, "deploy", "a", "-a", "a"+strings.Repeat("b", 32))
}
