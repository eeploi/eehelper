//go:build !linux

package ttytest

import (
	"os"
	"testing"
)

// Open skips the test: terminals for tests are made on Linux only.
func Open(t testing.TB) *os.File {
	t.Skip("terminals for tests: Linux only")
	return nil
}
