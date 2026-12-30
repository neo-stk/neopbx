package meetings

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// room is a live meeting with its organiser and guests in it.
type room struct {
	*world
	link string
	anna *Participant
}

func newRoom(t *testing.T, db *store.DB, in Input) (*room, Viewer) {
	w := newWorldOn(t, db)
	w.svc.dataDir = t.TempDir()
	w.svc.SetFileCheck(func(_ context.Context, name string, data []byte) (string, string, error) {
		if strings.HasSuffix(name, ".exe") {
			return "", "", ErrFileType
		}
		return name, "text/plain", nil
	})
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, in)
	org, err := w.join(m, "Anna", &anna, "")
	if err != nil {
		t.Fatal(err)
	}
	return &room{world: w, link: m.Link, anna: org.Participant}, anna
}

// m is the meeting as it is now.
func (r *room) m() *Meeting {
	r.t.Helper()
	m, err := ByLink(r.ctx, r.db, r.link)
	if err != nil {
		r.t.Fatal(err)
	}
	return m
}

func (r *room) guest(name string, v *Viewer) *Joined {
	r.t.Helper()
	j, err := r.join(r.m(), name, v, "")
	if err != nil {
		r.t.Fatal(err)
	}
	return j
}

// sent is what went into the room through the SFU since the first n messages.
func (r *room) sent(n int) string {
	r.t.Helper()
	var out strings.Builder
	for _, c := range r.sfu.Calls("SendData")[n:] {
		b, _ := base64.StdEncoding.DecodeString(c.Body["data"].(string))
		out.Write(b)
	}
	return out.String()
}

// Where names are hidden, no participant learns another's: not from the lists,
// not from a message or a question and not from the SFU.
func TestHiddenNamesReachOnlyWhoRunsTheMeeting(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, anna := newRoom(t, db, Input{HideNames: yes()})
		kai, lea := r.guest("Kai", nil), r.guest("Lea", nil)
		if got := claimsOf(t, kai.Connection.Token)["name"]; got != "#2" {
			t.Errorf("the SFU names Kai %v", got)
		}
		before := len(r.sfu.Calls("SendData"))
		if _, err := r.svc.PostMessage(r.ctx, r.m(), kai.Participant, "Hello"); err != nil {
			t.Fatal(err)
		}
		if _, err := r.svc.SendFile(r.ctx, r.m(), kai.Participant, "", "plan.txt", []byte("x")); err != nil {
			t.Fatal(err)
		}
		if err := r.svc.Ask(r.ctx, r.m(), kai.Participant, "When?"); err != nil {
			t.Fatal(err)
		}
		if s := r.sent(before); strings.Contains(s, "Kai") || !strings.Contains(s, `"kind":"chat"`) {
			t.Errorf("into the room went %s", s)
		}
		names := func(v *Participant) (out []string) {
			t.Helper()
			people, err := r.svc.ParticipantsFor(r.ctx, r.m(), v)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range people {
				out = append(out, p.Name)
			}
			slices.Sort(out)
			messages, err := r.svc.Chat().List(r.ctx, r.m(), v, 0, 10)
			if err != nil {
				t.Fatal(err)
			}
			questions, err := r.svc.Questions(r.ctx, r.m(), v)
			if err != nil {
				t.Fatal(err)
			}
			return append(out, messages[0].Name, questions[0].Name)
		}
		if got := strings.Join(names(lea.Participant), " "); got != "#2 Anna Lea #2 #2" {
			t.Errorf("Lea reads %s", got)
		}
		if got := strings.Join(names(r.anna), " "); got != "Anna Kai Lea Kai Kai" {
			t.Errorf("the organiser reads %s", got)
		}
		ben := r.person("ben", r.department("Support"), "user")
		r.guest("Ben", &ben)
		caller, _, err := r.svc.JoinByPhone(r.ctx, r.m(), "+493023125017")
		if err != nil {
			t.Fatal(err)
		}
		// So does the picture of a recording, which shows the room's names
		if got := caller.party(); got.Name != "#5" || got.Number != caller.ID {
			t.Errorf("a caller's leg into the room is %+v", got)
		}
		people, err := r.svc.ParticipantsFor(r.ctx, r.m(), lea.Participant)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range people {
			if p.Role == RoleParticipant && p.AccountID != nil {
				t.Errorf("%s has the account %s", p.Name, *p.AccountID)
			}
		}
		no := false
		if _, err := r.svc.Update(r.ctx, anna, actor(anna), r.m().id, Input{HideNames: &no}); !errors.Is(err, ErrNamesLive) {
			t.Errorf("changed while people are in it: %v", err)
		}
	})
}

func TestAMeetingsFilesEndWithIt(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, anna := newRoom(t, db, Input{})
		kai := r.guest("Kai", nil).Participant
		send := func(name string, data string) (Message, error) {
			return r.svc.SendFile(r.ctx, r.m(), kai, "", name, []byte(data))
		}
		if _, err := send("run.exe", "MZ"); !errors.Is(err, ErrFileType) {
			t.Errorf("a program: %v", err)
		}
		if _, err := send("big.txt", strings.Repeat("x", MaxFile+1)); !errors.Is(err, ErrFileTooLarge) {
			t.Errorf("a file over the limit: %v", err)
		}
		msg, err := send("plan.txt", "the plan")
		if err != nil || msg.File == nil || msg.File.Name != "plan.txt" {
			t.Fatalf("%+v, %v", msg, err)
		}
		list, err := r.svc.Chat().List(r.ctx, r.m(), r.anna, 0, 10)
		if err != nil || len(list) != 1 || list[0].File == nil || list[0].File.SizeBytes != 8 {
			t.Fatalf("the chat %+v, %v", list, err)
		}
		id, _ := parseID(msg.File.ID)
		_, data, err := r.svc.OpenFile(r.ctx, r.m(), r.anna, id)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(data)
		_ = data.Close()
		if string(b) != "the plan" {
			t.Errorf("read %q", b)
		}
		// Whoever waits in another meeting has no way to it
		other := r.instant(anna, Input{})
		ben, err := r.join(other, "Ben", nil, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := r.svc.OpenFile(r.ctx, other, ben.Participant, id); !errors.Is(err, ErrFileNotFound) {
			t.Errorf("from another meeting: %v", err)
		}
		if _, err := r.db.Exec(r.ctx, `UPDATE meeting_files SET size_bytes = ?`, maxSessionFiles); err != nil {
			t.Fatal(err)
		}
		if _, err := send("more.txt", "x"); !errors.Is(err, ErrFilesFull) {
			t.Errorf("over what a meeting may keep: %v", err)
		}
		dir := filepath.Join(r.svc.dataDir, FilesDir)
		if left, _ := os.ReadDir(dir); len(left) != 1 {
			t.Fatalf("%d files kept, one was taken", len(left))
		}
		if _, err := r.svc.ActOnMeeting(r.ctx, r.m(), actor(anna), "Anna", ActionEnd); err != nil {
			t.Fatal(err)
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%d files outlive the meeting", len(left))
		}
	})
}

func TestQuestionsOfAWebinarShowOnceTheyAreAnswered(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, _ := newRoom(t, db, Input{Profile: str(ProfileWebinar)})
		kai, lea := r.guest("Kai", nil).Participant, r.guest("Lea", nil).Participant
		if err := r.svc.Ask(r.ctx, r.m(), kai, "  When does it ship?  "); err != nil {
			t.Fatal(err)
		}
		seen := func(v *Participant) []Question {
			t.Helper()
			q, err := r.svc.Questions(r.ctx, r.m(), v)
			if err != nil {
				t.Fatal(err)
			}
			return q
		}
		if a, k, l := seen(r.anna), seen(kai), seen(lea); len(a) != 1 || len(k) != 1 || !k[0].Mine || len(l) != 0 {
			t.Fatalf("anna %+v, kai %+v, lea %+v", a, k, l)
		}
		id, _ := parseID(seen(kai)[0].ID)
		act := func(p *Participant, action, answer string) error {
			return r.svc.ActOnQuestion(r.ctx, r.m(), p, id, action, answer)
		}
		if err := act(lea, QuestionVote, ""); !errors.Is(err, ErrQuestionNotFound) {
			t.Errorf("a vote for a question one does not see: %v", err)
		}
		if err := act(kai, QuestionAnswer, "Soon"); !errors.Is(err, ErrNotOrganiser) {
			t.Errorf("a guest answers: %v", err)
		}
		if err := act(r.anna, QuestionAnswer, "In May"); err != nil {
			t.Fatal(err)
		}
		if l := seen(lea); len(l) != 1 || l[0].Answer != "In May" || l[0].Body != "When does it ship?" {
			t.Errorf("lea after the answer %+v", l)
		}
		if err := act(r.anna, QuestionDismiss, ""); err != nil {
			t.Fatal(err)
		}
		if l := seen(lea); len(l) != 0 {
			t.Errorf("lea after it was dismissed %+v", l)
		}
		for range maxOpenQuestions {
			if err := r.svc.Ask(r.ctx, r.m(), kai, "And?"); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.svc.Ask(r.ctx, r.m(), kai, "And?"); !errors.Is(err, ErrQuestionsLimit) {
			t.Errorf("one more question: %v", err)
		}
	})
}

func TestQuestionsOfAMeetingAreAskedTogether(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, _ := newRoom(t, db, Input{})
		kai, lea := r.guest("Kai", nil).Participant, r.guest("Lea", nil).Participant
		for _, q := range []string{"First?", "Second?"} {
			if err := r.svc.Ask(r.ctx, r.m(), kai, q); err != nil {
				t.Fatal(err)
			}
		}
		list, _ := r.svc.Questions(r.ctx, r.m(), lea)
		second, _ := parseID(list[1].ID)
		for range 2 {
			if err := r.svc.ActOnQuestion(r.ctx, r.m(), lea, second, QuestionVote, ""); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.svc.ActOnQuestion(r.ctx, r.m(), kai, second, QuestionVote, ""); !errors.Is(err, ErrActionInvalid) {
			t.Errorf("a vote for one's own: %v", err)
		}
		list, _ = r.svc.Questions(r.ctx, r.m(), lea)
		if list[0].Body != "Second?" || list[0].Votes != 1 || !list[0].Voted {
			t.Errorf("the one people ask for first: %+v", list)
		}
	})
}

// A poll counts each person once and keeps no trace of who chose what.
func TestAPollDoesNotSayWhoChoseWhat(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, _ := newRoom(t, db, Input{})
		ben := r.person("ben", r.department("Support"), "user")
		benIn := r.guest("Ben", &ben)
		kai, lea := r.guest("Kai", nil).Participant, r.guest("Lea", nil).Participant
		start := func(p *Participant, options ...string) error {
			return r.svc.StartPoll(r.ctx, r.m(), p, "", "Where to?", options, false)
		}
		if err := start(kai, "Berlin", "Oslo"); !errors.Is(err, ErrNotOrganiser) {
			t.Errorf("a guest starts a poll: %v", err)
		}
		if err := start(r.anna, "Berlin", " Berlin ", ""); !errors.Is(err, ErrPollInvalid) {
			t.Errorf("one answer to choose: %v", err)
		}
		if err := start(r.anna, "Berlin", "Oslo", "Rome"); err != nil {
			t.Fatal(err)
		}
		poll := func(v *Participant) Poll {
			t.Helper()
			list, err := r.svc.Polls(r.ctx, r.m(), v)
			if err != nil || len(list) != 1 {
				t.Fatalf("%+v, %v", list, err)
			}
			return list[0]
		}
		if !poll(kai).Few {
			t.Error("four people, and the poll does not say that the result may name them")
		}
		id, _ := parseID(poll(kai).ID)
		vote := func(p *Participant, choice ...int) error {
			return r.svc.Vote(r.ctx, r.m(), p, id, choice)
		}
		for _, wrong := range [][]int{{}, {0, 1}, {3}, {-1}} {
			if err := vote(kai, wrong...); !errors.Is(err, ErrVoteInvalid) {
				t.Errorf("%v: %v", wrong, err)
			}
		}
		audited := func() (n int) {
			if err := r.db.QueryRow(r.ctx, `SELECT COUNT(*) FROM audit_log`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		entries, before := audited(), len(r.sfu.Calls("SendData"))
		// The last who came votes first
		for _, v := range []struct {
			p      *Participant
			choice int
		}{{lea, 1}, {kai, 1}, {benIn.Participant, 2}} {
			if err := vote(v.p, v.choice); err != nil {
				t.Fatal(err)
			}
		}
		if audited() != entries {
			t.Error("the votes are in the audit log")
		}
		if s := r.sent(before); s != strings.Repeat(`{"kind":"polls"}`, 3) {
			t.Errorf("into the room went %s", s)
		}
		if err := vote(kai, 0); !errors.Is(err, ErrVoted) {
			t.Errorf("a second vote: %v", err)
		}
		// Ben comes in again: the same account, another participant
		again := r.guest("Ben", &ben).Participant
		if err := vote(again, 0); !errors.Is(err, ErrVoted) || !poll(again).Voted {
			t.Errorf("the same account again: %v", err)
		}
		for _, v := range []*Participant{r.anna, kai} {
			p := poll(v)
			if p.Voters != 3 || slices.ContainsFunc(p.Options, func(o PollOption) bool { return o.Votes != nil }) {
				t.Errorf("while it is open: %+v", p)
			}
		}
		// The rows of who voted lie in the order they came into the meeting
		rows, err := r.db.Query(r.ctx, `SELECT participant_id FROM meeting_poll_voters`)
		if err != nil {
			t.Fatal(err)
		}
		var order []int64
		for rows.Next() {
			var p int64
			if err := rows.Scan(&p); err != nil {
				t.Fatal(err)
			}
			order = append(order, p)
		}
		rows.Close()
		if len(order) != 3 || !slices.IsSorted(order) {
			t.Errorf("the rows tell the order of the votes: %v", order)
		}
		if err := r.svc.ActOnPoll(r.ctx, r.m(), r.anna, "", id, PollClose); err != nil {
			t.Fatal(err)
		}
		p := poll(kai)
		if *p.Options[0].Votes != 0 || *p.Options[1].Votes != 2 || *p.Options[2].Votes != 1 {
			t.Errorf("the result %+v", p.Options)
		}
		if err := vote(r.anna, 0); !errors.Is(err, ErrPollClosed) {
			t.Errorf("a vote after its end: %v", err)
		}
	})
}

// Neither the rows of who voted nor those of the answers show one vote: SQLite's
// triggers see in which order and which rows a vote writes.
func TestAVoteWritesAllRowsInTheSameOrder(t *testing.T) {
	db := storetest.Migrated(t)
	if db.Pick("sqlite", "") == "" {
		t.Skip("the triggers are SQLite's")
	}
	r, _ := newRoom(t, db, Input{})
	kai, lea, mia := r.guest("Kai", nil).Participant, r.guest("Lea", nil).Participant, r.guest("Mia", nil).Participant
	if err := r.svc.StartPoll(r.ctx, r.m(), r.anna, "", "Where to?", []string{"Berlin", "Oslo", "Rome"}, false); err != nil {
		t.Fatal(err)
	}
	list, _ := r.svc.Polls(r.ctx, r.m(), kai)
	id, _ := parseID(list[0].ID)
	for _, q := range []string{`CREATE TABLE written (n INTEGER PRIMARY KEY, what TEXT)`,
		`CREATE TRIGGER v AFTER INSERT ON meeting_poll_voters BEGIN INSERT INTO written (what) VALUES ('v' || NEW.participant_id); END`,
		`CREATE TRIGGER o AFTER UPDATE ON meeting_poll_options BEGIN INSERT INTO written (what) VALUES ('o' || NEW.position); END`} {
		if _, err := db.Exec(r.ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []*Participant{mia, kai, lea} { // not in the order they came
		if err := r.svc.Vote(r.ctx, r.m(), p, id, []int{1}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := db.Query(r.ctx, `SELECT what FROM written ORDER BY n`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	k, l, m := "v"+kai.ID, "v"+lea.ID, "v"+mia.ID
	if want := []string{"o0", "o1", "o2", m, "o0", "o1", "o2", k, m, "o0", "o1", "o2", k, l, m}; !slices.Equal(got, want) {
		t.Errorf("three votes wrote %v, want %v", got, want)
	}
}

// Who voted is gone once a poll is closed, by hand or as the meeting ends, and a
// single vote stays a secret.
func TestAClosedPollKeepsNobodysVote(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, anna := newRoom(t, db, Input{})
		kai, lea := r.guest("Kai", nil).Participant, r.guest("Lea", nil).Participant
		start := func() int64 {
			t.Helper()
			if err := r.svc.StartPoll(r.ctx, r.m(), r.anna, "", "Where to?", []string{"Berlin", "Oslo"}, false); err != nil {
				t.Fatal(err)
			}
			list, _ := r.svc.Polls(r.ctx, r.m(), kai)
			id, _ := parseID(list[0].ID)
			return id
		}
		newest := func() Poll {
			t.Helper()
			list, err := r.svc.Polls(r.ctx, r.m(), kai)
			if err != nil {
				t.Fatal(err)
			}
			return list[0]
		}
		voters := func() (n int) {
			t.Helper()
			if err := db.QueryRow(r.ctx, `SELECT COUNT(*) FROM meeting_poll_voters`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		vote := func(p *Participant, id int64) {
			t.Helper()
			if err := r.svc.Vote(r.ctx, r.m(), p, id, []int{1}); err != nil {
				t.Fatal(err)
			}
		}
		one := start()
		vote(kai, one)
		for _, action := range []string{PollClose, PollDelete} {
			if err := r.svc.ActOnPoll(r.ctx, r.m(), kai, "", one, action); !errors.Is(err, ErrNotOrganiser) {
				t.Errorf("a guest does %s: %v", action, err)
			}
		}
		if p := newest(); p.State != PollOpen {
			t.Fatalf("a guest changed it: %+v", p)
		}
		if err := r.svc.ActOnPoll(r.ctx, r.m(), r.anna, "", one, PollClose); err != nil {
			t.Fatal(err)
		}
		if p := newest(); p.Voters != 1 || p.Few || p.Voted || p.Options[1].Votes != nil || voters() != 0 {
			t.Errorf("closed after one vote: %+v, %d voters kept", p, voters())
		}
		if err := r.svc.Vote(r.ctx, r.m(), lea, one, []int{0}); !errors.Is(err, ErrPollClosed) || newest().Voters != 1 {
			t.Errorf("a vote after its end: %v, %+v", err, newest())
		}
		two := start()
		vote(kai, two)
		vote(lea, two)
		if err := r.svc.ActOnPoll(r.ctx, r.m(), r.anna, "", two, PollClose); err != nil {
			t.Fatal(err)
		}
		if p := newest(); p.Voters != 2 || !p.Few || *p.Options[1].Votes != 2 {
			t.Errorf("closed after two votes: %+v", p)
		}
		vote(kai, start())
		if _, err := r.svc.ActOnMeeting(r.ctx, r.m(), actor(anna), "Anna", ActionEnd); err != nil {
			t.Fatal(err)
		}
		if n := voters(); n != 0 {
			t.Errorf("%d voters outlive the meeting", n)
		}
	})
}

// A guest who joins again from the same tab is the same person, and nothing
// says so of another session.
func TestAGuestWhoJoinsAgainIsTheSamePerson(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, _ := newRoom(t, db, Input{})
		in := func(key string) *Participant {
			t.Helper()
			j, err := r.svc.Join(r.ctx, r.link, JoinRequest{Name: "Kai", IP: "192.0.2.10", GuestKey: key})
			if err != nil {
				t.Fatal(err)
			}
			return j.Participant
		}
		tab, otherTab := strings.Repeat("a1", 24), strings.Repeat("b2", 24)
		kai, again, lea, short := in(tab), in(tab), in(otherTab), in("a1")
		if err := r.svc.StartPoll(r.ctx, r.m(), r.anna, "", "Where to?", []string{"Berlin", "Oslo"}, false); err != nil {
			t.Fatal(err)
		}
		list, _ := r.svc.Polls(r.ctx, r.m(), kai)
		id, _ := parseID(list[0].ID)
		for _, v := range []struct {
			who  string
			p    *Participant
			want error
		}{{"Kai, joined again", again, nil}, {"Kai from before", kai, ErrVoted}, {"another tab", lea, nil}, {"no key", short, nil}, {"no key either", in("a1"), nil}} {
			if err := r.svc.Vote(r.ctx, r.m(), v.p, id, []int{0}); !errors.Is(err, v.want) {
				t.Errorf("%s: %v", v.who, err)
			}
		}
		for i := range maxOpenQuestions {
			if err := r.svc.Ask(r.ctx, r.m(), []*Participant{kai, again}[i%2], "And?"); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.svc.Ask(r.ctx, r.m(), again, "And?"); !errors.Is(err, ErrQuestionsLimit) {
			t.Errorf("one question more than a person may have open: %v", err)
		}
		questions := func(p *Participant) []Question {
			t.Helper()
			list, err := r.svc.Questions(r.ctx, r.m(), p)
			if err != nil {
				t.Fatal(err)
			}
			return list
		}
		if q := questions(again); !q[0].Mine || !q[1].Mine || questions(lea)[0].Mine {
			t.Errorf("whose questions they are: %+v", q)
		}
		if err := r.svc.Ask(r.ctx, r.m(), lea, "Mine?"); err != nil {
			t.Fatal(err)
		}
		its, _ := parseID(questions(lea)[maxOpenQuestions].ID)
		for _, p := range []*Participant{kai, again} {
			if err := r.svc.ActOnQuestion(r.ctx, r.m(), p, its, QuestionVote, ""); err != nil {
				t.Fatal(err)
			}
		}
		if q := questions(again)[0]; q.Votes != 1 || !q.Voted {
			t.Errorf("one person asks for it twice: %+v", q)
		}
		// Kept is a hash, and another one in the next session
		var kept string
		if err := db.QueryRow(r.ctx, `SELECT guest_key FROM meeting_participants WHERE id = ?`, kai.id).Scan(&kept); err != nil {
			t.Fatal(err)
		}
		next := *r.m()
		next.session++
		if kept != guestHash(r.m(), tab) || strings.Contains(kept, tab) || kept == guestHash(&next, tab) {
			t.Errorf("kept is %q", kept)
		}
	})
}

func TestAQuestionIsDeletedByWhoAskedOrWhoRunsTheMeeting(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, _ := newRoom(t, db, Input{})
		kai, lea := r.guest("Kai", nil).Participant, r.guest("Lea", nil).Participant
		for _, by := range []*Participant{kai, r.anna} {
			if err := r.svc.Ask(r.ctx, r.m(), kai, "When?"); err != nil {
				t.Fatal(err)
			}
			list, _ := r.svc.Questions(r.ctx, r.m(), lea)
			id, _ := parseID(list[0].ID)
			if err := r.svc.ActOnQuestion(r.ctx, r.m(), lea, id, QuestionDelete, ""); !errors.Is(err, ErrNotOrganiser) {
				t.Errorf("somebody else deletes it: %v", err)
			}
			if err := r.svc.ActOnQuestion(r.ctx, r.m(), by, id, QuestionDelete, ""); err != nil {
				t.Errorf("%s deletes it: %v", by.Name, err)
			}
			if list, _ = r.svc.Questions(r.ctx, r.m(), r.anna); len(list) != 0 {
				t.Errorf("left are %+v", list)
			}
		}
	})
}

// What people wrote goes with the chat's retention, counted from the end of
// the session, not from when they wrote it.
func TestWhatWasWrittenGoesWithTheChatsRetention(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, anna := newRoom(t, db, Input{})
		clock := r.svc.now()
		r.svc.now = func() time.Time { return clock }
		write := func() {
			t.Helper()
			if _, err := r.svc.PostMessage(r.ctx, r.m(), r.anna, "Hello"); err != nil {
				t.Fatal(err)
			}
			if err := r.svc.Ask(r.ctx, r.m(), r.anna, "When?"); err != nil {
				t.Fatal(err)
			}
			if err := r.svc.StartPoll(r.ctx, r.m(), r.anna, "", "Where to?", []string{"Berlin", "Oslo"}, false); err != nil {
				t.Fatal(err)
			}
		}
		keep := 10 * 24 * time.Hour
		sweep := func() string {
			t.Helper()
			house := housekeeping.NewAt(db, func() time.Time { return clock })
			for _, rule := range RetentionRules(func(context.Context) time.Duration { return keep }) {
				house.Add(rule)
			}
			if _, err := house.RunOnce(r.ctx); err != nil {
				t.Fatal(err)
			}
			var left []string
			for _, table := range talkTables {
				var n int
				if err := db.QueryRow(r.ctx, `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
					t.Fatal(err)
				}
				left = append(left, strconv.Itoa(n))
			}
			return strings.Join(left, " ")
		}
		write()
		clock = clock.Add(20 * 24 * time.Hour)
		if left := sweep(); left != "1 1 1" {
			t.Errorf("while the meeting goes on: %s", left)
		}
		if _, err := r.svc.ActOnMeeting(r.ctx, r.m(), actor(anna), "Anna", ActionEnd); err != nil {
			t.Fatal(err)
		}
		clock = clock.Add(9 * 24 * time.Hour)
		if left := sweep(); left != "1 1 1" {
			t.Errorf("nine days after its end: %s", left)
		}
		clock = clock.Add(2 * 24 * time.Hour)
		if left := sweep(); left != "0 0 0" {
			t.Errorf("eleven days after its end: %s", left)
		}
	})
}

// Only who is in the meeting opens its files, and where the chat is off nobody
// but who runs it sends one.
func TestWhoSendsAndOpensFiles(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, _ := newRoom(t, db, Input{Lobby: yes(), Rights: &Rights{Audio: true, Video: true}})
		waits := r.guest("Kai", nil).Participant
		msg, err := r.svc.SendFile(r.ctx, r.m(), r.anna, "", "plan.txt", []byte("the plan"))
		if err != nil {
			t.Fatal(err)
		}
		id, _ := parseID(msg.File.ID)
		if _, _, err := r.svc.OpenFile(r.ctx, r.m(), waits, id); !errors.Is(err, ErrNotAdmitted) {
			t.Errorf("from the lobby: %v", err)
		}
		kai, err := r.svc.ActOnParticipant(r.ctx, r.m(), ParticipantActor(r.anna, ""), r.anna.id, waits.id, ActionAdmit)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.svc.SendFile(r.ctx, r.m(), kai, "", "notes.txt", []byte("x")); !errors.Is(err, ErrChatOff) {
			t.Errorf("sent where the chat is off: %v", err)
		}
		_, data, err := r.svc.OpenFile(r.ctx, r.m(), kai, id)
		if err != nil {
			t.Fatal(err)
		}
		_ = data.Close()
	})
}

func parseID(id string) (int64, error) { return strconv.ParseInt(id, 10, 64) }
