package console

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	iclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// lineSignInControl answers "pjsip show registrations" with a state of line 1.
type lineSignInControl struct {
	pbxControl
	says string
}

func (c *lineSignInControl) Command(ctx context.Context, cmd string) (string, error) {
	if _, err := c.pbxControl.Command(ctx, cmd); err != nil || cmd != "pjsip show registrations" {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return " trk-1/sip:sip.provider.example.com   trk-1   " + c.says + "\n", nil
}

// Asterisk's word about a sign-in changes and nobody has looked since: the state
// in the answer is of the same look as the sign-in in it (#3106).
func TestALinesStatusDoesNotContradictItself(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		link := &pbxLink{Fake: fake.New(iclock.Real(), fake.Options{}), out: make(chan asterisk.Event, 16)}
		ctrl := &lineSignInControl{says: "Registered   (exp. 543s)"}
		var svc *pbx.Service
		s := newServerWith(t, db, nil, func(o *Options) {
			hub := live.NewHub(live.Options{Bus: o.Bus, Now: o.Now})
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			go hub.Run(ctx)
			var err error
			// The clock stands still, so only the request looks
			if svc, err = pbx.New(pbx.Options{ConfigDir: t.TempDir(), Source: emptyPBXSource{}, Control: ctrl, Link: link, Live: hub,
				Clock: iclock.NewManual(time.Now())}); err != nil {
				t.Fatal(err)
			}
			o.Live, o.PBX = hub, svc
		})
		svc.Start(context.Background())
		t.Cleanup(svc.Stop)
		for deadline := time.Now().Add(10 * time.Second); !svc.Connected(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the phone engine never connected")
			}
		}
		owner := s.setup()
		owner.do("POST", "/api/trunks", map[string]any{"name": "Main line", "template_id": "generic", "transport": "udp",
			"password": "test-only-trunk-password", "settings": map[string]any{"mode": "register", "host": "sip.provider.example.com",
				"username": "acct-1", "from_user": "acct-1", "caller_id_mode": "pai"}}).want(t, 201, "main line")
		for _, w := range []struct {
			says, state string
			registered  bool
		}{{"Registered   (exp. 543s)", "up", true}, {"Rejected", "down", false}, {"Registered   (exp. 60s)", "up", true}} {
			ctrl.mu.Lock()
			ctrl.says = w.says
			ctrl.mu.Unlock()
			if st := owner.do("GET", "/api/trunks/1/status", nil).want(t, 200, "status").data(); st["registered"] != w.registered || st["state"] != w.state {
				t.Errorf("Asterisk says %s: registered %v, state %v, want %v and %s", w.says, st["registered"], st["state"], w.registered, w.state)
			}
		}
	})
}
