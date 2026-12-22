package discord

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// TestURLEnv points a test stack's server at a fake Discord (discordfake,
// which devseed runs) instead of discord.com. Every bot's token goes to
// that address, so TestAddress refuses it on a server people use.
const TestURLEnv = "NEOPBX_TEST_DISCORD_URL"

// TestAddress reads TestURLEnv: the addresses of the fake's REST API and
// gateway, both "" when it is not set. It takes only an address of this
// machine, and only on a test stack: a server that writes its mails into a
// folder (NEOPBX_MAIL_SINK_DIR, given as mailSink) instead of sending them.
func TestAddress(getenv func(string) string, mailSink string) (api, gateway string, err error) {
	v := strings.TrimSuffix(getenv(TestURLEnv), "/")
	if v == "" {
		return "", "", nil
	}
	if mailSink == "" {
		return "", "", fmt.Errorf("%s is set, which only a test stack may use (it sends the Discord bots to a fake Discord); remove it, or run as a test stack with NEOPBX_MAIL_SINK_DIR", TestURLEnv)
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "http" || u.Path != "" || u.User != nil || !net.ParseIP(u.Hostname()).IsLoopback() {
		return "", "", fmt.Errorf("%s must be the http address of a fake Discord on this machine, such as http://127.0.0.1:20001", TestURLEnv)
	}
	return v + "/api/v10", "ws://" + u.Host + "/gateway", nil
}
