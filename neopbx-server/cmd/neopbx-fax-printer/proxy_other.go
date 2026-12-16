//go:build !windows

package main

// proxyCmd: the system's proxy is Windows' only to read here; elsewhere the
// app reads its own.
func proxyCmd([]string) int { return 1 }
