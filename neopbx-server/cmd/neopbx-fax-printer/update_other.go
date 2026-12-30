//go:build !windows

package main

import "errors"

// The update steps are Windows' only: elsewhere every question fails.
type noUpdate struct{}

func newUpdateSystem() updateSystem { return noUpdate{} }

var errWindowsOnly = errors.New("the update steps are Windows only")

func (noUpdate) alive(int) bool                           { return false }
func (noUpdate) running(string, string) (int, int, error) { return 0, 0, errWindowsOnly }
func (noUpdate) elevate(string, []string) (int, error)    { return 0, errWindowsOnly }
func (noUpdate) makeAdminDir(string, bool) error          { return errWindowsOnly }
func (noUpdate) letAccountsRead(string) error             { return errWindowsOnly }
func (noUpdate) proveAdminDir(string, bool) error         { return errWindowsOnly }
func (noUpdate) noLinks(string) error                     { return errWindowsOnly }
func (noUpdate) start(string, []string) (int, error)      { return 0, errWindowsOnly }
func (noUpdate) startGUI(string, []string) (int, error)   { return 0, errWindowsOnly }
func (noUpdate) run(string, []string) (int, error)        { return 0, errWindowsOnly }
func (noUpdate) msiexec() string                          { return "" }
func (noUpdate) holdStarts() func()                       { return func() {} }
