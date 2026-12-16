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

// OwnFolder reports whether the program may write into dir: on Windows only
// a folder of the running account's own (see account_windows.go).
func OwnFolder(string) bool { return true }
