package main

import (
	"fmt"

	"github.com/neo-stk/neopbx/neopbx-server/console/config"
)

// listener is a TCP port the start opens or must leave free, and the
// setting that names it.
type listener struct {
	port    int
	setting string
}

// startListeners are the ports of this start: the server's listeners and
// the TCP ports Asterisk takes on the same machine (SIP over TCP and TLS,
// its HTTP server for ARI), from the settings. With NEOPBX_ASTERISK off
// only the server's own.
func startListeners(cfg *config.Config) []listener {
	out := []listener{{cfg.Port, "NEOPBX_PORT (the console, the API and the web caller)"}}
	if cfg.HTTPS {
		out = append(out, listener{cfg.HTTPSPort, "NEOPBX_HTTPS_PORT (HTTPS)"}, listener{cfg.HTTPPort, "NEOPBX_HTTP_PORT (ACME and the redirect to HTTPS)"})
	}
	if cfg.ProvisioningPort > 0 {
		out = append(out, listener{cfg.ProvisioningPort, "NEOPBX_PROVISIONING_PORT (HTTPS for desk phones)"})
	}
	if cfg.ProvisioningHTTPPort > 0 {
		out = append(out, listener{cfg.ProvisioningHTTPPort, "NEOPBX_PROVISIONING_HTTP_PORT (plain HTTP for desk phones)"})
	}
	if cfg.Meetings.On {
		out = append(out,
			listener{cfg.Meetings.EventsPort, "NEOPBX_MEETINGS_EVENTS_PORT (the SFU's events)"},
			listener{cfg.Meetings.RTCTCPPort, "NEOPBX_MEETINGS_RTC_TCP_PORT (the SFU's media over TCP)"},
		)
	}
	if !cfg.Asterisk {
		return out
	}
	return append(out,
		listener{cfg.SIPPort, fmt.Sprintf("NEOPBX_SIP_PORT (Asterisk's SIP over TCP, %d)", cfg.SIPPort)},
		listener{cfg.SIPTLSPort, fmt.Sprintf("NEOPBX_SIP_TLS_PORT (Asterisk's SIP over TLS, %d)", cfg.SIPTLSPort)},
		listener{cfg.ARIPort, fmt.Sprintf("NEOPBX_ASTERISK_ARI_URL (Asterisk's HTTP server for ARI, %d)", cfg.ARIPort)},
		listener{cfg.AsteriskAMIPort, fmt.Sprintf("NEOPBX_ASTERISK_AMI_PORT (Asterisk's manager interface, %d)", cfg.AsteriskAMIPort)},
	)
}

// checkPorts refuses a start in which two listeners would take the same
// port, and names the settings of both.
func checkPorts(listeners []listener) error {
	taken := map[int]string{}
	for _, l := range listeners {
		if l.port <= 0 {
			continue
		}
		if first, ok := taken[l.port]; ok {
			return fmt.Errorf("%s and %s would both use port %d: give one of them another port", first, l.setting, l.port)
		}
		taken[l.port] = l.setting
	}
	return nil
}
