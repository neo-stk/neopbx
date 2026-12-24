package asterisk

import (
	"errors"
	"fmt"
	"testing"
)

func TestChannelEndpoint(t *testing.T) {
	for name, want := range map[string]string{
		"PJSIP/dev-ab12-00000007":      "PJSIP/dev-ab12",
		"PJSIP/trk-x1-0000001a":        "PJSIP/trk-x1",
		"PJSIP/dev-a-b-00000001":       "PJSIP/dev-a-b",
		"Snoop/1733390000.12-00000003": "Snoop/1733390000.12",
		"UnicastRTP/203.0.113.5:4000":  "",
		"":                             "",
		"PJSIP/-00000001":              "",
	} {
		if got := ChannelEndpoint(name); got != want {
			t.Errorf("ChannelEndpoint(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestErrorMatchesItsKindOnly(t *testing.T) {
	var err error = &Error{Op: "answer channel", Kind: ErrNotFound, Status: 404, Message: "Channel not found"}
	wrapped := fmt.Errorf("ring: %w", err)
	if !errors.Is(wrapped, ErrNotFound) {
		t.Error("wrapped error does not match ErrNotFound")
	}
	if errors.Is(wrapped, ErrConflict) {
		t.Error("not-found error matches ErrConflict")
	}
	if got, want := err.Error(), "answer channel: asterisk: not found (404 Channel not found)"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(NotImplemented("snoop"), ErrNotImplemented) {
		t.Error("NotImplemented does not match ErrNotImplemented")
	}
}

func TestDialStatusFinal(t *testing.T) {
	for _, s := range []DialStatus{DialStarted, DialRinging, DialProgress, DialProceeding} {
		if s.Final() {
			t.Errorf("%q is final", s)
		}
	}
	for _, s := range []DialStatus{DialAnswer, DialBusy, DialNoAnswer, DialCancel, DialUnavailable, DialCongestion} {
		if !s.Final() {
			t.Errorf("%q is not final", s)
		}
	}
}
