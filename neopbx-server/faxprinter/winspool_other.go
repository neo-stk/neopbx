//go:build !windows

package faxprinter

import "errors"

func deletePrinter(string, string) error {
	return errors.New("faxprinter: Windows printers are Windows only")
}

// WindowsQueue is the Windows printer's queue; elsewhere there is none.
func WindowsQueue(func() string) SpoolQueue { return nil }

// WindowsJobs counts a Windows printer's jobs; elsewhere there are none.
func WindowsJobs(string) (int, error) {
	return 0, errors.New("faxprinter: Windows printers are Windows only")
}

// DeleteOwnPrinter removes a Windows printer; elsewhere there is none.
func DeleteOwnPrinter(name, sid string) error { return deletePrinter(name, sid) }
