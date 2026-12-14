//go:build windows

package main

import (
	"fmt"
	"os"
)

func cupsSetupCmd([]string) int {
	fmt.Fprintln(os.Stderr, "cups-setup is for Linux and macOS")
	return 2
}
