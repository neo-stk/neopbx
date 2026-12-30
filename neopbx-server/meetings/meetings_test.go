package meetings

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	josejwt "github.com/go-jose/go-jose/v4/jwt"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings/fakesfu"
)

type world struct {
	t   *testing.T
	ctx context.Context
	db  *store.DB
	sfu *fakesfu.SFU
	svc *Service
	now time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return newWorldOn(t, storetest.Migrated(t))
}

func newWorldOn(t *testing.T, db *store.DB) *world {
	t.Helper()
	f := fakesfu.New()
	t.Cleanup(f.Close)
	w := &world{t: t, ctx: context.Background(), db: db, sfu: f, now: time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)}
	svc, err := New(Options{DB: db, Secret: "a-test-secret-of-some-length",
		Settings: Settings{On: true, SFUURL: f.URL, DialIn: true, SIPPort: 5070, Recording: true, RecordingsDir: t.TempDir()},
		Keys:     Keys{Secret: fakesfu.Secret}, Now: func() time.Time { return w.now }})
	if err != nil {
		t.Fatal(err)
	}
	svc.SetSFU(&SFU{URL: f.URL, Key: fakesfu.Key, Secret: fakesfu.Secret, Now: func() time.Time { return w.now }})
	// LiveKit SIP's port is the fake's listener, whatever 5070 holds here
	svc.sipCheck = func(ctx context.Context) error {
		var d net.Dialer
		c, err := d.DialContext(ctx, "tcp", f.SIP.Addr().String())
		if err == nil {
			_ = c.Close()
		}
		return err
	}
	w.svc = svc
	return w
}

// department adds a department and returns its id.
func (w *world) department(name string) int64 {
	w.t.Helper()
	id, err := w.db.Insert(w.ctx, `INSERT INTO departments (name, created_at, updated_at) VALUES (?, ?, ?)`, name, store.TimeValue(w.now), store.TimeValue(w.now))
	if err != nil {
		w.t.Fatal(err)
	}
	return id
}

// person adds an account with a role in a department and returns it as a
// viewer.
func (w *world) person(username string, dept int64, role string) Viewer {
	w.t.Helper()
	id, err := w.db.Insert(w.ctx, `INSERT INTO accounts (username, email, first_name, last_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		username, username+"@fernhill.example", strings.ToUpper(username[:1])+username[1:], "Test", store.TimeValue(w.now), store.TimeValue(w.now))
	if err != nil {
		w.t.Fatal(err)
	}
	if _, err := w.db.Exec(w.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, ?, ?)`, id, dept, role, store.TimeValue(w.now)); err != nil {
		w.t.Fatal(err)
	}
	g, err := access.Load(w.ctx, w.db, id)
	if err != nil {
		w.t.Fatal(err)
	}
	return Viewer{AccountID: id, Grants: g}
}

func actor(v Viewer) auditlog.Actor {
	return auditlog.Actor{ID: v.AccountID, Name: "test", Via: auditlog.ViaSession}
}

func str(s string) *string { return &s }
func yes() *bool           { b := true; return &b }

func (w *world) instant(v Viewer, in Input) *Meeting {
	w.t.Helper()
	if in.Title == nil {
		in.Title = str("Weekly check-in")
	}
	m, err := w.svc.Create(w.ctx, v, actor(v), in)
	if err != nil {
		w.t.Fatal(err)
	}
	return m
}

func (w *world) join(m *Meeting, name string, v *Viewer, passcode string) (*Joined, error) {
	req := JoinRequest{Name: name, Passcode: passcode, IP: "192.0.2.10"}
	if v != nil {
		req.AccountID, req.Grants = v.AccountID, v.Grants
	}
	return w.svc.Join(w.ctx, m.Link, req)
}

func (w *world) audit(action string) int {
	w.t.Helper()
	var n int
	if err := w.db.QueryRow(w.ctx, `SELECT COUNT(*) FROM audit_log WHERE action = ?`, action).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// claimsOf reads a token the service made.
func claimsOf(t *testing.T, tok string) map[string]any {
	t.Helper()
	parsed, err := josejwt.ParseSigned(tok, []jose.SignatureAlgorithm{jose.HS256})
	if err != nil {
		t.Fatal(err)
	}
	var c map[string]any
	if err := parsed.Claims([]byte(fakesfu.Secret), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func sourcesOf(t *testing.T, tok string) []string {
	video := claimsOf(t, tok)["video"].(map[string]any)
	var out []string
	if video["canPublish"] != true {
		return nil
	}
	list, _ := video["canPublishSources"].([]any)
	for _, s := range list {
		out = append(out, s.(string))
	}
	return out
}

func TestMeetingLinksAndNumbersAreUnguessableAndUnique(t *testing.T) {
	w := newWorld(t)
	sales := w.department("Sales")
	anna := w.person("anna", sales, "user")
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		m := w.instant(anna, Input{})
		if len(m.Link) != 26 || strings.Trim(m.Link, "abcdefghijklmnopqrstuvwxyz234567") != "" {
			t.Fatalf("link %q is not 26 base32 characters", m.Link)
		}
		if len(m.Number) != NumberDigits || m.Number[0] == '0' {
			t.Fatalf("number %q", m.Number)
		}
		if seen[m.Link] || seen[m.Number] {
			t.Fatal("a link or number came twice")
		}
		seen[m.Link], seen[m.Number] = true, true
	}
	if w.audit("meeting.created") != 20 {
		t.Errorf("audit entries: %d", w.audit("meeting.created"))
	}
}

func TestOrganisersAndDepartmentEditorsChangeMeetingsAndNobodyElse(t *testing.T) {
	w := newWorld(t)
	sales, support := w.department("Sales"), w.department("Support")
	anna := w.person("anna", sales, "user")
	ben := w.person("ben", sales, "user")
	mona := w.person("mona", sales, "manager")
	otto := w.person("otto", support, "manager")
	m := w.instant(anna, Input{Passcode: str("482913")})
	if m.Passcode == nil || *m.Passcode != "482913" {
		t.Fatalf("the organiser should see the passcode, got %v", m.Passcode)
	}
	// ben sees meetings of his department (meeting.view) but no passcode,
	// and may not change them.
	got, err := w.svc.Get(w.ctx, ben, m.id)
	if err != nil || got.Passcode != nil || !got.HasPasscode {
		t.Fatalf("ben: %v %v", got, err)
	}
	if _, err := w.svc.Update(w.ctx, ben, actor(ben), m.id, Input{Title: str("Taken over")}); !errors.Is(err, ErrNotOrganiser) {
		t.Fatalf("ben changed the meeting: %v", err)
	}
	// mona edits meetings of her department.
	if _, err := w.svc.Update(w.ctx, mona, actor(mona), m.id, Input{Title: str("Sales weekly")}); err != nil {
		t.Fatal(err)
	}
	// otto of another department does not even see it.
	if _, err := w.svc.Get(w.ctx, otto, m.id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("otto: %v", err)
	}
	if err := w.svc.Delete(w.ctx, otto, actor(otto), m.id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("otto deleted: %v", err)
	}
	list, total, err := w.svc.List(w.ctx, otto, Filter{}, 50, 0)
	if err != nil || total != 0 || len(list) != 0 {
		t.Fatalf("otto lists %d", total)
	}
	if err := w.svc.Delete(w.ctx, anna, actor(anna), m.id); err != nil {
		t.Fatal(err)
	}
	if w.audit("meeting.updated") != 1 || w.audit("meeting.deleted") != 1 {
		t.Error("audit entries missing")
	}
}

func TestScheduledMeetingsNeedTimesAndValidInvitees(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	start := httpx.TimeOf(w.now.Add(24 * time.Hour))
	end := httpx.TimeOf(w.now.Add(25 * time.Hour))
	kind := str(KindScheduled)
	if _, err := w.svc.Create(w.ctx, anna, actor(anna), Input{Kind: kind, Title: str("Review")}); !errors.Is(err, ErrTimesInvalid) {
		t.Fatalf("without times: %v", err)
	}
	if _, err := w.svc.Create(w.ctx, anna, actor(anna), Input{Kind: kind, Title: str("Review"), StartsAt: &end, EndsAt: &start}); !errors.Is(err, ErrTimesInvalid) {
		t.Fatalf("end before start: %v", err)
	}
	bad := []InviteeInput{{Email: "not an address"}}
	if _, err := w.svc.Create(w.ctx, anna, actor(anna), Input{Kind: kind, Title: str("Review"), StartsAt: &start, EndsAt: &end, Invitees: &bad}); !errors.Is(err, ErrInviteeInvalid) {
		t.Fatalf("bad invitee: %v", err)
	}
	if _, err := w.svc.Create(w.ctx, anna, actor(anna), Input{Title: str("Now"), Passcode: str("12ab")}); !errors.Is(err, ErrPasscodeInvalid) {
		t.Fatalf("passcode with letters: %v", err)
	}
	inv := []InviteeInput{{Email: "Kai@Example.org", Name: "Kai"}, {Email: "anna@fernhill.example", Role: RoleCoOrganiser}}
	m, err := w.svc.Create(w.ctx, anna, actor(anna), Input{Kind: kind, Title: str("Review"), StartsAt: &start, EndsAt: &end, Invitees: &inv, TimeZone: str("Europe/Berlin")})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Invitees) != 2 || m.Invitees[1].Email != "kai@example.org" || m.Invitees[0].AccountID == nil {
		t.Fatalf("invitees %+v", m.Invitees)
	}
	list, _, err := w.svc.List(w.ctx, anna, Filter{Mine: true}, 10, 0)
	if err != nil || len(list) != 1 || len(list[0].Invitees) != 2 || list[0].Passcode != nil {
		t.Fatalf("the list lacks the invitees: %+v %v", list, err)
	}
}

func TestPersonalRoomIsMadeOnceAndCannotBeDeleted(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	a, made, err := w.svc.EnsurePersonal(w.ctx, anna, actor(anna))
	if err != nil || !made || a.Kind != KindPersonal || !a.Lobby {
		t.Fatalf("%v %v %v", a, made, err)
	}
	b, made, err := w.svc.EnsurePersonal(w.ctx, anna, actor(anna))
	if err != nil || made || b.ID != a.ID {
		t.Fatalf("second call made another room: %v %v", made, err)
	}
	if err := w.svc.Delete(w.ctx, anna, actor(anna), a.id); !errors.Is(err, ErrPersonalKept) {
		t.Fatalf("delete: %v", err)
	}
}

func TestGuestsNeedThePasscodeAndTooManyWrongOnesStopThem(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{Passcode: str("4711")})
	if _, err := w.join(m, "Kai", nil, ""); !errors.Is(err, ErrPasscodeWrong) {
		t.Fatalf("no passcode: %v", err)
	}
	for i := 0; i < attemptsPerAddress-1; i++ {
		if _, err := w.join(m, "Kai", nil, "0000"); !errors.Is(err, ErrPasscodeWrong) {
			t.Fatalf("wrong passcode %d: %v", i, err)
		}
	}
	if _, err := w.join(m, "Kai", nil, "4711"); !errors.Is(err, ErrPasscodeAttempts) {
		t.Fatalf("after ten wrong ones the right one should wait: %v", err)
	}
	w.now = w.now.Add(addressWindow + time.Minute)
	j, err := w.join(m, "Kai", nil, "4711")
	if err != nil || j.Participant.State != StateAdmitted || j.Connection == nil {
		t.Fatalf("right passcode after the wait: %v", err)
	}
	// The organiser needs no passcode.
	if j, err := w.join(m, "Anna", &anna, ""); err != nil || j.Participant.Role != RoleOrganiser {
		t.Fatalf("organiser: %v", err)
	}
}

func TestTokensCarryTheRightsOfRoleAndProfile(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{Profile: str(ProfileWebinar)})
	org, err := w.join(m, "Anna", &anna, "")
	if err != nil {
		t.Fatal(err)
	}
	guest, err := w.join(m, "Kai", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := sourcesOf(t, org.Connection.Token); len(got) != 4 {
		t.Errorf("organiser sources %v", got)
	}
	if got := sourcesOf(t, guest.Connection.Token); len(got) != 0 {
		t.Errorf("a webinar guest may publish %v", got)
	}
	c := claimsOf(t, guest.Connection.Token)
	if c["sub"] != IdentityPrefix+guest.Participant.ID || c["name"] != "Kai" {
		t.Errorf("claims %v", c)
	}
	exp := int64(c["exp"].(float64))
	if time.Unix(exp, 0).Sub(w.now) > TokenTTL {
		t.Errorf("token lives longer than %s", TokenTTL)
	}
	video := c["video"].(map[string]any)
	if video["room"] != RoomName(m.id, 1) || video["canPublishData"] != false {
		t.Errorf("video grant %v", video)
	}
	// A meeting with rights for audio only.
	m2 := w.instant(anna, Input{Rights: &Rights{Audio: true, Chat: true}})
	g2, _ := w.join(m2, "Kai", nil, "")
	if got := sourcesOf(t, g2.Connection.Token); len(got) != 1 || got[0] != SourceMicrophone {
		t.Errorf("audio-only guest sources %v", got)
	}
	if !w.sfu.HasRoom(RoomName(m.id, 1)) {
		t.Error("the room was not opened in the SFU")
	}
}

func TestTheLobbyHoldsGuestsUntilAnOrganiserAdmitsOrDeniesThem(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{Lobby: yes()})
	org, _ := w.join(m, "Anna", &anna, "")
	kai, err := w.join(m, "Kai", nil, "")
	if err != nil || kai.Participant.State != StateWaiting || kai.Connection != nil {
		t.Fatalf("kai should wait without a token: %+v %v", kai, err)
	}
	m, kp, err := w.svc.Attend(w.ctx, m.Link, kai.Key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Token(w.ctx, m, kp); !errors.Is(err, ErrNotAdmitted) {
		t.Fatalf("a waiting guest got a token: %v", err)
	}
	if len(w.sfu.Calls("SendData")) == 0 {
		t.Error("the organisers were not told about the knock")
	}
	if _, err := w.svc.ActOnParticipant(w.ctx, m, ParticipantActor(org.Participant, ""), org.Participant.id, kp.id, ActionAdmit); err != nil {
		t.Fatal(err)
	}
	_, kp, _ = w.svc.Attend(w.ctx, m.Link, kai.Key)
	if conn, err := w.svc.Token(w.ctx, m, kp); err != nil || conn.Token == "" {
		t.Fatalf("an admitted guest got no token: %v", err)
	}
	lea, _ := w.join(m, "Lea", nil, "")
	if _, err := w.svc.ActOnParticipant(w.ctx, m, ParticipantActor(org.Participant, ""), org.Participant.id, lea.Participant.id, ActionDeny); err != nil {
		t.Fatal(err)
	}
	_, lp, _ := w.svc.Attend(w.ctx, m.Link, lea.Key)
	if lp.State != StateDenied {
		t.Fatalf("lea: %s", lp.State)
	}
	if w.audit("meeting.participant_admitted") != 1 || w.audit("meeting.participant_denied") != 1 {
		t.Error("audit entries missing")
	}
}

func TestParticipantsWaitForTheOrganiserWhenTheMeetingSaysSo(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{WaitForOrganiser: yes()})
	kai, _ := w.join(m, "Kai", nil, "")
	if kai.Participant.State != StateWaiting {
		t.Fatalf("kai: %s", kai.Participant.State)
	}
	m, kp, _ := w.svc.Attend(w.ctx, m.Link, kai.Key)
	if err := w.svc.Me(w.ctx, m, kp); err != nil || kp.State != StateWaiting {
		t.Fatalf("kai came in without the organiser: %s %v", kp.State, err)
	}
	if _, err := w.join(m, "Anna", &anna, ""); err != nil {
		t.Fatal(err)
	}
	m, kp, _ = w.svc.Attend(w.ctx, m.Link, kai.Key)
	if err := w.svc.Me(w.ctx, m, kp); err != nil || kp.State != StateAdmitted {
		t.Fatalf("kai should come in once the organiser is there: %s %v", kp.State, err)
	}
}

// The participant limit holds for everybody who comes in: from the lobby all
// at once, by waiting for an organiser and by a call to their phone.
func TestTheParticipantLimitHoldsForEveryWayIn(t *testing.T) {
	w := newWorld(t)
	if err := store.PutConfig(w.ctx, w.db, ConfigMaxParticipants, "3", w.now); err != nil {
		t.Fatal(err)
	}
	anna := w.person("anna", w.department("Sales"), "user")
	states := func(m *Meeting) (out string) {
		ps, err := Participants(w.ctx, w.db, m)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"Kai", "Lea", "Ben"} {
			for _, p := range ps {
				if p.Name == name {
					out += name + " " + p.State + " "
				}
			}
		}
		return out
	}

	m := w.instant(anna, Input{Lobby: yes()})
	w.join(m, "Anna", &anna, "")
	for _, name := range []string{"Kai", "Lea", "Ben"} {
		w.join(m, name, nil, "")
	}
	m, _ = Get(w.ctx, w.db, m.id)
	for range 2 {
		if _, err := w.svc.ActOnMeeting(w.ctx, m, actor(anna), "Anna", ActionAdmitAll); !errors.Is(err, ErrFull) {
			t.Fatalf("a lobby larger than the room left: %v", err)
		}
		if got := states(m); got != "Kai admitted Lea admitted Ben waiting " {
			t.Fatalf("after admitting all: %s", got)
		}
	}
	w.svc.SetDialer(failingDialer{}, func(context.Context, int64) (string, error) { return "bob", nil })
	if _, err := w.svc.DialOut(w.ctx, m, actor(anna), anna.AccountID, "202"); !errors.Is(err, ErrFull) {
		t.Fatalf("a call from a full meeting: %v", err)
	}

	m = w.instant(anna, Input{WaitForOrganiser: yes()})
	keys := []string{}
	for _, name := range []string{"Kai", "Lea", "Ben"} {
		j, err := w.join(m, name, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, j.Key)
	}
	w.join(m, "Anna", &anna, "")
	for _, key := range keys {
		m, p, err := w.svc.Attend(w.ctx, m.Link, key)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.svc.Me(w.ctx, m, p); err != nil {
			t.Fatal(err)
		}
	}
	if got := states(m); got != "Kai admitted Lea admitted Ben waiting " {
		t.Fatalf("after the organiser came: %s", got)
	}
}

// Whoever is denied while their request to come in waits its turn stays out.
func TestADeniedParticipantIsNotAdmittedByARequestUnderWay(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{WaitForOrganiser: yes()})
	kai, err := w.join(m, "Kai", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	w.join(m, "Anna", &anna, "")
	m, p, err := w.svc.Attend(w.ctx, m.Link, kai.Key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.ActOnParticipant(w.ctx, m, actor(anna), 0, p.id, ActionDeny); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Me(w.ctx, m, p); err != nil || p.State != StateDenied {
		t.Fatalf("the request answers %s, %v", p.State, err)
	}
	if q, err := GetParticipant(w.ctx, w.db, m.id, p.id); err != nil || q.State != StateDenied {
		t.Fatalf("the participant is %+v, %v", q, err)
	}
}

func TestALockedMeetingTakesOnlyItsOrganisers(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{})
	org, _ := w.join(m, "Anna", &anna, "")
	m, err := w.svc.ActOnMeeting(w.ctx, m, ParticipantActor(org.Participant, ""), "Anna", ActionLock)
	if err != nil || !m.Locked {
		t.Fatalf("lock: %v", err)
	}
	if _, err := w.join(m, "Kai", nil, ""); !errors.Is(err, ErrLocked) {
		t.Fatalf("kai joined a locked meeting: %v", err)
	}
	if _, err := w.join(m, "Anna again", &anna, ""); err != nil {
		t.Fatalf("the organiser should still come in: %v", err)
	}
	if w.audit("meeting.locked") != 1 {
		t.Error("no audit entry")
	}
}

func TestRemovedParticipantsAreDroppedAndKeptOutOfTheRoom(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{})
	org, _ := w.join(m, "Anna", &anna, "")
	kai, _ := w.join(m, "Kai", nil, "")
	room := kai.Connection.Room
	w.sfu.Join(room, fakesfu.Participant{Identity: kai.Connection.Identity, Name: "Kai"})
	m, _ = Get(w.ctx, w.db, m.id)
	if _, err := w.svc.ActOnParticipant(w.ctx, m, ParticipantActor(org.Participant, ""), org.Participant.id, kai.Participant.id, ActionRemove); err != nil {
		t.Fatal(err)
	}
	if len(w.sfu.Room(room)) != 0 {
		t.Fatal("kai is still in the room")
	}
	// Kai comes back with the old token: the webhook drops him again.
	w.sfu.Join(room, fakesfu.Participant{Identity: kai.Connection.Identity, Name: "Kai"})
	err := w.svc.HandleEvent(w.ctx, &Event{Event: "participant_joined", Room: &struct {
		Name string `json:"name"`
	}{Name: room}, Participant: &RoomParticipant{Identity: kai.Connection.Identity}})
	if err != nil {
		t.Fatal(err)
	}
	if len(w.sfu.Room(room)) != 0 {
		t.Fatal("a removed participant stayed in the room")
	}
	_, kp, _ := w.svc.Attend(w.ctx, m.Link, kai.Key)
	if _, err := w.svc.Token(w.ctx, m, kp); !errors.Is(err, ErrNotAdmitted) {
		t.Fatalf("a removed participant got a token: %v", err)
	}
	// The organiser cannot be removed.
	if _, err := w.svc.ActOnParticipant(w.ctx, m, ParticipantActor(org.Participant, ""), 0, org.Participant.id, ActionRemove); !errors.Is(err, ErrOrganiserKept) {
		t.Fatalf("organiser removed: %v", err)
	}
}

// A removal the SFU did not hear of is told again: the person stays listed as
// in the room, and the next try takes them out.
func TestARemovalThatFailedCanBeRepeated(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{})
	org, _ := w.join(m, "Anna", &anna, "")
	kai, _ := w.join(m, "Kai", nil, "")
	room := kai.Connection.Room
	w.sfu.Join(room, fakesfu.Participant{Identity: kai.Connection.Identity, Name: "Kai"})
	if err := setInRoom(w.ctx, w.db, m.id, kai.Participant.id, true); err != nil {
		t.Fatal(err)
	}
	m, _ = Get(w.ctx, w.db, m.id)
	remove := func() error {
		_, err := w.svc.ActOnParticipant(w.ctx, m, ParticipantActor(org.Participant, ""), org.Participant.id, kai.Participant.id, ActionRemove)
		return err
	}
	w.sfu.SetDown(true)
	for range 2 {
		if err := remove(); !errors.Is(err, ErrSFUUnavailable) {
			t.Fatalf("a removal while the SFU is down: %v", err)
		}
	}
	if p, err := GetParticipant(w.ctx, w.db, m.id, kai.Participant.id); err != nil || p.State != StateRemoved || !p.InRoom {
		t.Fatalf("after the failed removal: %+v %v", p, err)
	}
	w.sfu.SetDown(false)
	if err := remove(); err != nil {
		t.Fatal(err)
	}
	if p, err := GetParticipant(w.ctx, w.db, m.id, kai.Participant.id); err != nil || p.InRoom || len(w.sfu.Room(room)) != 0 {
		t.Fatalf("kai is still in the room: %+v %v", p, err)
	}
}

// Rights the SFU did not take away are an error, and the next try takes them.
// The camera ends with its right, which is what was asked for.
func TestADemotionThatFailedCanBeRepeated(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{Profile: str(ProfileWebinar)})
	org, _ := w.join(m, "Anna", &anna, "")
	kai, _ := w.join(m, "Kai", nil, "")
	w.sfu.Join(kai.Connection.Room, fakesfu.Participant{Identity: kai.Connection.Identity,
		Tracks: []fakesfu.Track{{SID: "TR_cam", Source: "camera", Gone: true}}})
	m, _ = Get(w.ctx, w.db, m.id)
	act := func(action string) error {
		_, err := w.svc.ActOnParticipant(w.ctx, m, ParticipantActor(org.Participant, ""), org.Participant.id, kai.Participant.id, action)
		return err
	}
	if err := act(ActionPromote); err != nil {
		t.Fatal(err)
	}
	w.sfu.SetDown(true)
	if err := act(ActionDemote); !errors.Is(err, ErrSFUUnavailable) {
		t.Fatalf("a demotion while the SFU is down: %v", err)
	}
	w.sfu.SetDown(false)
	if err := act(ActionDemote); err != nil {
		t.Fatal(err)
	}
	if p := w.sfu.Room(kai.Connection.Room)[0]; p.Permission["can_publish"] != false {
		t.Errorf("after the demotion: %+v", p)
	}
	if n := w.audit("meeting.participant_demoted"); n != 1 {
		t.Errorf("%d audit entries of one demotion", n)
	}
}

func TestMuteStopsOnlyTheNamedSource(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{})
	org, _ := w.join(m, "Anna", &anna, "")
	kai, _ := w.join(m, "Kai", nil, "")
	w.sfu.Join(kai.Connection.Room, fakesfu.Participant{Identity: kai.Connection.Identity, Tracks: []fakesfu.Track{
		{SID: "TR_mic", Source: "microphone"}, {SID: "TR_cam", Source: "camera"}}})
	m, _ = Get(w.ctx, w.db, m.id)
	if _, err := w.svc.ActOnParticipant(w.ctx, m, ParticipantActor(org.Participant, ""), org.Participant.id, kai.Participant.id, ActionMuteAudio); err != nil {
		t.Fatal(err)
	}
	calls := w.sfu.Calls("MutePublishedTrack")
	if len(calls) != 1 || calls[0].Body["track_sid"] != "TR_mic" {
		t.Fatalf("mute calls %+v", calls)
	}
}

func TestPromotionGivesFullRightsAndAttributes(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{Profile: str(ProfileWebinar)})
	org, _ := w.join(m, "Anna", &anna, "")
	kai, _ := w.join(m, "Kai", nil, "")
	w.sfu.Join(kai.Connection.Room, fakesfu.Participant{Identity: kai.Connection.Identity})
	m, _ = Get(w.ctx, w.db, m.id)
	if _, err := w.svc.ActOnParticipant(w.ctx, m, ParticipantActor(org.Participant, ""), org.Participant.id, kai.Participant.id, ActionPromote); err != nil {
		t.Fatal(err)
	}
	p := w.sfu.Room(kai.Connection.Room)[0]
	if p.Attributes["neopbx.role"] != RoleCoOrganiser || p.Permission["can_publish"] != true {
		t.Fatalf("after promotion: %+v", p)
	}
	_, kp, _ := w.svc.Attend(w.ctx, m.Link, kai.Key)
	conn, _ := w.svc.Token(w.ctx, m, kp)
	if len(sourcesOf(t, conn.Token)) != 4 {
		t.Error("a co-organiser's new token lacks sources")
	}
}

func TestAnEmptyRoomEndsTheSessionAndAnAdHocMeetingCloses(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{})
	j, _ := w.join(m, "Anna", &anna, "")
	err := w.svc.HandleEvent(w.ctx, &Event{Event: "room_finished", Room: &struct {
		Name string `json:"name"`
	}{Name: j.Connection.Room}})
	if err != nil {
		t.Fatal(err)
	}
	m, _ = Get(w.ctx, w.db, m.id)
	if m.Live() || !m.Closed() || m.Session() != 2 {
		t.Fatalf("live %v closed %v session %d", m.Live(), m.Closed(), m.Session())
	}
	if _, err := w.join(m, "Kai", nil, ""); !errors.Is(err, ErrClosed) {
		t.Fatalf("joined a closed meeting: %v", err)
	}
	// The old key belongs to the old session.
	if _, _, err := w.svc.Attend(w.ctx, m.Link, j.Key); !errors.Is(err, ErrKeyInvalid) {
		t.Fatalf("old key: %v", err)
	}
}

func TestMeetingsDoNotCrossCompanies(t *testing.T) {
	w := newWorld(t)
	if err := w.db.InTx(w.ctx, func(tx *store.Tx) error { return access.SetMultiCompany(w.ctx, tx, true) }); err != nil {
		t.Fatal(err)
	}
	fern, other := w.department("Fernhill"), w.department("Other company")
	anna := w.person("anna", fern, "manager")
	olaf := w.person("olaf", other, "manager")
	m := w.instant(anna, Input{AllowGuests: new(bool)})
	if _, err := w.svc.Get(w.ctx, olaf, m.id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("olaf saw the meeting: %v", err)
	}
	if _, err := w.join(m, "Olaf", &olaf, ""); !errors.Is(err, ErrGuestsNotAllowed) {
		t.Fatalf("olaf of another company joined a meeting without guests: %v", err)
	}
	if _, err := w.join(m, "Guest", nil, ""); !errors.Is(err, ErrGuestsNotAllowed) {
		t.Fatalf("a guest joined: %v", err)
	}
	ben := w.person("ben", fern, "user")
	if _, err := w.join(m, "Ben", &ben, ""); err != nil {
		t.Fatalf("ben of the same company: %v", err)
	}
	// An invitation names no account of another company, so its address
	// gives nothing away and does not make a co-organiser there.
	start := w.now.Add(24 * time.Hour)
	sched, err := w.svc.Create(w.ctx, anna, actor(anna), Input{Kind: str(KindScheduled), Title: str("Review"),
		StartsAt: &httpx.Time{Time: start}, EndsAt: &httpx.Time{Time: start.Add(time.Hour)},
		Invitees: &[]InviteeInput{{Email: "olaf@fernhill.example", Role: RoleCoOrganiser}, {Email: "ben@fernhill.example", Role: RoleCoOrganiser}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range sched.Invitees {
		if linked := i.AccountID != nil; linked != (i.Email == "ben@fernhill.example") {
			t.Errorf("invitee %s linked to an account: %v", i.Email, linked)
		}
	}
	if role, err := w.svc.roleOf(w.ctx, sched, olaf.AccountID, olaf.Grants); err != nil || role != RoleParticipant {
		t.Errorf("olaf of another company would join as %q (%v)", role, err)
	}
	// A dial-in number of one company does not find another's meetings.
	if _, err := ByNumber(w.ctx, w.db, other, m.Number); !errors.Is(err, ErrNotFound) {
		t.Fatalf("by number across companies: %v", err)
	}
	// Two meetings never share a room.
	m2 := w.instant(olaf, Input{})
	if RoomName(m.id, m.session) == RoomName(m2.id, m2.session) {
		t.Fatal("rooms collide")
	}
}

func TestChatNeedsAdmissionAndTheRight(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{Rights: &Rights{Audio: true}})
	org, _ := w.join(m, "Anna", &anna, "")
	kai, _ := w.join(m, "Kai", nil, "")
	m, _ = Get(w.ctx, w.db, m.id)
	_, kp, _ := w.svc.Attend(w.ctx, m.Link, kai.Key)
	if _, err := w.svc.PostMessage(w.ctx, m, kp, "hello"); !errors.Is(err, ErrChatOff) {
		t.Fatalf("chat without the right: %v", err)
	}
	_, op, _ := w.svc.Attend(w.ctx, m.Link, org.Key)
	msg, err := w.svc.PostMessage(w.ctx, m, op, "  Welcome  ")
	if err != nil || msg.Body != "Welcome" {
		t.Fatalf("organiser chat: %v %v", msg, err)
	}
	list, err := w.svc.Chat().List(w.ctx, m, org.Participant, 0, 50)
	if err != nil || len(list) != 1 {
		t.Fatalf("chat list %v %v", list, err)
	}
	var sent bool
	for _, c := range w.sfu.Calls("SendData") {
		data, _ := base64.StdEncoding.DecodeString(c.Body["data"].(string))
		if bytes.Contains(data, []byte("Welcome")) && c.Body["topic"] == UpdateTopic {
			sent = true
		}
	}
	if !sent {
		t.Error("the message was not sent into the room")
	}
}

func TestWebhooksMustCarryTheSFUsSignatureOfTheBody(t *testing.T) {
	w := newWorld(t)
	body := []byte(`{"event":"room_finished","room":{"name":"neopbx-meeting-1-1"}}`)
	sum := sha256.Sum256(body)
	sign := func(secret string, hash []byte) string {
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.HS256, Key: []byte(secret)}, nil)
		tok, _ := josejwt.Signed(signer).Claims(map[string]any{"iss": fakesfu.Key, "sha256": base64.StdEncoding.EncodeToString(hash),
			"exp": w.now.Add(time.Minute).Unix(), "nbf": w.now.Add(-time.Minute).Unix()}).Serialize()
		return tok
	}
	sfu := w.svc.SFU()
	if ev, err := sfu.ReadEvent(body, "Bearer "+sign(fakesfu.Secret, sum[:])); err != nil || ev.Event != "room_finished" {
		t.Fatalf("good signature: %v", err)
	}
	if _, err := sfu.ReadEvent(body, sign("another-secret-of-the-same-length-000000000000", sum[:])); !errors.Is(err, ErrWebhook) {
		t.Fatalf("wrong secret: %v", err)
	}
	other := sha256.Sum256([]byte("{}"))
	if _, err := sfu.ReadEvent(body, sign(fakesfu.Secret, other[:])); !errors.Is(err, ErrWebhook) {
		t.Fatalf("hash of another body: %v", err)
	}
	if _, err := sfu.ReadEvent(body, ""); !errors.Is(err, ErrWebhook) {
		t.Fatalf("no signature: %v", err)
	}
}

func TestRecordingStartsOnlyInALiveMeetingAndFollowsTheEgress(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{})
	if _, err := w.svc.StartRecording(w.ctx, m, actor(anna), "Anna"); !errors.Is(err, ErrNotLive) {
		t.Fatalf("recording a meeting nobody is in: %v", err)
	}
	w.join(m, "Anna", &anna, "")
	m, _ = Get(w.ctx, w.db, m.id)
	r, err := w.svc.StartRecording(w.ctx, m, actor(anna), "Anna")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.StartRecording(w.ctx, m, actor(anna), "Anna"); !errors.Is(err, ErrRecordingRunning) {
		t.Fatalf("second recording: %v", err)
	}
	calls := w.sfu.Calls("StartRoomCompositeEgress")
	out := calls[0].Body["file_outputs"].([]any)[0].(map[string]any)
	if !strings.HasPrefix(out["filepath"].(string), w.svc.settings.RecordingsDir+"/meeting-") {
		t.Fatalf("file %v", out["filepath"])
	}
	done := &Event{Event: "egress_ended", EgressInfo: &EgressInfo{EgressID: "EG_1", Status: "EGRESS_COMPLETE",
		File: &struct {
			Filename string      `json:"filename"`
			Size     json.Number `json:"size"`
			Duration json.Number `json:"duration"`
		}{Size: "2048", Duration: "61000000000"}}}
	// The SFU sends an event again only when the server says it failed
	broken, cancel := context.WithCancel(w.ctx)
	cancel()
	if err := w.svc.HandleEvent(broken, done); err == nil {
		t.Error("an event the database did not take was acknowledged")
	}
	if err := w.svc.HandleEvent(w.ctx, done); err != nil {
		t.Fatal(err)
	}
	got, _ := GetRecording(w.ctx, w.db, r.id)
	if got.State != RecordingDone || got.SizeBytes != 2048 || got.DurationMs != 61000 {
		t.Fatalf("recording %+v", got)
	}
	path, err := w.svc.RecordingPath(got)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("mp4"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(time.Duration(DefaultRetentionDays+1) * 24 * time.Hour)
	// Nothing goes by the default while the setting cannot be read (#2781)
	if err := store.PutConfig(w.ctx, w.db, ConfigRetentionDays, "ten years", w.now); err != nil {
		t.Fatal(err)
	}
	if n, err := w.svc.ExpireRecordings(w.ctx); err == nil || n != 0 {
		t.Fatalf("a setting that cannot be read: expired %d %v", n, err)
	}
	if err := store.PutConfig(w.ctx, w.db, ConfigRetentionDays, strconv.Itoa(DefaultRetentionDays), w.now); err != nil {
		t.Fatal(err)
	}
	if n, err := w.svc.ExpireRecordings(w.ctx); err != nil || n != 1 {
		t.Fatalf("expired %d %v", n, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the expired file is still there")
	}
}

func TestDeletingAMeetingTakesItsRecordingFilesAlong(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{})
	w.join(m, "Anna", &anna, "")
	m, _ = Get(w.ctx, w.db, m.id)
	r, err := w.svc.StartRecording(w.ctx, m, actor(anna), "Anna")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Delete(w.ctx, anna, actor(anna), m.id); !errors.Is(err, ErrRecordingRunning) {
		t.Fatalf("deleting a meeting while it records: %v", err)
	}
	// The meeting ends; the egress has not said yet that the file is done,
	// which must not keep the meeting from being deleted.
	if m, err = w.svc.ActOnMeeting(w.ctx, m, actor(anna), "Anna", ActionEnd); err != nil {
		t.Fatal(err)
	}
	got, _ := GetRecording(w.ctx, w.db, r.id)
	if got.State != RecordingStarting || got.file == "" {
		t.Fatalf("recording %+v", got)
	}
	path := filepath.Join(w.svc.settings.RecordingsDir, got.file)
	if err := os.WriteFile(path, []byte("mp4"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Delete(w.ctx, anna, actor(anna), m.id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the recording's file stayed after its meeting was deleted")
	}
	if _, err := GetRecording(w.ctx, w.db, r.id); !errors.Is(err, ErrRecordingNotFound) {
		t.Errorf("the recording's row: %v", err)
	}
}

func TestConfigsKeepTheSFUOnTheLoopbackAndWriteOnlyWhatIsOn(t *testing.T) {
	dir := t.TempDir()
	s := Settings{On: true, SFUURL: "http://127.0.0.1:7880", ConfigDir: dir, RTCPortStart: 50000, RTCPortEnd: 50999, RTCTCPPort: 7881,
		SIPPort: 5070, SIPRTPStart: 51000, SIPRTPEnd: 51099, BusAddress: "127.0.0.1:6390", WebhookURL: "http://127.0.0.1:3376/api/meetings/sfu-events"}
	k := Keys{Secret: strings.Repeat("s", 64), BusPassword: strings.Repeat("b", 64)}
	changed, err := WriteConfigs(s, k)
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	lk, _ := os.ReadFile(filepath.Join(dir, FileLiveKit))
	for _, want := range []string{`bind_addresses: ["127.0.0.1"]`, "port: 7880", "port_range_start: 50000", "auto_create: false", "neopbx: \"" + k.Secret + "\""} {
		if !strings.Contains(string(lk), want) {
			t.Errorf("livekit.yaml lacks %q:\n%s", want, lk)
		}
	}
	if strings.Contains(string(lk), "redis") {
		t.Error("the bus is named although neither dial-in nor recording is on")
	}
	if _, err := os.Stat(filepath.Join(dir, FileSIP)); !os.IsNotExist(err) {
		t.Error("sip.yaml without dial-in")
	}
	if changed, _ := WriteConfigs(s, k); changed {
		t.Error("writing the same settings again changed something")
	}
	s.DialIn = true
	if _, err := WriteConfigs(s, k); err != nil {
		t.Fatal(err)
	}
	sip, _ := os.ReadFile(filepath.Join(dir, FileSIP))
	valkey, _ := os.ReadFile(filepath.Join(dir, FileValkey))
	if !strings.Contains(string(sip), `listen_ip: "127.0.0.1"`) || !strings.Contains(string(valkey), "bind 127.0.0.1") || !strings.Contains(string(valkey), "requirepass") {
		t.Errorf("sip.yaml or valkey.conf not on the loopback:\n%s\n%s", sip, valkey)
	}
	info, _ := os.Stat(filepath.Join(dir, FileLiveKit))
	if info.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", info.Mode().Perm())
	}
	s.On = false
	if _, err := WriteConfigs(s, k); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, FileLiveKit)); !os.IsNotExist(err) {
		t.Error("livekit.yaml stays with meetings off")
	}
}

// valkey.conf whole: on the loopback (Docker) or on a socket alone (the
// native install, #2257), always with the password, nothing on disk and a
// memory limit
func TestValkeyConfIsWhatTheBusNeedsAndNothingMore(t *testing.T) {
	k := Keys{Secret: strings.Repeat("s", 64), BusPassword: strings.Repeat("b", 64)}
	tail := "protected-mode yes\nrequirepass \"" + k.BusPassword + "\"\nsave \"\"\nappendonly no\nmaxmemory 64mb\nmaxmemory-policy noeviction\n"
	for _, c := range []struct{ bus, head string }{
		{"127.0.0.1:6390", "bind 127.0.0.1\nport 6390\n"},
		{"/run/neopbx-bus/valkey.sock", "port 0\nunixsocket \"/run/neopbx-bus/valkey.sock\"\nunixsocketperm 770\n"},
	} {
		s := Settings{On: true, DialIn: true, SFUURL: "http://127.0.0.1:7880", ConfigDir: t.TempDir(), RTCPortStart: 50000, RTCPortEnd: 50999,
			RTCTCPPort: 7881, SIPPort: 5070, SIPRTPStart: 51000, SIPRTPEnd: 51199, BusAddress: c.bus}
		files, err := Configs(s, k)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := string(files[FileValkey]), header+c.head+tail; got != want {
			t.Errorf("valkey.conf for %s:\n%s\nwant:\n%s", c.bus, got, want)
		}
		for _, name := range []string{FileLiveKit, FileSIP} {
			if want := "redis:\n  address: " + strconv.Quote(c.bus) + "\n"; !strings.Contains(string(files[name]), want) {
				t.Errorf("%s does not name the bus %s:\n%s", name, c.bus, files[name])
			}
		}
	}
}

func TestKeysAreMadeOnceAndSealed(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	a, err := LoadKeys(ctx, db, "a-test-secret-of-some-length")
	if err != nil || len(a.Secret) != 64 || a.Secret == a.BusPassword {
		t.Fatalf("%v %v", a, err)
	}
	b, _ := LoadKeys(ctx, db, "a-test-secret-of-some-length")
	if a != b {
		t.Fatal("the keys changed on the second load")
	}
	saved, _, _ := db.GetConfig(ctx, configSecret)
	if strings.Contains(saved, a.Secret) {
		t.Fatal("the SFU secret is stored in plain text")
	}
}

func TestInvitationsFoldLinesAndEscapeText(t *testing.T) {
	m := &Meeting{Link: "abc", Title: "Plan; budget, Q1", StartsAt: httpx.TimeOf(time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)),
		EndsAt: httpx.TimeOf(time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)), Invitees: []Invitee{{Email: "kai@example.org", Name: "Kai \"K\" Lang"}}}
	out := string(ICS(Invitation{Meeting: m, URL: "https://pbx.example.com/meet/abc", Description: strings.Repeat("Join the meeting äöü. ", 8), Now: m.StartsAt.Time}))
	for _, want := range []string{"METHOD:REQUEST", "DTSTART:20261210T090000Z", "SUMMARY:Plan\\; budget\\, Q1", "UID:meeting-abc@neopbx", "CN=\"Kai K Lang\""} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	for _, line := range strings.Split(out, "\r\n") {
		if len(line) > 75 {
			t.Errorf("line of %d octets: %q", len(line), line)
		}
	}
	if !strings.HasSuffix(out, "END:VCALENDAR\r\n") {
		t.Error("lines must end with CRLF")
	}
}

// A recording whose egress dies ends as failed after a timeout and does
// not block the next one (#581).
func TestARecordingTheEgressLeftBehindFailsAndFreesTheMeeting(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{})
	w.join(m, "Anna", &anna, "")
	m, _ = Get(w.ctx, w.db, m.id)
	// Never started: the egress said nothing.
	first, err := w.svc.StartRecording(w.ctx, m, actor(anna), "Anna")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.StartRecording(w.ctx, m, actor(anna), "Anna"); !errors.Is(err, ErrRecordingRunning) {
		t.Fatalf("a second recording right away: %v", err)
	}
	w.now = w.now.Add(recordingStartTimeout + time.Second)
	second, err := w.svc.StartRecording(w.ctx, m, actor(anna), "Anna")
	if err != nil {
		t.Fatalf("a recording after a start that never came: %v", err)
	}
	if got, _ := GetRecording(w.ctx, w.db, first.id); got.State != RecordingFailed {
		t.Fatalf("the first recording: %+v", got)
	}
	// Running, then stopped, and the egress never says it is done.
	if err := w.svc.HandleEvent(w.ctx, &Event{Event: "egress_updated", EgressInfo: &EgressInfo{EgressID: "EG_2", Status: "EGRESS_ACTIVE"}}); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(time.Hour)
	if n, err := w.svc.FailStuckRecordings(w.ctx, 0); err != nil || n != 0 {
		t.Fatalf("a running recording was marked: %d %v", n, err)
	}
	if err := w.svc.StopRecording(w.ctx, m, actor(anna)); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(recordingStopTimeout + time.Second)
	if n, err := w.svc.FailStuckRecordings(w.ctx, 0); err != nil || n != 1 {
		t.Fatalf("the stopped recording: %d %v", n, err)
	}
	if got, _ := GetRecording(w.ctx, w.db, second.id); got.State != RecordingFailed {
		t.Fatalf("the second recording: %+v", got)
	}
	// The failed ones go with the retention like the others.
	w.now = w.now.Add(time.Duration(DefaultRetentionDays+1) * 24 * time.Hour)
	if n, err := w.svc.ExpireRecordings(w.ctx); err != nil || n != 2 {
		t.Fatalf("expired %d %v", n, err)
	}
}

// However many ask at once, one recording of a meeting runs.
func TestTwoStartsAtOnceMakeOneRecording(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{})
	w.join(m, "Anna", &anna, "")
	m, _ = Get(w.ctx, w.db, m.id)
	const starts = 8
	errs := make(chan error, starts)
	begin := make(chan struct{})
	for range starts {
		go func() {
			<-begin
			_, err := w.svc.StartRecording(w.ctx, m, actor(anna), "Anna")
			errs <- err
		}()
	}
	close(begin)
	started := 0
	for range starts {
		if err := <-errs; err == nil {
			started++
		} else if !errors.Is(err, ErrRecordingRunning) {
			t.Error(err)
		}
	}
	if n := len(w.sfu.Calls("StartRoomCompositeEgress")); started != 1 || n != 1 {
		t.Errorf("%d starts were taken and %d recordings run", started, n)
	}
}

// One stop ends every recording of the meeting that runs.
func TestStopEndsEveryRunningRecording(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{})
	w.join(m, "Anna", &anna, "")
	m, _ = Get(w.ctx, w.db, m.id)
	for i := range 2 {
		r, err := w.svc.StartRecording(w.ctx, m, actor(anna), "Anna")
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			// Out of the way of the second start
			if _, err := w.db.Exec(w.ctx, `UPDATE meeting_recordings SET state = 'done' WHERE id = ?`, r.id); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := w.db.Exec(w.ctx, `UPDATE meeting_recordings SET state = 'recording'`); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.StopRecording(w.ctx, m, actor(anna)); err != nil {
		t.Fatal(err)
	}
	if n, logged := len(w.sfu.Calls("StopEgress")), w.audit("meeting.recording_stopped"); n != 2 || logged != 2 {
		t.Errorf("%d of 2 recordings were stopped, %d logged", n, logged)
	}
}

// A stop also ends a recording that the egress has not answered for yet, whose
// id the server does not know, and that of somebody who asked and left.
func TestStopEndsARecordingThatIsStarting(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{})
	w.join(m, "Anna", &anna, "")
	m, _ = Get(w.ctx, w.db, m.id)
	asking, leave := context.WithCancel(w.ctx)
	w.sfu.OnEgress = func() {
		if err := w.svc.StopRecording(w.ctx, m, actor(anna)); err != nil {
			t.Error(err)
		}
		leave()
	}
	r, err := w.svc.StartRecording(asking, m, actor(anna), "Anna")
	if err != nil {
		t.Fatal(err)
	}
	if calls := w.sfu.Calls("StopEgress"); len(calls) != 1 || calls[0].Body["egress_id"] != "EG_1" {
		t.Errorf("the egress was told to stop: %+v", calls)
	}
	if got, err := GetRecording(w.ctx, w.db, r.id); err != nil || got.egressID != "EG_1" || got.EndedAt.IsZero() {
		t.Errorf("the recording: %+v %v", got, err)
	}
}

// One participant at a time is shown large, and the choice is the SFU's to
// keep: a server that started since moves it all the same.
func TestTheSpotlightIsOnOneParticipant(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{})
	org, _ := w.join(m, "Anna", &anna, "")
	kai, _ := w.join(m, "Kai", nil, "")
	lea, _ := w.join(m, "Lea", nil, "")
	room := kai.Connection.Room
	w.sfu.Join(room, fakesfu.Participant{Identity: kai.Connection.Identity})
	w.sfu.Join(room, fakesfu.Participant{Identity: lea.Connection.Identity})
	m, _ = Get(w.ctx, w.db, m.id)
	act := func(p *Joined, action string) {
		t.Helper()
		if _, err := w.svc.ActOnParticipant(w.ctx, m, ParticipantActor(org.Participant, ""), org.Participant.id, p.Participant.id, action); err != nil {
			t.Fatal(err)
		}
	}
	lit := func() (out []string) {
		for _, p := range w.sfu.Room(room) {
			if p.Attributes[AttributeSpotlight] == "1" {
				out = append(out, p.Identity)
			}
		}
		return out
	}
	act(kai, ActionSpotlight)
	act(lea, ActionSpotlight)
	if got := lit(); len(got) != 1 || got[0] != lea.Connection.Identity {
		t.Fatalf("large are %v", got)
	}
	act(kai, ActionUnspotlight)
	if got := lit(); len(got) != 1 {
		t.Fatalf("somebody else's end took it: %v", got)
	}
	act(lea, ActionUnspotlight)
	if got := lit(); len(got) != 0 {
		t.Fatalf("still large: %v", got)
	}
}

func TestACameraIsAskedForOnceAMinuteAndOnlyWhereItIsAllowed(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{})
	org, _ := w.join(m, "Anna", &anna, "")
	kai, _ := w.join(m, "Kai", nil, "")
	lea, _ := w.join(m, "Lea", nil, "")
	w.sfu.Join(kai.Connection.Room, fakesfu.Participant{Identity: kai.Connection.Identity})
	m, _ = Get(w.ctx, w.db, m.id)
	ask := func(p *Joined) error {
		_, err := w.svc.ActOnParticipant(w.ctx, m, ParticipantActor(org.Participant, ""), org.Participant.id, p.Participant.id, ActionAskCamera)
		return err
	}
	before := len(w.sfu.Calls("SendData"))
	if err := ask(kai); err != nil {
		t.Fatal(err)
	}
	calls := w.sfu.Calls("SendData")[before:]
	if len(calls) != 1 {
		t.Fatalf("%d messages", len(calls))
	}
	to, _ := calls[0].Body["destination_identities"].([]any)
	if len(to) != 1 || to[0] != kai.Connection.Identity {
		t.Fatalf("asked %v", calls[0].Body["destination_identities"])
	}
	if err := ask(kai); !errors.Is(err, ErrCameraAsked) {
		t.Fatalf("again at once: %v", err)
	}
	if err := ask(lea); err != nil {
		t.Fatalf("somebody else: %v", err)
	}
	w.now = w.now.Add(askEvery)
	if err := ask(kai); err != nil {
		t.Fatalf("a minute later: %v", err)
	}
	m.Rights.Video = false
	w.now = w.now.Add(askEvery)
	if err := ask(kai); !errors.Is(err, ErrActionInvalid) {
		t.Fatalf("where cameras are off: %v", err)
	}
}
