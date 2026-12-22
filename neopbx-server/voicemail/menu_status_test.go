package voicemail

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

func (h *harness) statusOf(st *forwarding.Store, x extension) forwarding.Status {
	h.t.Helper()
	info, err := st.GetStatus(h.ctx, h.db, x.id)
	if err != nil {
		h.t.Fatal(err)
	}
	return info.Status
}

// TestTheMenuChangesTheStatusOfTheOwnPhone: Bob dials the menu from his own
// phone, hears his status, picks do not disturb and hears the new one; the
// engine's cache has it, and the audit log names the menu.
func TestTheMenuChangesTheStatusOfTheOwnPhone(t *testing.T) {
	h := newHarness(t)
	statuses := forwarding.New(h.db, nil)
	h.svc.SetStatuses(statuses)
	bob, b1 := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	b1.Dial("*97")
	h.sync()
	if !h.played("voicemail/status_option") {
		t.Fatalf("the menu does not offer the status: %v", h.ast.Actions())
	}
	h.dtmf(b1, keyStatus)
	if !h.played("status/is") || !h.played("voicemail/status_choice") || !h.played("status/lunch") {
		t.Fatalf("the status part does not say the status and its choices: %v", h.ast.Actions())
	}
	h.dtmf(b1, "3")
	if !h.played("status/now") {
		t.Fatalf("the new status was not said: %v", h.ast.Actions())
	}
	if got := h.statusOf(statuses, bob); got != forwarding.DND {
		t.Fatalf("the status is %s", got)
	}
	st, err := statuses.State(h.ctx, idText(bob.id))
	if err != nil || st.Current(h.clk.Now()) != forwarding.DND {
		t.Fatalf("the engine sees %s, %v", st.Status, err)
	}
	var n int
	if err := h.db.QueryRow(h.ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'extension.status_changed' AND details LIKE '%voicemail_menu%'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d audit entries, %v", n, err)
	}
}

// TestTheMenuChangesNoStatusFromElsewhere (P147a): Alice knows Bob's PIN
// and opens his box from her phone. The menu neither offers his status nor
// changes it, nor hers.
func TestTheMenuChangesNoStatusFromElsewhere(t *testing.T) {
	h := newHarness(t)
	statuses := forwarding.New(h.db, nil)
	h.svc.SetStatuses(statuses)
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	alice, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	h.setPIN(h.box(bob), "4826")
	off := false
	h.patch(h.box(alice), Patch{Enabled: &off})
	a1.Dial("*97")
	h.sync()
	h.dtmf(a1, "202#4826#")
	if !h.played("voicemail/main_menu") {
		t.Fatalf("Bob's box did not open: %v", h.ast.Actions())
	}
	if h.played("voicemail/status_option") {
		t.Error("the status is offered on another extension's phone")
	}
	h.dtmf(a1, keyStatus)
	if !h.played("error/no_permission") {
		t.Errorf("the key was not refused: %v", h.ast.Actions())
	}
	h.dtmf(a1, "3")
	if b, a := h.statusOf(statuses, bob), h.statusOf(statuses, alice); b != forwarding.Available || a != forwarding.Available {
		t.Errorf("Bob is %s, Alice %s", b, a)
	}
}

// TestAStatusWithItsOwnNameIsNotCalledLunch: nothing speaks a typed name.
func TestAStatusWithItsOwnNameIsNotCalledLunch(t *testing.T) {
	for _, x := range []struct {
		st    forwarding.Status
		names forwarding.Names
		want  string
	}{
		{forwarding.Custom1, forwarding.Names{}, "status.lunch"},
		{forwarding.Custom1, forwarding.Names{Custom1: "Home office"}, "status.custom_1"},
		{forwarding.Custom2, forwarding.Names{Custom1: "Home office"}, "status.business_trip"},
		{forwarding.Custom2, forwarding.Names{Custom2: "Warehouse"}, "status.custom_2"},
	} {
		if got := statusPrompt(x.st, x.names); got != x.want {
			t.Errorf("%s with %+v is %s, want %s", x.st, x.names, got, x.want)
		}
	}
}
