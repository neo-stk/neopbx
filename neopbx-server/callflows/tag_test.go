package callflows

import (
	"testing"
)

// "Tag the call" adds a tag segment once per tag, and "Show the call as"
// names the caller on the phones the flow puts the call through to and in
// the record.
func TestAFlowTagsTheCallAndShowsTheCallerAs(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("tag", TypeTagCall, TagCallConfig{Tag: " order line "}).
		node("again", TypeTagCall, TagCallConfig{Tag: "order line"}).
		node("vip", TypeTagCall, TagCallConfig{Tag: "VIP"}).
		node("show", TypeShowCallerAs, ShowCallerAsConfig{Name: "VIP {{caller.name}}"}).
		node("sales", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
		edge("start", "next", "tag").edge("tag", "next", "again").edge("again", "next", "vip").edge("vip", "next", "show").
		edge("show", "next", "sales").Document
	h := newHarness(t, d)
	h.callIn()
	if !h.bob.Ringing() {
		t.Fatalf("bob does not ring; ports %s", h.ports())
	}
	if got := h.bob.ShownCaller(); got.Name != "VIP Ben Schulz" {
		t.Errorf("bob sees %+v", got)
	}
	h.trunk.HangUp()
	h.settle()
	rec := h.record("c1")
	var tags []string
	for _, s := range rec.Segments {
		if s.Kind == SegmentTag {
			if s.Target.Kind != Kind || s.Target.ID != "1" {
				t.Errorf("tag segment %+v", s)
			}
			tags = append(tags, s.Detail)
		}
	}
	if len(tags) != 2 || tags[0] != "order line" || tags[1] != "VIP" {
		t.Errorf("tags %q", tags)
	}
	if rec.From.Name != "VIP Ben Schulz" {
		t.Errorf("record from %+v", rec.From)
	}
	h.clean()
}

// A tag is 1 to 40 characters without control characters; the name is a
// template.
func TestTheTagAndNameStepsAreChecked(t *testing.T) {
	for _, tc := range []struct {
		typ   string
		cfg   any
		field string
		code  string
	}{
		{TypeTagCall, TagCallConfig{Tag: "order line"}, "", ""},
		{TypeTagCall, TagCallConfig{Tag: "  "}, "tag", FindRequired},
		{TypeTagCall, TagCallConfig{Tag: "a\tb"}, "tag", FindTag},
		{TypeTagCall, TagCallConfig{Tag: "x123456789x123456789x123456789x123456789x"}, "tag", FindTag},
		{TypeShowCallerAs, ShowCallerAsConfig{Name: "VIP {{caller.name}}"}, "", ""},
		{TypeShowCallerAs, ShowCallerAsConfig{Name: "VIP {{nope}}"}, "name", "expr_unknown_name"},
	} {
		d := newFlow().node("start", TypeStart, StartConfig{}).node("m", tc.typ, tc.cfg).node("bye", TypeDisconnect, bye()).
			edge("start", "next", "m").edge("m", "next", "bye").Document
		_, fs := Check(d, testEnv)
		got := ""
		for _, f := range fs {
			if f.NodeID == "m" && f.Severity == SeverityError {
				got = f.Field + " " + f.Code
			}
		}
		want := ""
		if tc.code != "" {
			want = tc.field + " " + tc.code
		}
		if got != want {
			t.Errorf("%+v: finding %q, want %q (%s)", tc.cfg, got, want, show(fs))
		}
	}
}

// The shown name folds whitespace and drops other control characters that
// a template brings in, from a caller's name or speech (#1390).
func TestTheShownNameHasNoControlCharacters(t *testing.T) {
	d := newFlow().variable("who", "string", "Ann\x1b[2J\x00 \tSmith\u0085\x07").node("start", TypeStart, StartConfig{}).
		node("show", TypeShowCallerAs, ShowCallerAsConfig{Name: "VIP {{who}}"}).
		node("sales", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
		edge("start", "next", "show").edge("show", "next", "sales").Document
	h := newHarness(t, d)
	h.callIn()
	if got := h.bob.ShownCaller().Name; got != "VIP Ann[2J Smith" {
		t.Errorf("bob sees %q", got)
	}
	h.trunk.HangUp()
	h.settle()
	if got := h.record("c1").From.Name; got != "VIP Ann[2J Smith" {
		t.Errorf("the record names %q", got)
	}
	h.clean()
}
