//go:build windows

package faxprinter

import "golang.org/x/sys/windows/registry"

// AccountRunKey is HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Run.
type AccountRunKey struct{}

const runKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`

func (AccountRunKey) Set(name, value string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(name, value)
}

func (AccountRunKey) Delete(name string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	if err := k.DeleteValue(name); err != nil && err != registry.ErrNotExist {
		return err
	}
	return nil
}
