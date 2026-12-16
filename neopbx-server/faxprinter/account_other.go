//go:build !windows

package faxprinter

import "errors"

// AccountSID is a Windows account's security identifier.
func AccountSID(string) (string, error) {
	return "", errors.New("faxprinter: accounts by SID are Windows only")
}

// AccountAppData is an account's AppData folders: Windows only.
func AccountAppData(string) (roaming, local string) { return "", "" }

// RoamingRedirected reports a roaming AppData outside the profile: Windows only.
func RoamingRedirected(string) bool { return false }

// MayChange reports whether the program may write and delete in a folder:
// on Windows a program with the administrators' rights only in its own
// account's folders (see account_windows.go).
func MayChange(string) bool { return true }
