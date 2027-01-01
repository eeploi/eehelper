// Package programtest gives tests a program.Runner that runs nothing.
package programtest

import "github.com/eeploi/eehelper/internal/program"

// Runner notes each program it is asked to run, and answers with Output and
// Err.
type Runner struct {
	Calls  []program.Program
	Output []byte
	Err    error
}

func (r *Runner) Run(p program.Program) ([]byte, error) {
	r.Calls = append(r.Calls, p)
	return r.Output, r.Err
}
