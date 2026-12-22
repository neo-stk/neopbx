package discord

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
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

// localDialer connects to addresses of this machine only. It checks the
// address a name led to, not the name.
func localDialer() *net.Dialer {
	return &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil || !net.ParseIP(host).IsLoopback() {
			return fmt.Errorf("discord: %s is not on this machine, and a test stack's bots stay on it", address)
		}
		return nil
	}}
}

// LocalClient is the HTTP client of a test stack's bots: it reaches this
// machine only, through no proxy, and follows no redirect, so whatever the
// fake answers, a bot's token stays here.
func LocalClient() *http.Client {
	return &http.Client{
		Timeout:       15 * time.Second,
		Transport:     &http.Transport{DialContext: localDialer().DialContext, IdleConnTimeout: 90 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
