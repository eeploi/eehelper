package repo

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// D-10: CHANGELOG.md starts with "## Unreleased", then one "## x.y.z" per
// release, and no heading has a date.
func TestChangelog(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(root(t), "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	version := regexp.MustCompile(`^## [0-9]+\.[0-9]+\.[0-9]+$`)
	var headings []string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "## ") {
			headings = append(headings, line)
		}
	}
	if len(headings) == 0 || headings[0] != "## Unreleased" {
		t.Fatalf("the first heading is not ## Unreleased: %q", headings)
	}
	for _, h := range headings[1:] {
		if !version.MatchString(h) {
			t.Errorf("heading %q: not ## x.y.z", h)
		}
	}
}
