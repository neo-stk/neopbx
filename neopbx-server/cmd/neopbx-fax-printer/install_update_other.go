//go:build !linux

package main

// The update of a deb or rpm is for Linux (install_update.go).
func installUpdateCmd([]string) int { return 1 }
func finishUpdateCmd([]string) int  { return 1 }
func canInstallUpdateCmd() int      { return 1 }
