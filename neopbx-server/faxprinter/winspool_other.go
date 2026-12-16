//go:build !windows

package faxprinter

import "errors"

func deletePrinter(string, string) error {
	return errors.New("faxprinter: Windows printers are Windows only")
}

// WindowsQueue is the Windows printer's queue; elsewhere there is none.
func WindowsQueue(func() string) SpoolQueue { return nil }

func printerDescriptor(string) (string, error) {
	return "", errors.New("faxprinter: Windows printers are Windows only")
}

func runsElevated() bool { return false }
