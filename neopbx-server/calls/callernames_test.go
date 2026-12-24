//go:build calls

package calls_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakecrm"
	"github.com/neodeskapp/neopbx/neopbx-server/lookup"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// TestALookupProviderNeverHoldsACallUp: a call from outside rings at once
// while a CRM with OAuth 2 takes seconds to give the server its token, and
// the name it then finds shows on the phone that still rings; a CRM that
// refuses the server's sign-in changes nothing about the call (#594).
func TestALookupProviderNeverHoldsACallUp(t *testing.T) {
	t.Parallel()
	const slow = 3 * time.Second
	for _, tc := range []struct {
		name  string
		set   func(*fakecrm.Server)
		shows string
	}{
		{"slow, then found", func(c *fakecrm.Server) { c.DelayTokens(slow) }, "Pia Krause"},
		{"the sign-in is refused", func(c *fakecrm.Server) { c.AnswerTokens(http.StatusUnauthorized, `{"error":"invalid_client"}`) }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			contact := fakecrm.Pia
			contact.Phone = flowCaller
			crm := fakecrm.Start(contact)
			t.Cleanup(crm.Close)
			tc.set(crm)
			db := storetest.Migrated(t)
			lk, err := lookup.New(lookup.Options{DB: db, Secret: "test-only-secret-0123456789"})
			must(t, err)
			tpl, _ := lookup.Shipped(lookup.TemplateRESTJSON)
			p := lookup.Provider{Name: "CRM", Template: tpl.ID, Enabled: true, BaseURL: crm.URL + "/api", AuthKind: lookup.AuthOAuth2,
				OAuth: &lookup.OAuth{Grant: lookup.GrantClientCredentials, ClientID: fakecrm.ClientID, TokenURL: crm.URL + "/token",
					ClientAuth: lookup.ClientAuthBasic},
				AllowedNetworks: []string{"127.0.0.0/8"}, TimeoutMS: 8000, SearchLimit: lookup.DefaultSearchLimit, Mapping: tpl.Mapping, Departments: []int64{}}
			p.SealedSecret, err = lk.SealSecret(fakecrm.ClientSecret, p.SecretURL())
			must(t, err)
			must(t, p.Check())
			must(t, db.InTx(context.Background(), func(tx *store.Tx) error {
				_, err := lookup.Create(context.Background(), tx, p, time.Now())
				return err
			}))
			lk.Invalidate()

			// Department ids are numbers, as in the server
			bob := calls.Extension{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "1",
				Devices: []calls.Device{{ID: "b1", Configure: func(c *phonefarm.Config) { c.Updates = true }}}}
			pbx := calls.Start(t, calls.Setup{
				Extensions:   []calls.Extension{bob},
				Carrier:      &carriersim.Options{ExtraRegistrationDID: flowDID, Phones: []carriersim.Phone{{User: "outside", Number: flowCaller}}},
				PhoneTimeout: 30 * time.Second,
				Routing: func(p *calls.PBX) *engine.Routing {
					r := calls.SimRouting(p, nil)
					r.DIDs[flowDID] = engine.DID{Number: flowDID, TrunkID: calls.TrunkRegistration, DepartmentID: "1",
						Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "bob"}}
					return r
				},
				Engine: func(_ *calls.PBX, cfg *engine.Config) { cfg.CallerNames = lk.EngineNames() },
			})
			ctx := pbx.WaitRegistered()
			outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
			must(t, err)
			start := time.Now()
			out, err := outside.Dial(ctx, flowDID)
			must(t, err)
			in, err := pbx.Phone("b1").WaitCall(ctx)
			must(t, err)
			rang := time.Since(start)
			must(t, in.Ring(ctx))
			t.Logf("rang after %v as %+v", rang, in.Remote())
			if rang >= slow-500*time.Millisecond {
				t.Errorf("the phone rang after %v, so it waited for the lookup", rang)
			}
			if in.Remote().DisplayName == "Pia Krause" {
				t.Error("the call came with the name before the CRM gave it")
			}
			if tc.shows != "" {
				must(t, in.WaitShows(ctx, tc.shows))
				if d := time.Since(start); d < slow-500*time.Millisecond {
					t.Errorf("the name came after %v, before the CRM gave the token", d)
				}
			}
			must(t, in.Answer(ctx))
			must(t, out.WaitAnswered(ctx))
			must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
			must(t, in.HearsOnly(ctx, outside.Tone()))
			must(t, out.Hangup(ctx))
			rec, err := pbx.WaitEnded(ctx, "c1")
			must(t, err)
			if rec.Outcome != engine.OutcomeAnswered || (tc.shows != "" && rec.From.Name != tc.shows) {
				t.Errorf("record %+v", rec)
			}
			if len(crm.TokenRequests()) == 0 {
				t.Error("the CRM was not asked")
			}
		})
	}
}
