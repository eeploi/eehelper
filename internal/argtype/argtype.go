// Package argtype holds the kinds of argument the commands share, each with
// its pattern and its length cap.
package argtype

import "regexp"

// Type is a kind of argument. Only New makes one, so every pattern is anchored.
type Type struct {
	pattern *regexp.Regexp
	max     int
}

// MaxLen caps every argument, whatever its type.
const MaxLen = 255

// New makes a Type: a value must match expr as a whole and be at most max
// bytes. expr must compile alone first, so a stray ")" can't close the
// anchored group early.
//
// D-1: max is at most MaxLen, so no type takes a longer argument.
func New(expr string, max int) Type {
	regexp.MustCompile(expr)
	if max < 1 || max > MaxLen {
		panic("argtype: max must be 1 to 255")
	}
	return Type{regexp.MustCompile(`^(?:` + expr + `)$`), max}
}

// Valid reports whether s is a value of this type. The zero Type takes nothing.
func (t Type) Valid(s string) bool {
	return t.pattern != nil && len(s) <= t.max && t.pattern.MatchString(s)
}

// D-17: the types the commands share, in one place.
var (
	// Domain is a domain name with at least two labels, in lower case. A label
	// is at most 63 bytes, with no "-" at either end; the whole at most 253.
	Domain = New(`[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+`, 253)

	// SiteUser is a site user's name: a letter first, then a-z, 0-9 and _,
	// with at least one _, at most 32 bytes. No standard user or group has one.
	SiteUser = New(`[a-z][a-z0-9]*_[a-z0-9_]*`, 32)

	// PHPVersion is a PHP version like 8.4.
	PHPVersion = New(`[0-9]\.[0-9]`, 3)

	// UserName is the deploy user's name, and what SUDO_USER must look like.
	UserName = New(`[a-z][a-z0-9_-]{1,31}`, 32)

	// WorkerName is the name the app gives a worker: a-z, 0-9 and -, not
	// starting with -, at most 63 bytes. It has no _, as a site user has no -.
	WorkerName = New(`[a-z0-9][a-z0-9-]*`, 63)

	// Path is an absolute path of parts made of A-Z, a-z, 0-9, ., _ and -.
	// No part is empty, . or .., so it has no // and no / at the end.
	Path = New(`(?:/(?:[A-Za-z0-9_-][A-Za-z0-9._-]*|\.[A-Za-z0-9_-][A-Za-z0-9._-]*|\.\.[A-Za-z0-9._-]+))+`, MaxLen)

	// Processes is how many processes a worker runs: 1 to 32.
	Processes = New(`[1-9]|[12][0-9]|3[0-2]`, 2)
)
