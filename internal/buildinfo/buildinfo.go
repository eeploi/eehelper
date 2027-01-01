// Package buildinfo holds what bin/build sets with -ldflags: the version and the commit.
package buildinfo

import "runtime"

// Version and Commit are set by bin/build. A plain go build leaves these.
var (
	Version = "dev"
	Commit  = "unknown"
)

// GoVersion is the Go release that built the binary.
func GoVersion() string { return runtime.Version() }
