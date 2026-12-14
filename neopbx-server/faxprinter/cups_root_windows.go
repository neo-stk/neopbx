//go:build windows

package faxprinter

import "errors"

// On Windows the printer is Windows' own (windows.go): there is no CUPS admin step.
func (c *CUPS) rootStep(string, string) (string, error) {
	return "", errors.New("faxprinter: CUPS's admin step is for Linux and macOS")
}

// IsSystemAdmin is for CUPS's accounts on Linux and macOS.
func IsSystemAdmin(string) bool { return false }
