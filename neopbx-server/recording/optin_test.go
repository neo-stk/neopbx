package recording

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// optInRule asks the caller to agree with a key before anything is
// recorded (#416).
func optInRule() []Rule {
	return []Rule{serverRule(ModeAlways, func(r *Rule) { r.Announcement = AnnounceNoticeOptIn; r.ObjectionKey = "1" })}
}

// The caller's key during the question starts the recording, and the
// journal says they agreed; the question goes on with a pause in which
// the key still counts.
func TestACallerWhoAgreesIsRecorded(t *testing.T) {
	h := newHarness(t, optInRule())
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 20 * time.Second})
	a1.Dial("202")
	h.advance(2 * time.Second)
	if !slices.ContainsFunc(h.ast.Actions(), func(s string) bool {
		return strings.Contains(s, "recording.ask_key") && strings.Contains(s, consentPause)
	}) {
		t.Fatalf("no question with a pause after it: %v", h.ast.Actions())
	}
	if h.ast.Did("snoop") || h.ast.Did("record") {
		t.Fatal("recorded before the caller agreed")
	}
	a1.SendDTMF("1")
	h.advance(time.Second)
	if !h.ast.Did("stop-playback") || !h.ast.Did("snoop") {
		t.Fatalf("the caller's key did not start the recording: %v", h.ast.Actions())
	}
	h.advance(25 * time.Second)
	segs := h.segments("c1", "recording")
	if len(segs) < 2 || segs[0].Result != "agreed" || segs[0].ExtensionID != "1" || segs[1].RecordingID == "" {
		t.Errorf("segments: %+v", segs)
	}
	if rows := h.recordings(); len(rows) != 1 {
		t.Errorf("recordings: %+v", rows)
	}
	h.assertClean()
}

// Without the caller's key nothing is recorded, also when the other side
// presses it, and the journal says the caller did not agree.
func TestNoRecordingWithoutTheCallersKey(t *testing.T) {
	h := newHarness(t, optInRule())
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	b1 := h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 30 * time.Second})
	a1.Dial("202")
	h.advance(2 * time.Second)
	b1.SendDTMF("1") // the agent's key is no agreement
	h.advance(10 * time.Second)
	if h.ast.Did("snoop") || h.ast.Did("record") {
		t.Fatalf("recorded without the caller's key: %v", h.ast.Actions())
	}
	a1.SendDTMF("1") // too late: the question is over
	h.advance(20 * time.Second)
	if h.ast.Did("snoop") || h.ast.Did("record") {
		t.Fatalf("recorded after the question was over: %v", h.ast.Actions())
	}
	segs := h.segments("c1", "recording")
	if len(segs) != 1 || segs[0].Result != "not_agreed" {
		t.Errorf("segments: %+v", segs)
	}
	h.assertClean()
}

// The opt-in is the strictest announcement among a call's rules, and
// without a key of its own the caller agrees with 1.
func TestOptInWinsOverTheOtherAnnouncements(t *testing.T) {
	if !(announceLevel(AnnounceNoticeOptIn) > announceLevel(AnnounceNoticeKey) &&
		announceLevel(AnnounceNoticeKey) > announceLevel(AnnounceNotice)) {
		t.Error("opt-in is not the strictest announcement")
	}
	d := Decide([]Rule{serverRule(ModeAlways, func(r *Rule) { r.Announcement = AnnounceNoticeOptIn })},
		Facts{Parties: []Party{{ExtensionID: "1"}}})
	if d.Announcement != AnnounceNoticeOptIn || d.ObjectionKey != DefaultConsentKey {
		t.Errorf("decision %+v", d)
	}
}

// Only a queue rule may ask its caller to agree: a server, trunk,
// department or extension rule with notice_optin is refused (#416).
func TestOnlyAQueueRuleAsksTheCallerToAgree(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		for _, applies := range []string{AppliesServer, AppliesExtension, AppliesTrunk, AppliesDepartment} {
			r := RuleRow{Name: "Consent", AppliesTo: applies, Mode: ModeAlways, Announcement: AnnounceNoticeOptIn}
			var field *RuleField
			if err := CheckRule(context.Background(), db, &r); !errors.As(err, &field) || field.Field != "announcement" {
				t.Errorf("%s rule with notice_optin: %v", applies, err)
			}
		}
	})
}
