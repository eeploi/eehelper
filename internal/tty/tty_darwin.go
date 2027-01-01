package tty

import "syscall"

// eehelper runs on Linux; this builds the tests on a Mac.
const getTermios = syscall.TIOCGETA
