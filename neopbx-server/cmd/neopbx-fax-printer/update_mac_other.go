//go:build !darwin

package main

// The step is macOS' only: elsewhere nothing answers.
func newMacSystem() macSystem { return nil }
