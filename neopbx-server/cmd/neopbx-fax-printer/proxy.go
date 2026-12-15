package main

import (
	"regexp"
	"strings"
)

// proxyAddressRE is a proxy's host and port, nothing else.
var proxyAddressRE = regexp.MustCompile(`^([A-Za-z0-9.\-]{1,253}|\[[0-9A-Fa-f:.]{2,45}\]):[0-9]{1,5}$`)

// httpsProxy reads Windows' ProxyServer setting for https: one address for
// every protocol ("host:port"), or a list per protocol
// ("http=host:port;https=host:port"), of which only the https one is for
// https; "" when there is none.
func httpsProxy(server string) string {
	server = strings.TrimSpace(server)
	if !strings.Contains(server, "=") {
		if proxyAddressRE.MatchString(server) {
			return server
		}
		return ""
	}
	for _, part := range strings.Split(server, ";") {
		scheme, address, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && strings.EqualFold(scheme, "https") && proxyAddressRE.MatchString(address) {
			return address
		}
	}
	return ""
}
