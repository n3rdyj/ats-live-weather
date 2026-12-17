//go:build !windows

package main

import "errors"

func IsAutoStartEnabled() bool {
	return false
}

func SetAutoStartEnabled(_ bool) error {
	return errors.New("Start with Windows is only supported on Windows")
}
