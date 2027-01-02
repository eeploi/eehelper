package sites

import (
	"slices"
	"strings"
	"testing"

	"github.com/eeploi/eehelper/internal/argtype"
)

// FuzzParse: no input panics. A file taken has a valid domain and the user's
// home, maybe the domain's vhost, the user's pool and its scheduler's cron
// file, and every line that isn't skipped sets one of them, each once.
func FuzzParse(f *testing.F) {
	f.Add([]byte(good))
	f.Add([]byte(good + "VHOST=/etc/nginx/sites-available/shop.example\n"))
	f.Add([]byte(good + "POOL=/etc/php/8.4/fpm/pool.d/shop_example.conf\n"))
	f.Add([]byte(good + "POOL=/etc/php/8.4/fpm/pool.d/shop_other.conf\n"))
	f.Add([]byte(good + "SCHEDULER=/etc/cron.d/site-shop_example\n"))
	f.Add([]byte(good + "SCHEDULER=/etc/cron.d/site-shop_other\n"))
	f.Add([]byte("DOMAIN=a.b\nHOME=/srv/sites/shop_example\nDOMAIN=a.b\n"))
	f.Add([]byte("DOMAIN=a.b\nHOME=/srv/sites/shop_other\n"))
	f.Add([]byte("HOME=/srv/sites/shop_example\n"))
	f.Add([]byte("VHOST=/etc/nginx/sites-available/c.d\nDOMAIN=a.b\nHOME=/srv/sites/shop_example\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := Parse("shop_example", data)
		if err != nil {
			return
		}
		if len(data) > MaxSize || !argtype.Domain.Valid(s.Domain) || s.PHP != "" && !argtype.PHPVersion.Valid(s.PHP) {
			t.Fatalf("took %q: %+v", data, s)
		}
		vhost := "VHOST=/etc/nginx/sites-available/" + s.Domain
		pool := "POOL=/etc/php/" + s.PHP + "/fpm/pool.d/shop_example.conf"
		scheduler := "SCHEDULER=/etc/cron.d/site-shop_example"
		var set []string
		for _, line := range strings.Split(string(data), "\n") {
			if line == "" || line[0] == '#' {
				continue
			}
			if line != "DOMAIN="+s.Domain && line != "HOME=/srv/sites/shop_example" && line != vhost && line != pool && line != scheduler {
				t.Fatalf("took %q with the line %q", data, line)
			}
			if slices.Contains(set, line) {
				t.Fatalf("took %q with the line %q twice", data, line)
			}
			set = append(set, line)
		}
		want := 2
		if s.VHost {
			want++
		}
		if s.PHP != "" {
			want++
		}
		if s.Scheduler {
			want++
		}
		if len(set) != want || s.VHost != slices.Contains(set, vhost) || (s.PHP != "") != slices.Contains(set, pool) ||
			s.Scheduler != slices.Contains(set, scheduler) {
			t.Fatalf("took %q with the lines %q: %+v", data, set, s)
		}
	})
}
