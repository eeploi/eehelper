package siteuser

import (
	"path/filepath"
	"time"

	"github.com/eeploi/eehelper/internal/program"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/sites"
	"github.com/eeploi/eehelper/internal/trust"
)

// ReleasesOwnTimeout is the most find may run: a release can hold tens of
// thousands of folders, each with its own chown.
const ReleasesOwnTimeout = 10 * time.Minute

// ReleasesOwn gives the site's releases back to the site user user.
//
// D-25: only with the kernel's hard link protection on. The site folder and
// its releases folder are real folders. find runs in the site folder that
// was checked, held open, and changes only folders, and single-link files
// and links, that root or the deploy user owns. A link is changed itself,
// never followed.
func ReleasesOwn(env Env, user string) error {
	s, err := siteUser(env, user)
	if err != nil {
		return err
	}
	sys := env.System
	proc, err := trust.Open(sys.ProcFS, sys.UID)
	if err != nil {
		return refuse(err)
	}
	on, err := proc.ReadFile("protected_hardlinks", 16)
	proc.Close()
	if err != nil {
		return refuse(err)
	}
	if string(on) != "1\n" {
		return refusal.New("fs.protected_hardlinks is off, refusing")
	}
	srv, err := trust.Open(sys.Srv, sys.UID)
	if err != nil {
		return refuse(err)
	}
	defer srv.Close()
	homes, err := srv.Sub(filepath.Base(sites.HomeRoot), false)
	if err != nil {
		return refuse(err)
	}
	defer homes.Close()
	// D-25: the site user owns its home and all in it, and could swap a
	// folder for a link. Each folder is opened as it was checked, and find
	// starts in the one held open, whatever its path names by then.
	home, _, err := homes.Folder(user)
	if err != nil {
		return refusal.New("no home folder: %v", err)
	}
	defer home.Close()
	site, _, err := trust.Folder(home, s.Domain)
	if err != nil {
		return refusal.New("no site folder: %v", err)
	}
	defer site.Close()
	releases, _, err := trust.Folder(site, "releases")
	if err != nil {
		return refusal.New("no releases folder: %v", err)
	}
	releases.Close()
	dir, err := site.Open(".")
	if err != nil {
		return refuse(err)
	}
	defer dir.Close()
	out, err := env.Programs.Run(program.Program{
		Path: find,
		Args: []string{"releases", "-depth",
			"(", "-user", "root", "-o", "-user", env.DeployUser, ")",
			"(", "-type", "d", "-o", "-links", "1", "(", "-type", "f", "-o", "-type", "l", ")", ")",
			"-execdir", chown, "-h", user + ":", "--", "{}", "+"},
		Dir:     dir,
		Timeout: ReleasesOwnTimeout,
	})
	return printOut(env.Stdout, out, err)
}
