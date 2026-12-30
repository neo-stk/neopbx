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

func parseID(id string) (int64, error) { return strconv.ParseInt(id, 10, 64) }
