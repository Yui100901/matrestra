//go:build !windows

package main

import "errors"

func runService([]string) error { return errors.New("Windows only") }
