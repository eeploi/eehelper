module github.com/eeploi/eehelper

go 1.27.0

// D-8: the Go that builds every binary. Never one without the os.Root fix
// (CVE-2026-39822): 1.25.12, 1.26.5 or newer.
toolchain go1.27.5

// D-6: only golang.org/x/crypto and golang.org/x/sys, vendored.
require golang.org/x/crypto v0.62.0

require golang.org/x/sys v0.51.0 // indirect
