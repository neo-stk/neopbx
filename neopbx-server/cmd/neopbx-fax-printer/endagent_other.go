//go:build !windows

package main

import "errors"

// endAgentPrograms is the Windows uninstaller's (see endagent_windows.go).
func endAgentPrograms(string) (int, error) {
	return 0, errors.New("ending the printer at sign-in by its path is for Windows")
}
