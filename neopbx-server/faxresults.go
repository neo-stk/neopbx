package main

import (
	"context"
	"regexp"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// astdbFaxResults reads and removes the sent faxes' results Asterisk keeps
// in its database (astconf.FaxDBFamily), over the control socket (#1554).
type astdbFaxResults struct{ c pbx.Controller }

var (
	reFaxResultKey  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	reFaxResultLine = regexp.MustCompile(`^/` + regexp.QuoteMeta(astconf.FaxDBFamily) + `/([A-Za-z0-9_-]{1,64})\s*: ?(.*)$`)
)

// FaxResults lists the stored results by key.
func (a astdbFaxResults) FaxResults(ctx context.Context) (map[string]string, error) {
	out, err := a.c.Command(ctx, "database show "+astconf.FaxDBFamily)
	if err != nil {
		return nil, err
	}
	return parseFaxResults(out), nil
}

// ForgetFaxResult removes one stored result.
func (a astdbFaxResults) ForgetFaxResult(ctx context.Context, key string) error {
	if !reFaxResultKey.MatchString(key) {
		return nil
	}
	_, err := a.c.Command(ctx, "database del "+astconf.FaxDBFamily+" "+key)
	return err
}

// parseFaxResults reads the lines of "database show": "/family/key : value".
func parseFaxResults(out string) map[string]string {
	results := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if m := reFaxResultLine.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			results[m[1]] = strings.TrimSpace(m[2])
		}
	}
	return results
}
