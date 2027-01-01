package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for text, want := range map[string]string{
		"DEPLOY_USER=deploy\n":                         "deploy",
		"DEPLOY_USER=deploy":                           "deploy",
		"# Written by the setup.\n\nDEPLOY_USER=a-b\n": "a-b",
		"\n\nDEPLOY_USER=d_1\n\n# end\n":               "d_1",
	} {
		c, err := Parse([]byte(text))
		if err != nil || c.DeployUser != want {
			t.Errorf("%q: got %q, %v; want %q", text, c.DeployUser, err, want)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	for _, text := range []string{
		"",
		"# only a comment\n",
		"DEPLOY_USER=deploy\nDEPLOY_USER=deploy\n",
		"DEPLOY_USER=deploy\nDEPLOY_USER=other\n",
		"DEPLOY_USER=root\n",
		"DEPLOY_USER=\n",
		"DEPLOY_USER=Deploy\n",
		"DEPLOY_USER=deploy \n",
		"DEPLOY_USER=deploy\r\n",
		" DEPLOY_USER=deploy\n",
		"DEPLOY_USER = deploy\n",
		"DEPLOY_USER=\"deploy\"\n",
		"DEPLOY_USER=$(id)\n",
		"export DEPLOY_USER=deploy\n",
		"DEPLOY_USER=deploy\nOTHER=1\n",
		"DEPLOY_USER=deploy\n \n",
		"DEPLOY_USER=deploy\n\x00\n",
		"DEPLOY_USER=deploy\n" + strings.Repeat("#", MaxSize),
	} {
		if c, err := Parse([]byte(text)); err == nil {
			t.Errorf("%q: took it, deploy user %q", text, c.DeployUser)
		}
	}
}

// etc makes a trusted config folder holding text as the config file.
func etc(t *testing.T, text string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "eehelper")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, File)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoad(t *testing.T) {
	c, err := Load(etc(t, "DEPLOY_USER=deploy\n"), os.Geteuid())
	if err != nil || c.DeployUser != "deploy" {
		t.Fatalf("got %q, %v", c.DeployUser, err)
	}
}

func TestLoadRefuses(t *testing.T) {
	missingFile := etc(t, "")
	os.Remove(filepath.Join(missingFile, File))
	for name, c := range map[string]struct {
		dir  string
		want string
	}{
		"no folder":      {filepath.Join(t.TempDir(), "none"), "no config: "},
		"no file":        {missingFile, "no config: "},
		"too large":      {etc(t, "DEPLOY_USER=deploy\n"+strings.Repeat("#", MaxSize)), "untrusted config: "},
		"a bad line":     {etc(t, "DEPLOY_USER=deploy\nX=1\n"), "invalid config: "},
		"untrusted file": {etc(t, "DEPLOY_USER=deploy\n"), "untrusted config: "},
	} {
		if name == "untrusted file" {
			os.Chmod(filepath.Join(c.dir, File), 0o666)
		}
		if _, err := Load(c.dir, os.Geteuid()); err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q…", name, err, c.want)
		}
	}
}
