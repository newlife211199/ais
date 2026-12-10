//go:build darwin

package ais

import "syscall"

const menuGetTermios = syscall.TIOCGETA
const menuSetTermios = syscall.TIOCSETA
