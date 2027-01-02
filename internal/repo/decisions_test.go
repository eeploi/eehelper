// Package repo tests the repository's own files: DECISIONS.md against the
// D-n comments in the code, CHANGELOG.md, and the imports.
package repo

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// root is the folder with go.mod.
func root(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test")
		}
		dir = parent
	}
}

var (
	entryRe   = regexp.MustCompile(`^## (D-([1-9][0-9]*)): \S`)
	fieldRe   = regexp.MustCompile(`^- \*\*([A-Za-z ]+):\*\* \S`)
	whereRe   = regexp.MustCompile("^- \\*\\*Where:\\*\\* `[^`]+`(, `[^`]+`)*$")
	commentRe = regexp.MustCompile(`(?:^|\s)(?://|#) (D-[0-9]+):`)
	kinds     = []string{"decision", "accepted risk", "known limit"}
	// The fields of an entry, in this order; the first four in every entry.
	fields = []string{"Kind", "Decided", "What", "Why", "Accepted", "Replaced by", "Where"}
)

// TestDecisions: DECISIONS.md has its headings in order, each entry its fields
// in order, and every file an entry's Where names has a comment "// D-n:"
// (or "# D-n:") for it; every such comment names an entry whose Where names
// its file.
func TestDecisions(t *testing.T) {
	dir := root(t)
	data, err := os.ReadFile(filepath.Join(dir, "DECISIONS.md"))
	if err != nil {
		t.Fatal(err)
	}
	intro := []string{"## For reviewers and audits", "## How entries work"}
	headings := 0
	id := ""                       // the entry being read
	next := 0                      // the index in fields the next field may have
	where := map[string][]string{} // D-n: the files its Where names
	ids := map[string]bool{}
	for no, line := range strings.Split(string(data), "\n") {
		at := "DECISIONS.md:" + strconv.Itoa(no+1)
		if strings.HasPrefix(line, "##") {
			if id != "" && next < 4 {
				t.Errorf("%s: %s lacks %s", at, id, fields[next])
			}
			id = ""
			if headings < len(intro) {
				if line != intro[headings] {
					t.Errorf("%s: want %q", at, intro[headings])
				}
				headings++
				continue
			}
			m := entryRe.FindStringSubmatch(line)
			if m == nil {
				t.Errorf("%s: not a heading ## D-n: title", at)
				continue
			}
			headings++
			if want := "D-" + strconv.Itoa(headings-len(intro)); m[1] != want {
				t.Errorf("%s: %s where %s comes", at, m[1], want)
			}
			id, next = m[1], 0
			ids[id] = true
			continue
		}
		if id == "" || line == "" {
			continue
		}
		m := fieldRe.FindStringSubmatch(line)
		if m == nil {
			t.Errorf("%s: %s has a line that is not a field", at, id)
			continue
		}
		i := slices.Index(fields, m[1])
		if i < next || (next < 4 && i != next) {
			t.Errorf("%s: %s: field %s out of place", at, id, m[1])
			continue
		}
		next = i + 1
		switch m[1] {
		case "Kind":
			if kind := strings.TrimPrefix(line, "- **Kind:** "); !slices.Contains(kinds, kind) {
				t.Errorf("%s: %s: kind %q", at, id, kind)
			}
		case "Where":
			if !whereRe.MatchString(line) {
				t.Errorf("%s: %s: not a Where line: `file`, `file` …", at, id)
				continue
			}
			for _, f := range strings.Split(strings.TrimPrefix(line, "- **Where:** "), ", ") {
				f = strings.Trim(f, "`")
				if strings.HasSuffix(f, ".md") {
					t.Errorf("%s: %s: Where names %s, but Markdown is not read for comments", at, id, f)
				}
				where[id] = append(where[id], f)
			}
		}
	}
	if id != "" && next < 4 {
		t.Errorf("DECISIONS.md: %s lacks %s", id, fields[next])
	}
	if headings < len(intro) {
		t.Errorf("DECISIONS.md: no heading %q", intro[headings])
	}

	// The comments in the code, by file.
	comments := map[string][]string{}
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch rel {
			case ".git", "vendor", "dist":
				return filepath.SkipDir
			}
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			// Another module or checkout inside this one, such as a worktree.
			if rel != "." && (exists(filepath.Join(path, "go.mod")) || exists(filepath.Join(path, ".git"))) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(rel, ".md") || !d.Type().IsRegular() {
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range commentRe.FindAllStringSubmatch(string(text), -1) {
			comments[rel] = append(comments[rel], m[1])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for id, files := range where {
		for _, f := range files {
			if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
				t.Errorf("%s: Where names %s, which does not exist", id, f)
			} else if !slices.Contains(comments[f], id) {
				t.Errorf("%s has no %s comment, which DECISIONS.md names it for", f, id)
			}
		}
	}
	for f, list := range comments {
		for _, id := range list {
			if !ids[id] {
				t.Errorf("%s: %s is not in DECISIONS.md", f, id)
			} else if !slices.Contains(where[id], f) {
				t.Errorf("%s: %s's Where does not name %s", f, id, f)
			}
		}
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
