//go:build calls

// Package faxcalls_test holds the fax tests of the call tests: faxes in and
// out over T.38 and as audio, fax detection next to the call, taking a call
// as a fax, printed faxes and how a fax shows while it runs. They share
// package calls' harness; they are a package of their own so they run in a
// test binary and a CI run of their own (docs/call-tests.md, #1465).
package faxcalls_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

func TestMain(m *testing.M) { os.Exit(sandbox.Main(m)) }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantLeg(t *testing.T, rec engine.CallRecord, device string, result engine.LegResult) {
	t.Helper()
	leg, ok := calls.Leg(rec, device)
	if !ok {
		t.Errorf("call %s has no leg for %s", rec.ID, device)
		return
	}
	if leg.Result != result {
		t.Errorf("call %s: leg of %s ended %s (cause %d), want %s", rec.ID, device, leg.Result, leg.Cause, result)
	}
}

// salesMenu is a menu whose key 1 goes to Bob.
func salesMenu() ivr.Menu {
	return ivr.Menu{ID: 1, Number: "500", DepartmentID: 1, Name: "Main", TimeoutSeconds: 10, MaxInvalid: 3, Repeats: 2,
		Greetings: []ivr.Greeting{{Prompt: "ivr.welcome"}},
		Options: []ivr.Option{{Key: "1", Action: ivr.ActionDestination, Prompt: "ivr.option_sales",
			Destination: &calling.Destination{Kind: calling.KindExtension, ID: "bob"}}}}
}

// waitCancelledElsewhere waits until a phone's ringing call ended with a
// CANCEL that says it was answered elsewhere.
func waitCancelledElsewhere(t *testing.T, ctx context.Context, c *phonefarm.Call) {
	t.Helper()
	must(t, c.WaitEnded(ctx))
	for !strings.Contains(c.CancelReason(), "cause=200") {
		select {
		case <-ctx.Done():
			t.Fatalf("the CANCEL's Reason is %q, want SIP;cause=200", c.CancelReason())
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// The fax page helpers of the harness, by their old names.
func testPage(t *testing.T) (*document.Page, []byte) { return calls.FaxTestPage(t) }
func samePage(t *testing.T, want *document.Page, got []byte) {
	t.Helper()
	calls.SameFaxPage(t, want, got)
}
func samePages(t *testing.T, want []*document.Page, got []byte) {
	t.Helper()
	calls.SameFaxPages(t, want, got)
}
func pageDiffers(want, p *document.Page) string { return calls.FaxPageDiffers(want, p) }
func faxContext(t *testing.T) context.Context   { return calls.FaxContext(t) }
func waitResult(t *testing.T, ctx context.Context, results chan engine.FaxResult) engine.FaxResult {
	t.Helper()
	return calls.WaitFaxResult(t, ctx, results)
}

type menuStore map[int64]ivr.Menu

func (m menuStore) Menu(_ context.Context, id int64) (ivr.Menu, error) {
	x, ok := m[id]
	if !ok {
		return ivr.Menu{}, ivr.ErrNotFound
	}
	return x, nil
}

// toneDir is where the menus' tones go in Asterisk's container, as in
// package calls' menu tests.
const toneDir = "/var/lib/neopbx/ivr-test"

// The menus' tones, as in package calls' menu tests.
var (
	greetingTone = phonefarm.Tones[6] // ivr.welcome
	optionTone   = phonefarm.Tones[5] // ivr.option_sales and the rest
)

// menuDirectory resolves the menus' numbers besides the extensions.
type menuDirectory struct {
	engine.Directory
	menus menuStore
}

func (d menuDirectory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	for id, m := range d.menus {
		if m.Number == number {
			return engine.Destination{Kind: ivr.Kind, ID: fmt.Sprint(id), Number: number}, nil
		}
	}
	return d.Directory.ResolveNumber(ctx, number)
}

// support is the queue of package calls' queue tests: Bob and Carol
// answer it.
func support(change func(*queues.Queue)) queues.Queue {
	q := queues.Queue{ID: "q1", Number: "801", Name: "Support", Strategy: queues.Hunt, Ring: 15 * time.Second,
		StatsReset: queues.ResetNever,
		Agents:     []queues.Agent{{ExtensionID: "bob", Skill: 1, LoggedIn: true}, {ExtensionID: "carol", Skill: 1, LoggedIn: true}}}
	if change != nil {
		change(&q)
	}
	return q
}
