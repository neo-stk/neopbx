package security

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// clock is a manual clock for the service.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *clock { return &clock{t: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newService(t *testing.T, db *store.DB, clk *clock, change func(*Settings)) *Service {
	t.Helper()
	s := New(Options{DB: db, Now: clk.Now})
	if err := s.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if change != nil {
		set := s.Settings()
		change(&set)
		ctx := context.Background()
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			return s.SaveSettings(ctx, tx, auditlog.Actor{Name: "test"}, set)
		}); err != nil {
			t.Fatal(err)
		}
		s.SettingsChanged(ctx)
	}
	return s
}

func fail(s *Service, kind, addr string, n int) bool {
	blocked := false
	for range n {
		if s.Failed(context.Background(), Attempt{Kind: kind, Address: addr, Username: "dev-x1"}) {
			blocked = true
		}
	}
	return blocked
}

func TestRepeatedWrongSIPPasswordsBlockTheAddress(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		clk := newClock()
		s := newService(t, db, clk, func(set *Settings) { set.SIPPasswordFailures, set.SIPBlockSeconds = 5, 3600 })
		changes := 0
		s.OnChange(func() { changes++ })
		if fail(s, SourceSIPPassword, "203.0.113.7", 4) {
			t.Fatal("blocked below the threshold")
		}
		if !fail(s, SourceSIPPassword, "203.0.113.7", 1) {
			t.Fatal("not blocked at the threshold")
		}
		if !s.Check("203.0.113.7").Blocked() || s.Check("203.0.113.8").Blocked() {
			t.Fatalf("checks: %+v %+v", s.Check("203.0.113.7"), s.Check("203.0.113.8"))
		}
		if changes != 1 {
			t.Errorf("listeners ran %d times", changes)
		}
		list, total, err := ListEntries(ctx, db, clk.Now(), Filter{Action: ActionBlock}, 10, 0)
		if err != nil || total != 1 {
			t.Fatalf("entries %v %d %v", list, total, err)
		}
		e := list[0]
		if e.Address != "203.0.113.7" || e.Source != SourceSIPPassword || e.ExpiresAt == nil || !e.ExpiresAt.Equal(clk.Now().Add(time.Hour)) {
			t.Errorf("entry %+v", e)
		}
		events, _, err := ListEvents(ctx, db, EventFilter{Kind: EventKindBlocked}, 10, 0)
		if err != nil || len(events) != 1 || events[0].Attempts != 5 || events[0].Username != "dev-x1" || events[0].Service != "sip" {
			t.Fatalf("events %+v %v", events, err)
		}
		var audit int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'security.address_blocked'`).Scan(&audit); err != nil || audit != 1 {
			t.Errorf("audit entries %d %v", audit, err)
		}
	})
}

func TestFailuresSpreadWiderThanTheWindowDoNotBlock(t *testing.T) {
	db := storetest.Migrated(t)
	clk := newClock()
	s := newService(t, db, clk, func(set *Settings) { set.SIPUnknownUsers, set.SIPWindowSeconds = 3, 60 })
	for range 6 {
		if fail(s, SourceSIPUnknownUser, "198.51.100.4", 1) {
			t.Fatal("blocked although the failures were 40 seconds apart")
		}
		clk.Add(40 * time.Second)
	}
	if !fail(s, SourceSIPUnknownUser, "198.51.100.4", 2) {
		t.Fatal("three failures within the window did not block")
	}
}

func TestAnIPv6BlockCoversTheWholeSlash64(t *testing.T) {
	db := storetest.Migrated(t)
	clk := newClock()
	s := newService(t, db, clk, func(set *Settings) { set.SIPBadRequests = 3 })
	// A scanner that moves through its /64 counts as one host.
	fail(s, SourceSIPBadRequest, "2001:db8:5:6::1", 1)
	fail(s, SourceSIPBadRequest, "2001:db8:5:6::2", 1)
	if !fail(s, SourceSIPBadRequest, "2001:db8:5:6:ffff::3", 1) {
		t.Fatal("three requests from one /64 did not block it")
	}
	for addr, want := range map[string]bool{"2001:db8:5:6::abcd": true, "2001:db8:5:7::1": false} {
		if got := s.Check(addr).Blocked(); got != want {
			t.Errorf("%s blocked %v, want %v", addr, got, want)
		}
	}
}

func TestAnAllowedOrKnownAddressIsNeverBlockedAutomatically(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	clk := newClock()
	s := newService(t, db, clk, func(set *Settings) { set.SIPPasswordFailures = 3 })
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		_, err := CreateEntry(ctx, tx, clk.Now(), NewEntry{Action: ActionAllow, Address: "192.0.2.0/24", Source: SourceManual})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s.Changed(ctx)
	if fail(s, SourceSIPPassword, "192.0.2.10", 10) {
		t.Fatal("an allowed address was blocked")
	}
	// A phone registered from this address; its later typos are spared
	// and logged once.
	s.HandleSecurityEvent(ctx, SecurityEvent{Name: "SuccessfulAuth", Service: "PJSIP", RemoteAddress: "IPV4/UDP/198.51.100.20/5060"})
	if fail(s, SourceSIPPassword, "198.51.100.20", 7) || s.Check("198.51.100.20").Blocked() {
		t.Fatal("a known address was blocked")
	}
	events, _, _ := ListEvents(ctx, db, EventFilter{Kind: EventKindSpared}, 10, 0)
	if len(events) != 1 || events[0].Address != "198.51.100.20" {
		t.Fatalf("spared events %+v", events)
	}
	// After a day it is no longer known.
	clk.Add(KnownAddressHours*time.Hour + time.Minute)
	if !fail(s, SourceSIPPassword, "198.51.100.20", 3) {
		t.Fatal("an address known a day ago was spared")
	}
}

func TestSecurityEventsOfPJSIPCount(t *testing.T) {
	db := storetest.Migrated(t)
	clk := newClock()
	s := newService(t, db, clk, func(set *Settings) { set.SIPUnknownUsers, set.SIPPasswordFailures = 2, 2 })
	ctx := context.Background()
	ev := func(name, remote string) bool {
		return s.HandleSecurityEvent(ctx, SecurityEvent{Name: name, Service: "PJSIP", AccountID: `"100"`, RemoteAddress: remote})
	}
	// Events that do not count, and events of other services.
	for range 5 {
		ev("ChallengeSent", "IPV4/UDP/203.0.113.30/5060")
		ev("FailedACL", "IPV4/UDP/203.0.113.30/5060")
		s.HandleSecurityEvent(ctx, SecurityEvent{Name: "InvalidAccountID", Service: "AMI", RemoteAddress: "IPV4/TCP/203.0.113.30/40000"})
	}
	if s.Check("203.0.113.30").Blocked() {
		t.Fatal("events that do not count blocked")
	}
	ev("InvalidAccountID", "IPV6/TLS/2001:db8:7::9/5060")
	if !ev("InvalidAccountID", "IPV6/TLS/2001:db8:7::9/5060") || !s.Check("2001:db8:7::1").Blocked() {
		t.Fatal("unknown users over IPv6 did not block")
	}
	ev("ChallengeResponseFailed", "IPV4/TCP/203.0.113.31/41000")
	if !ev("ChallengeResponseFailed", "IPV4/TCP/203.0.113.31/41000") {
		t.Fatal("wrong passwords did not block")
	}
	if RemoteIP("IPV4/UDP/garbage/5060") != "" || RemoteIP("nothing") != "" {
		t.Error("RemoteIP read garbage")
	}
}

func TestTheBlockSurvivesARestartAndEndsWithItsTime(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		clk := newClock()
		s := newService(t, db, clk, func(set *Settings) { set.SIPUnknownUsers, set.SIPBlockSeconds = 2, 600 })
		fail(s, SourceSIPUnknownUser, "203.0.113.50", 2)
		// A new server process reads the block from the store.
		again := New(Options{DB: db, Now: clk.Now})
		if err := again.Load(ctx); err != nil {
			t.Fatal(err)
		}
		if !again.Check("203.0.113.50").Blocked() {
			t.Fatal("the block did not survive a restart")
		}
		clk.Add(601 * time.Second)
		if err := again.Expire(ctx); err != nil {
			t.Fatal(err)
		}
		if again.Check("203.0.113.50").Blocked() {
			t.Fatal("the block outlived its time")
		}
		events, _, _ := ListEvents(ctx, db, EventFilter{Kind: EventKindExpired}, 10, 0)
		if len(events) != 1 {
			t.Errorf("expired events %+v", events)
		}
	})
}

func TestTheLocalUnblockReachesARunningServer(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	clk := newClock()
	running := newService(t, db, clk, func(set *Settings) { set.WebFailures = 2 })
	running.HandleSignIn(ctx, "admin", "2001:db8:aa:bb::/64", false)
	running.HandleSignIn(ctx, "admin", "2001:db8:aa:bb::/64", false)
	if !running.Check("2001:db8:aa:bb::5").Blocked() {
		t.Fatal("failed sign-ins did not block")
	}
	deleted, err := LocalUnblock(ctx, db, clk.Now(), auditlog.Actor{Name: "root", Via: auditlog.ViaLocal}, "2001:db8:aa:bb::5", "me")
	if err != nil || len(deleted) != 1 {
		t.Fatalf("unblock: %v %v", deleted, err)
	}
	fired := false
	running.OnChange(func() { fired = true })
	if err := running.Expire(ctx); err != nil {
		t.Fatal(err)
	}
	if v := running.Check("2001:db8:aa:bb::5"); v.Action != ActionAllow || !fired {
		t.Fatalf("the running server did not take the change: %+v, listeners %v", v, fired)
	}
	// The allow entry keeps automatic rules off the address.
	running.HandleSignIn(ctx, "admin", "2001:db8:aa:bb::5", false)
	running.HandleSignIn(ctx, "admin", "2001:db8:aa:bb::5", false)
	if running.Check("2001:db8:aa:bb::5").Blocked() {
		t.Fatal("blocked again after the local unblock")
	}
}

// A change another process made to the list reaches a running server also
// when the server changes something itself before it looks at the list.
func TestTheLocalUnblockIsTakenWithTheServersOwnChange(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		clk := newClock()
		running := newService(t, db, clk, func(set *Settings) { set.WebFailures = 1 })
		for i, change := range []func(){
			func() { running.HandleSignIn(ctx, "admin", "198.51.100.9", false) },
			func() { running.SettingsChanged(ctx) },
		} {
			addr := []string{"203.0.113.7", "203.0.113.8"}[i]
			running.HandleSignIn(ctx, "admin", addr, false)
			if !running.Check(addr).Blocked() {
				t.Fatal("a failed sign-in did not block")
			}
			if _, err := LocalUnblock(ctx, db, clk.Now(), auditlog.Actor{Name: "root", Via: auditlog.ViaLocal}, addr, "me"); err != nil {
				t.Fatal(err)
			}
			seen := false
			running.OnChange(func() { seen = seen || running.Check(addr).Action == ActionAllow })
			change()
			if err := running.Expire(ctx); err != nil {
				t.Fatal(err)
			}
			if v := running.Check(addr); v.Action != ActionAllow || !seen {
				t.Errorf("%s: %+v, the listeners saw it: %v", addr, v, seen)
			}
		}
		if !running.Check("198.51.100.9").Blocked() {
			t.Error("the server's own block is missing")
		}
	})
}

func TestWouldBlockSeesTheChangeBeforeItIsMade(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	s := newService(t, db, newClock(), nil)
	block := func(p string) func([]Rule) []Rule {
		return func(rules []Rule) []Rule {
			return append(rules, Rule{Action: ActionBlock, Prefix: netip.MustParsePrefix(p)})
		}
	}
	for ip, want := range map[string]bool{"198.51.100.9": true, "198.51.101.9": false, "127.0.0.1": false} {
		got, err := s.WouldBlock(ctx, ip, block("198.51.100.0/24"))
		if err != nil || got != want {
			t.Errorf("%s: %v %v, want %v", ip, got, err, want)
		}
	}
}

type fakeNotifier struct {
	mu    sync.Mutex
	calls [][]Notice
	err   error
}

func (f *fakeNotifier) Notify(_ context.Context, _ Settings, n []Notice) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.calls = append(f.calls, n)
	return nil
}

func TestNoticesGoOutAtMostOncePerInterval(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	clk := newClock()
	n := &fakeNotifier{}
	s := newService(t, db, clk, func(set *Settings) { set.SIPUnknownUsers, set.NotifyIntervalSeconds = 1, 600 })
	s.SetNotifier(n)
	fail(s, SourceSIPUnknownUser, "203.0.113.61", 1)
	fail(s, SourceSIPUnknownUser, "203.0.113.62", 1)
	if err := s.SendNotices(ctx); err != nil {
		t.Fatal(err)
	}
	fail(s, SourceSIPUnknownUser, "203.0.113.63", 1)
	clk.Add(5 * time.Minute)
	if err := s.SendNotices(ctx); err != nil {
		t.Fatal(err)
	}
	if len(n.calls) != 1 || len(n.calls[0]) != 2 {
		t.Fatalf("mails %+v", n.calls)
	}
	clk.Add(6 * time.Minute)
	n.err = errors.New("mail server down")
	if err := s.SendNotices(ctx); err == nil {
		t.Fatal("a failed send was not reported")
	}
	n.err = nil
	if err := s.SendNotices(ctx); err != nil {
		t.Fatal(err)
	}
	if len(n.calls) != 2 || len(n.calls[1]) != 1 || n.calls[1][0].Address != "203.0.113.63" {
		t.Fatalf("mails %+v", n.calls)
	}
	// With notices off nothing goes out and nothing piles up.
	set := s.Settings()
	set.NotifyMail = false
	_ = db.InTx(ctx, func(tx *store.Tx) error { return s.SaveSettings(ctx, tx, auditlog.Actor{}, set) })
	s.SettingsChanged(ctx)
	fail(s, SourceSIPUnknownUser, "203.0.113.64", 1)
	clk.Add(time.Hour)
	_ = s.SendNotices(ctx)
	if len(n.calls) != 2 {
		t.Fatalf("a mail went out with notices off: %+v", n.calls)
	}
}

func TestAFeedBlocksItsAddressesButNeverAKnownOrTheCreatorsOne(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		clk := newClock()
		body := "# test list\n203.0.113.0/26\n198.51.100.7 ; scanner\n2001:db8:dead::/48\n192.0.2.44\nnot-an-address\n127.0.0.1\n"
		s := New(Options{DB: db, Now: clk.Now, Fetch: func(context.Context, string) ([]byte, error) { return []byte(body), nil }})
		if err := s.Load(ctx); err != nil {
			t.Fatal(err)
		}
		s.Succeeded("192.0.2.44")
		name, url := "Test list", "https://lists.example.com/sip.txt"
		var id int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			id, err = CreateFeed(ctx, tx, clk.Now(), FeedFields{Name: &name, URL: &url})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		res, err := s.FetchFeed(ctx, id, "198.51.100.7")
		if err != nil {
			t.Fatal(err)
		}
		if res.Entries != 2 || res.Skipped != 2 || res.Spared != 2 {
			t.Fatalf("result %+v", res)
		}
		for addr, want := range map[string]bool{"203.0.113.5": true, "2001:db8:dead:1::1": true, "198.51.100.7": false, "192.0.2.44": false} {
			v := s.Check(addr)
			if v.Blocked() != want || (want && v.FeedID == "") {
				t.Errorf("%s: %+v, want blocked %v", addr, v, want)
			}
		}
		// A failed fetch keeps the last good list.
		s.o.Fetch = func(context.Context, string) ([]byte, error) { return nil, errors.New("the feed answered 503") }
		if _, err := s.FetchFeed(ctx, id); err == nil {
			t.Fatal("a failed fetch was not reported")
		}
		f, _ := GetFeed(ctx, db, id)
		if !s.Check("203.0.113.5").Blocked() || !strings.Contains(f.LastError, "503") || f.EntryCount != 2 {
			t.Fatalf("after a failed fetch: %+v", f)
		}
		// A feed switched off blocks nothing.
		off := false
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			_, err := UpdateFeed(ctx, tx, clk.Now(), id, FeedFields{Enabled: &off})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		s.Changed(ctx)
		if s.Check("203.0.113.5").Blocked() {
			t.Fatal("a feed that is off still blocks")
		}
	})
}

func TestTheACLDeniesBlocksAndPermitsAllowsAndTrunksButNeverTheServer(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	clk := newClock()
	s := newService(t, db, clk, nil)
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		for _, e := range []NewEntry{
			{Action: ActionBlock, Address: "203.0.113.0/24", Source: SourceManual},
			{Action: ActionBlock, Address: "2001:db8:bad::/48", Source: SourceManual},
			{Action: ActionBlock, Address: "10.20.30.0/24", Source: SourceManual},
			{Action: ActionAllow, Address: "203.0.113.9", Source: SourceManual},
			{Action: ActionBlock, Address: "198.51.100.1", Source: SourceManual, ExpiresAt: clk.Now().Add(-time.Hour).Add(2 * time.Hour)},
		} {
			if _, err := CreateEntry(ctx, tx, clk.Now(), e); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.Changed(ctx)
	m := &pbx.Model{}
	m.Asterisk.System.HTTP.Address = "10.20.30.4"
	m.Asterisk.Trunks = []astconf.Trunk{{ID: "a", Host: "203.0.113.200", Match: []string{"203.0.113.128/27"}}, {ID: "b", Host: "sip.example.com"}}
	part := Part{S: s, AMIPort: 5038, AMISecret: AMISecretFrom("ari-password-of-the-test")}
	if err := part.Fill(ctx, m); err != nil {
		t.Fatal(err)
	}
	acl := m.Asterisk.ACL
	want := map[string]bool{"203.0.113.0/24": true, "2001:db8:bad::/48": true, "198.51.100.1/32": true}
	if len(acl.Deny) != len(want) {
		t.Fatalf("deny %v", acl.Deny)
	}
	for _, d := range acl.Deny {
		if !want[d] {
			t.Errorf("denied %s, which holds Asterisk's own address or was not blocked", d)
		}
	}
	permit := strings.Join(acl.Permit, " ")
	for _, p := range []string{"203.0.113.9/32", "203.0.113.200/32", "203.0.113.128/27"} {
		if !strings.Contains(permit, p) {
			t.Errorf("permit %v lacks %s", acl.Permit, p)
		}
	}
	if m.Asterisk.System.AMI.Port != 5038 || len(m.Asterisk.System.AMI.Secret) != 64 {
		t.Errorf("AMI %+v", m.Asterisk.System.AMI)
	}
	mods, err := os.Open("../pbx/modules.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer mods.Close()
	cfg := withBasics(m.Asterisk)
	if cfg.Modules, err = astconf.ParseModuleList(mods); err != nil {
		t.Fatal(err)
	}
	files, err := astconf.Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	conf := string(files[astconf.FilePJSIPACL])
	if strings.Index(conf, "permit = 203.0.113.9/32") < strings.Index(conf, "deny = 203.0.113.0/24") {
		t.Errorf("the permits must come after the denies:\n%s", conf)
	}
}

// withBasics fills what Validate needs besides the ACL.
func withBasics(c astconf.Config) astconf.Config {
	c.System.Directories = astconf.Directories{Config: "/etc/asterisk", Modules: "/m", VarLib: "/v", DB: "/d", Keys: "/k",
		Data: "/a", AGI: "/g", Spool: "/s", Run: "/r", Log: "/l", Sbin: "/b", Cache: "/c"}
	c.System.UDP = astconf.Listener{Enabled: true, Address: "0.0.0.0", Port: 5060}
	c.System.RTPPortStart, c.System.RTPPortEnd = 10000, 10999
	c.System.ARIPassword = "ari-password-of-the-test"
	c.System.HTTP = astconf.HTTPServer{Address: "10.20.30.4", Port: 8088, AllowPrivateAddress: true}
	c.System.ToneZone = "de"
	c.MusicOnHold = []astconf.MusicOnHoldClass{{Name: "default", Directory: "/moh"}}
	c.Trunks = nil
	return c
}

func TestPasswordPolicyNamesEveryBrokenRule(t *testing.T) {
	p := PasswordPolicy{MinLength: 12, RequireMixedCase: true, RequireDigit: true, RequireSymbol: true, RefuseCommon: true, RefuseUsername: true}
	for pw, want := range map[string]string{
		"Correct-Horse-7-Battery": "",
		"short":                   "too_short,mixed_case,digit,symbol",
		"password12345!":          "mixed_case,common",
		"Welcome2026!!":           "common",
		"Lena-Weber-2026":         "username",
		"ALLUPPERCASE-99":         "mixed_case",
	} {
		got := strings.Join(p.Problems(pw, "lena"), ",")
		if want == "username" {
			got = strings.Join(p.Problems(pw, "weber"), ",")
		}
		if got != want {
			t.Errorf("%q: %q, want %q", pw, got, want)
		}
	}
	if len(DefaultPasswordPolicy().Problems("ben-password", "ben")) != 0 {
		t.Error("the default policy refuses what the length rule allows")
	}
	if (PasswordPolicy{MinLength: 7}).Check() == nil || (PasswordPolicy{MinLength: 129}).Check() == nil {
		t.Error("a minimum length out of range passed")
	}
}

func TestWeakPasswordsAreFlaggedUntilThePasswordChanges(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	now := time.Now()
	id, err := db.Insert(ctx, `INSERT INTO accounts (username, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		"mia", "hash-one", store.TimeValue(now), store.TimeValue(now))
	if err != nil {
		t.Fatal(err)
	}
	if err := FlagPassword(ctx, db, now, id, "hash-one", []string{PasswordTooShort}); err != nil {
		t.Fatal(err)
	}
	list, total, err := ListWeakPasswords(ctx, db, 10, 0)
	if err != nil || total != 1 || list[0].Username != "mia" || list[0].Reasons[0] != PasswordTooShort {
		t.Fatalf("list %+v %d %v", list, total, err)
	}
	if _, err := db.Exec(ctx, `UPDATE accounts SET password_hash = 'hash-two' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, total, _ := ListWeakPasswords(ctx, db, 10, 0); total != 0 {
		t.Fatal("a changed password is still listed")
	}
}

// An event keeps what is text of a user name.
func TestAnEventHoldsTextOnly(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s := newService(t, db, newClock(), func(set *Settings) { set.WebFailures = 1 })
		s.HandleSignIn(ctx, "ad\x00m\xffin", "203.0.113.9", false)
		list, _, err := ListEvents(ctx, db, EventFilter{Kind: EventKindBlocked}, 10, 0)
		if err != nil || len(list) != 1 || list[0].Username != "admin" || !s.Check("203.0.113.9").Blocked() {
			t.Errorf("%d events %v", len(list), err)
		}
	})
}

// feedOf makes a feed that has fetched body.
func feedOf(t *testing.T, db *store.DB, clk *clock, body string) (*Service, int64) {
	t.Helper()
	ctx := context.Background()
	s := New(Options{DB: db, Now: clk.Now, Fetch: func(context.Context, string) ([]byte, error) { return []byte(body), nil }})
	name, url := "Test list", "https://lists.example.com/sip.txt"
	var id int64
	err := db.InTx(ctx, func(tx *store.Tx) error {
		var err error
		id, err = CreateFeed(ctx, tx, clk.Now(), FeedFields{Name: &name, URL: &url})
		return err
	})
	if err == nil {
		_, err = s.FetchFeed(ctx, id)
	}
	if err != nil {
		t.Fatal(err)
	}
	return s, id
}

// A feed keeps its addresses through every change but one of its own
// address.
func TestAFeedKeepsItsAddressesWhenItIsRenamed(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		clk := newClock()
		s, id := feedOf(t, db, clk, "203.0.113.0/26\n")
		update := func(name, url string) bool {
			t.Helper()
			fetch, on := false, true
			if err := db.InTx(ctx, func(tx *store.Tx) error {
				var err error
				fetch, err = UpdateFeed(ctx, tx, clk.Now(), id, FeedFields{Name: &name, URL: &url, Enabled: &on})
				return err
			}); err != nil {
				t.Fatal(err)
			}
			s.Changed(ctx)
			return fetch
		}
		fetch := update("Scanners", " https://lists.example.com/sip.txt ")
		if f, err := GetFeed(ctx, db, id); err != nil || fetch || f.Name != "Scanners" || f.EntryCount != 1 || f.FetchedAt == nil || !s.Check("203.0.113.5").Blocked() {
			t.Errorf("renamed: %+v %v, fetch again %v", f, err, fetch)
		}
		if !update("Scanners", "https://lists.example.com/other.txt") || s.Check("203.0.113.5").Blocked() {
			t.Error("a new address keeps the addresses of the old one")
		}
	})
}

// A list that cannot be read to its end is a failed fetch.
func TestAFeedWithALineTooLongKeepsItsLastGoodList(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	s, id := feedOf(t, db, newClock(), "203.0.113.0/26\n198.51.100.7\n")
	s.o.Fetch = func(context.Context, string) ([]byte, error) {
		return []byte("198.51.100.8\n# " + strings.Repeat("x", 70000) + "\n203.0.113.0/26\n"), nil
	}
	if _, err := s.FetchFeed(ctx, id); !errors.Is(err, ErrFeedLine) {
		t.Errorf("the fetch: %v", err)
	}
	if f, err := GetFeed(ctx, db, id); err != nil || f.EntryCount != 2 || f.LastError == "" || !s.Check("203.0.113.5").Blocked() {
		t.Errorf("the feed: %+v %v", f, err)
	}
}
