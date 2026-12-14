//go:build unix

package main

import "syscall"

func execSelf(exe string, argv []string, envv []string) error {
	return syscall.Exec(exe, argv, envv)
}
