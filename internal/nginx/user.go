package nginx

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/eeploi/eehelper/internal/trust"
)

const (
	// Dir is nginx's config folder, and Conf its main file.
	Dir  = "/etc/nginx"
	Conf = "nginx.conf"
	// Available holds the vhosts, and Enabled the links nginx reads, in Dir.
	Available = "sites-available"
	Enabled   = "sites-enabled"
	// LogDir is where nginx writes its logs, as root.
	LogDir = "/var/log/nginx"
	// MaxConf caps the main file.
	MaxConf = 64 << 10
	// DefaultUser is who nginx runs as without a user line.
	DefaultUser = "www-data"
)

var (
	// A line that starts with the user directive.
	userStart = regexp.MustCompile(`^\s*user(\s|;|$)`)
	// The whole line: user <name> [<group>]; and maybe a comment.
	userLine = regexp.MustCompile(`^\s*user\s+([a-z_][a-z0-9_-]{0,31})(?:\s+([a-z_][a-z0-9_-]{0,31}))?\s*;\s*(?:#.*)?$`)
)

// VHost is the vhost file of domain.
func VHost(domain string) string { return Dir + "/" + Available + "/" + domain }

// User reads who nginx runs as from nginx.conf in the folder dir, through
// trust: owner is who must own the folder and the file (D-13).
func User(dir string, owner int) (user, group string, err error) {
	data, err := trust.ReadFile(dir, owner, Conf, MaxConf)
	if err != nil {
		return "", "", err
	}
	user, group, err = ParseUser(data)
	if err != nil {
		return "", "", fmt.Errorf("%s/%s: %w", dir, Conf, err)
	}
	return user, group, nil
}

// ParseUser reads nginx's user and group from the text of nginx.conf.
//
// D-22: the one line that starts with user. Without one, www-data. Without
// a group, the group of the user's name, as nginx does. A second user line,
// a user line that doesn't read as user <name> [<group>]; and root are
// refused.
func ParseUser(conf []byte) (user, group string, err error) {
	if len(conf) > MaxConf {
		return "", "", fmt.Errorf("larger than %d bytes", MaxConf)
	}
	user = DefaultUser
	found := false
	for i, line := range strings.Split(string(conf), "\n") {
		if !userStart.MatchString(line) {
			continue
		}
		if found {
			return "", "", fmt.Errorf("line %d: a second user line", i+1)
		}
		m := userLine.FindStringSubmatch(line)
		if m == nil {
			return "", "", fmt.Errorf("line %d: not user <name> [<group>];", i+1)
		}
		user, group, found = m[1], m[2], true
	}
	if group == "" {
		group = user
	}
	if user == "root" || group == "root" {
		return "", "", errors.New("nginx runs as root")
	}
	return user, group, nil
}
