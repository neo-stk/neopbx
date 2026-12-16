//go:build !windows

package main

import "errors"

func windowsDoNotDisturb() (bool, error) { return false, errors.New("Windows only") }
