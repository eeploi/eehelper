package vhost

import (
	"regexp"
	"strings"
	"testing"

	"github.com/eeploi/eehelper/internal/argtype"
)

// plain is what a value in the vhost may hold: nothing nginx reads as more
// than a name, no space, ;, {, }, #, quote, $ or \.
var plain = regexp.MustCompile(`^[a-z0-9._-]+$`)

// FuzzText: for any domain, site user and PHP version the types accept, the
// vhost has the golden file's lines, with only the names changed.
func FuzzText(f *testing.F) {
	want := golden(f)
	f.Add("shop.example", "shop_example", "8.4")
	f.Add("a.b", "a_", "0.0")
	f.Add("shop_example.example", "shop.example", "8.4")
	f.Add("8.4.example", "x_8", "7.4")
	f.Add("shop.example;\n}", "shop_example", "8.4")
	f.Fuzz(func(t *testing.T, domain, user, php string) {
		if !argtype.Domain.Valid(domain) || !argtype.SiteUser.Valid(user) || !argtype.PHPVersion.Valid(php) {
			return
		}
		for _, v := range []string{domain, user, php} {
			if !plain.MatchString(v) {
				t.Fatalf("a type took %q", v)
			}
		}
		got := string(Text(domain, user, php))
		exp := strings.NewReplacer("shop.example", domain, "shop_example", user, "8.4", php).Replace(want)
		if got != exp {
			t.Fatalf("%s %s %s:\n%s", domain, user, php, got)
		}
		if strings.Count(got, "\n") != strings.Count(want, "\n") {
			t.Fatalf("%s %s %s: %d lines", domain, user, php, strings.Count(got, "\n"))
		}
	})
}
