package calling

import (
	"context"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// SiteNumbers are how a site's phones reach the emergency services, for a gateway
// that places such calls itself while the server is away (#2868): the forms of
// the site's country, where the line is, the codes before them, and the outside
// lines of every rule, since the gateway does not know whose phone calls. A number
// that is only the server's country's (110 at a site in Austria) would reach nobody
// over the line and waits for the server.
func SiteNumbers(ctx context.Context, q store.Querier, country string) (forms map[string]string, codes []string, outside []numbering.OutsideLine, err error) {
	plan, err := Plan(ctx, q)
	if err != nil {
		return nil, nil, nil, err
	}
	if country != "" {
		if plan, err = numbering.Get(country); err != nil {
			return nil, nil, nil, err
		}
	}
	rules, err := outsideRules(ctx, q)
	if err != nil {
		return nil, nil, nil, err
	}
	return plan.EmergencyForms(), plan.PresentationCodes(), engine.AllOutsideLines(rules), nil
}
