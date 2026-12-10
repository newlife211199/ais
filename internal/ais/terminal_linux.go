//go:build linux

package ais

import "syscall"

const menuGetTermios = syscall.TCGETS
const menuSetTermios = syscall.TCSETS
