//go:build windows

package main

import (
	"fmt"

	"golang.org/x/sys/windows/registry"
)

// proxyCmd prints the account's proxy for https from its Internet settings,
// read through the registry's API, for the desktop app's update check
// (P155a (8)); exit 1 when there is none.
func proxyCmd([]string) int {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return 1
	}
	defer k.Close()
	if on, _, err := k.GetIntegerValue("ProxyEnable"); err != nil || on == 0 {
		return 1
	}
	server, _, err := k.GetStringValue("ProxyServer")
	if err != nil {
		return 1
	}
	if p := httpsProxy(server); p != "" {
		fmt.Println(p)
		return 0
	}
	return 1
}
