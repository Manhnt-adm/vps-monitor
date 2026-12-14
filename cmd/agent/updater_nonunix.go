//go:build !unix

package main

import "errors"

func execSelf(exe string, argv []string, envv []string) error {
	return errors.New("self-exec restart is only supported on Unix systems")
}
