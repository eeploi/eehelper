// Package config reads eehelper's config file.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/eeploi/eehelper/internal/argtype"
	"github.com/eeploi/eehelper/internal/trust"
)

const (
	// Dir is the config folder, and File the config file in it.
	Dir  = "/etc/eehelper"
	File = "eehelper.conf"
	// MaxSize caps the config file.
	MaxSize = 4096
)

// Config is what the config file sets.
type Config struct {
	// DeployUser is the one user that may call eehelper, through sudo. The
	// setup writes it; the code has no default.
	DeployUser string
}

// Load reads the config file in the folder dir, which must be trusted, like
// the file: owner is who must own both (D-13).
func Load(dir string, owner int) (Config, error) {
	path := filepath.Join(dir, File)
	d, err := trust.Open(dir, owner)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Config{}, fmt.Errorf("no config: %s", path)
		}
		return Config{}, fmt.Errorf("untrusted config: %w", err)
	}
	defer d.Close()
	data, err := d.ReadFile(File, MaxSize)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Config{}, fmt.Errorf("no config: %s", path)
		}
		return Config{}, fmt.Errorf("untrusted config: %w", err)
	}
	c, err := Parse(data)
	if err != nil {
		return Config{}, fmt.Errorf("invalid config: %s: %w", path, err)
	}
	return c, nil
}

// Parse reads the config's text.
//
// D-14: line by line, never run. DEPLOY_USER=<name> exactly once; blank lines
// and lines that start with # are skipped; any other line is refused.
func Parse(data []byte) (Config, error) {
	if len(data) > MaxSize {
		return Config{}, fmt.Errorf("larger than %d bytes", MaxSize)
	}
	var c Config
	for i, line := range strings.Split(string(data), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, ok := strings.CutPrefix(line, "DEPLOY_USER=")
		if !ok || !argtype.UserName.Valid(name) {
			return Config{}, fmt.Errorf("line %d is not DEPLOY_USER=<name>", i+1)
		}
		if c.DeployUser != "" {
			return Config{}, fmt.Errorf("line %d sets DEPLOY_USER again", i+1)
		}
		if name == "root" {
			return Config{}, errors.New("the deploy user can't be root")
		}
		c.DeployUser = name
	}
	if c.DeployUser == "" {
		return Config{}, errors.New("no DEPLOY_USER line")
	}
	return c, nil
}
