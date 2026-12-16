//go:build darwin || freebsd
// +build darwin freebsd

package main

import "syscall"

const ioctlReadTermios = syscall.TIOCGETA
