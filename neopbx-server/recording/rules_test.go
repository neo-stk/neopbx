package recording

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

func TestDecideFollowsTheRules(t *testing.T) {
	ext := func(id, mode string, change ...func(*Rule)) Rule {
		r := Rule{ID: "e" + id, Name: id, Enabled: true, AppliesTo: AppliesExtension, TargetID: id, Direction: DirectionAll, Mode: mode}
		for _, fn := range change {
			fn(&r)
		}
		return r
	}
	dept := func(id, mode string, change ...func(*Rule)) Rule {
		r := Rule{ID: "d" + id, Name: id, Enabled: true, AppliesTo: AppliesDepartment, DepartmentID: id, Direction: DirectionAll, Mode: mode}
		for _, fn := range change {
			fn(&r)
		}
		return r
	}
	internal := Facts{Direction: DirectionInternal, DepartmentID: "10",
		Parties: []Party{{ExtensionID: "1", DepartmentID: "10"}, {ExtensionID: "2", DepartmentID: "20"}}}
	inbound := Facts{Direction: DirectionInbound, TrunkID: "7", DepartmentID: "10",
		Parties: []Party{{ExtensionID: "1", DepartmentID: "10"}}}
	emergency := Facts{Direction: DirectionEmergency, Emergency: true, TrunkID: "7", DepartmentID: "10",
		Parties: []Party{{ExtensionID: "1", DepartmentID: "10"}}}
	cases := []struct {
		name    string
		rules   []Rule
		facts   Facts
		auto    bool
		rule    string
		control map[string]bool
		notice  string
	}{
		{name: "no rule", facts: internal},
		{name: "always for one party records the call", rules: []Rule{ext("2", ModeAlways)}, facts: internal, auto: true, rule: "e2"},
		{name: "never for one party does not stop the other's always", rules: []Rule{ext("1", ModeNever), ext("2", ModeAlways)}, facts: internal, auto: true, rule: "e2"},
		{name: "the extension's rule wins over its department's", rules: []Rule{dept("10", ModeAlways), ext("1", ModeNever)},
			facts: Facts{Direction: DirectionInternal, Parties: []Party{{ExtensionID: "1", DepartmentID: "10"}}}},
		{name: "a department rule covers its members", rules: []Rule{dept("20", ModeAlways)}, facts: internal, auto: true, rule: "d20"},
		{name: "external only skips internal calls", rules: []Rule{dept("10", ModeAlways, func(r *Rule) { r.Direction = DirectionExternal })}, facts: internal},
		{name: "external only records inbound calls", rules: []Rule{dept("10", ModeAlways, func(r *Rule) { r.Direction = DirectionExternal })}, facts: inbound, auto: true, rule: "d10"},
		{name: "a trunk rule", rules: []Rule{{ID: "t", Enabled: true, AppliesTo: AppliesTrunk, TargetID: "7", Direction: DirectionAll, Mode: ModeAlways}}, facts: inbound, auto: true, rule: "t"},
		{name: "a queue rule", rules: []Rule{{ID: "q", Enabled: true, AppliesTo: AppliesQueue, TargetID: "5", Direction: DirectionAll, Mode: ModeAlways}},
			facts: Facts{Direction: DirectionInbound, QueueIDs: []string{"5"}, Parties: []Party{{ExtensionID: "1"}}}, auto: true, rule: "q"},
		{name: "a disabled rule is skipped", rules: []Rule{dept("10", ModeAlways, func(r *Rule) { r.Enabled = false })}, facts: inbound},
		{name: "emergency calls are not recorded by other rules", rules: []Rule{{ID: "s", Enabled: true, AppliesTo: AppliesServer, Direction: DirectionAll, Mode: ModeAlways}},
			facts: emergency, control: map[string]bool{"1": false, "": false}},
		{name: "nobody starts an emergency call's recording without an emergency rule", facts: emergency, control: map[string]bool{"1": false, "": false}},
		{name: "an emergency rule on demand lets it be started", rules: []Rule{{ID: "s", Enabled: true, AppliesTo: AppliesServer, Direction: DirectionEmergency, Mode: ModeOnDemand}},
			facts: emergency, control: map[string]bool{"1": true, "": true}},
		{name: "an emergency rule records emergency calls", rules: []Rule{{ID: "s", Enabled: true, AppliesTo: AppliesServer, Direction: DirectionEmergency, Mode: ModeAlways}}, facts: emergency, auto: true, rule: "s"},
		{name: "an emergency rule leaves other calls", rules: []Rule{{ID: "s", Enabled: true, AppliesTo: AppliesServer, Direction: DirectionEmergency, Mode: ModeAlways}}, facts: inbound},
		{name: "a protected party stops the other's always", rules: []Rule{ext("1", ModeAlways), ext("2", ModeOnDemand, func(r *Rule) { r.Protect = true })},
			facts: internal, control: map[string]bool{"1": false, "2": true, "": false}},
		{name: "protected never stops the other's always and grants no control", rules: []Rule{ext("1", ModeAlways), ext("2", ModeNever, func(rule *Rule) { rule.Protect, rule.AllowControl = true, true })},
			facts: internal, control: map[string]bool{"1": false, "2": false, "": false}},
		{name: "a protected party with always of its own is recorded", rules: []Rule{ext("2", ModeAlways, func(r *Rule) { r.Protect = true })}, facts: internal, auto: true, rule: "e2"},
		{name: "on demand lets the party control", rules: []Rule{ext("1", ModeOnDemand)}, facts: internal, control: map[string]bool{"1": true, "2": false, "": true}},
		{name: "always without control", rules: []Rule{ext("1", ModeAlways)}, facts: internal, auto: true, rule: "e1", control: map[string]bool{"1": false}},
		{name: "the strictest announcement", rules: []Rule{ext("1", ModeAlways, func(r *Rule) { r.Announcement = AnnounceNotice }),
			ext("2", ModeOnDemand, func(r *Rule) { r.Announcement = AnnounceNoticeKey })}, facts: internal, auto: true, rule: "e1", notice: AnnounceNoticeKey},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rules := append([]Rule(nil), tc.rules...)
			Sort(rules)
			d := Decide(rules, tc.facts)
			if d.Auto != tc.auto {
				t.Fatalf("auto %v, want %v (%+v)", d.Auto, tc.auto, d)
			}
			if tc.auto && (d.Rule == nil || d.Rule.ID != tc.rule) {
				t.Errorf("rule %+v, want %s", d.Rule, tc.rule)
			}
			for ext, want := range tc.control {
				if got := d.MayStart(ext); got != want {
					t.Errorf("MayStart(%q) = %v, want %v", ext, got, want)
				}
			}
			if tc.notice != "" && d.Announcement != tc.notice {
				t.Errorf("announcement %s, want %s", d.Announcement, tc.notice)
			}
			if d.Announcement == AnnounceNoticeKey && d.ObjectionKey == "" {
				t.Error("no objection key")
			}
		})
	}
}

func TestSortTriesTheMostSpecificRuleFirst(t *testing.T) {
	rules := []Rule{
		{ID: "1", AppliesTo: AppliesServer},
		{ID: "2", AppliesTo: AppliesDepartment, Position: 2},
		{ID: "3", AppliesTo: AppliesDepartment, Position: 1},
		{ID: "4", AppliesTo: AppliesExtension},
		{ID: "5", AppliesTo: AppliesTrunk},
		{ID: "6", AppliesTo: AppliesQueue},
	}
	Sort(rules)
	got := ""
	for _, r := range rules {
		got += r.ID
	}
	if got != "465321" {
		t.Errorf("order %s", got)
	}
}

func TestSettingsCheck(t *testing.T) {
	ok := DefaultSettings()
	if err := ok.Check(); err != nil {
		t.Fatal(err)
	}
	for field, change := range map[string]func(*Settings){
		"retention_days":     func(s *Settings) { s.RetentionDays = -1 },
		"quota_bytes":        func(s *Settings) { s.QuotaBytes = -1 },
		"archive_mode":       func(s *Settings) { s.ArchiveMode = "keep" },
		"toggle_code":        func(s *Settings) { s.ToggleCode = "1" },
		"pause_code":         func(s *Settings) { s.PauseCode = s.ToggleCode },
		"archive_target_id":  func(s *Settings) { s.ArchiveTargetID = "x" },
		"archive_after_days": func(s *Settings) { s.ArchiveAfterDays = -2 },
	} {
		s := DefaultSettings()
		change(&s)
		err, isSetting := s.Check().(*ErrSettings)
		if !isSetting || err.Field != field {
			t.Errorf("%s: %v", field, s.Check())
		}
	}
}

func TestQueueRulesMatchTheQueuesOfTheJournal(t *testing.T) {
	rec := engine.CallRecord{Segments: []engine.Segment{
		{Kind: "ringing"},
		{Kind: "queue", Target: engine.Ref{Kind: QueueKind, ID: "7"}},
		{Kind: "queue_offer", Target: engine.Ref{Kind: QueueKind, ID: "7"}},
		{Kind: "ivr", Target: engine.Ref{Kind: "ivr_menu", ID: "3"}},
		{Kind: "queue", Target: engine.Ref{Kind: QueueKind, ID: "9"}},
		{Kind: "talking"},
	}}
	got := QueuesInJournal(rec)
	if len(got) != 2 || got[0] != "7" || got[1] != "9" {
		t.Fatalf("queues = %v, want [7 9]", got)
	}
	rules := []Rule{{ID: "1", Enabled: true, AppliesTo: AppliesQueue, TargetID: "9", Direction: DirectionAll, Mode: ModeAlways}}
	d := Decide(rules, Facts{Direction: DirectionInbound, QueueIDs: got, Parties: []Party{{ExtensionID: "100"}}})
	if !d.Auto {
		t.Fatal("a call that waited in queue 9 is not recorded by its rule")
	}
	if d := Decide(rules, Facts{Direction: DirectionInbound, QueueIDs: QueuesInJournal(engine.CallRecord{}), Parties: []Party{{ExtensionID: "100"}}}); d.Auto {
		t.Fatal("a call without a queue is recorded by a queue rule")
	}
}
