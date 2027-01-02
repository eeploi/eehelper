package pool

import (
	"regexp"
	"strings"
	"testing"

	"github.com/eeploi/eehelper/internal/argtype"
	"github.com/eeploi/eehelper/internal/nginx"
)

// plain is what a value in the pool may hold: nothing PHP-FPM's config reads
// as more than a name, no space, =, ;, quote, bracket, $ or line break.
var plain = regexp.MustCompile(`^[a-z0-9._-]+$`)

// FuzzText: for any site user and PHP version the types accept, and any
// nginx user nginx.conf's user line gives, the pool has the golden file's
// lines, with only the names changed.
func FuzzText(f *testing.F) {
	want := golden(f)
	f.Add("8.4", "shop_example", "nginx")
	f.Add("0.0", "a_", "www-data")
	f.Add("7.4", "x_8", "_a-b")
	f.Add("8.4", "shop_example", "nginx;\nuser = root")
	f.Add("8.4", "shop_example]\n[www", "nginx")
	f.Fuzz(func(t *testing.T, v, user, name string) {
		ngUser, _, err := nginx.ParseUser([]byte("user " + name + ";\n"))
		if err != nil || !argtype.SiteUser.Valid(user) || !argtype.PHPVersion.Valid(v) {
			return
		}
		for _, value := range []string{v, user, ngUser} {
			if !plain.MatchString(value) {
				t.Fatalf("a type took %q", value)
			}
		}
		got := string(Text(v, user, ngUser))
		exp := strings.NewReplacer("shop_example", user, "8.4", v, "= nginx", "= "+ngUser).Replace(want)
		if got != exp {
			t.Fatalf("%s %s %s:\n%s", v, user, ngUser, got)
		}
	})
}
