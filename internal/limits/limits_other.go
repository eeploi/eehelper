//go:build !linux

// Package limits gives every resource limit a fixed value, so the caller's
// limits don't count. eehelper runs on Linux; elsewhere it builds for tests.
package limits

import "errors"

// Set refuses: the list of limits is Linux's.
func Set() error {
	return errors.New("resource limits are set only on Linux")
}
