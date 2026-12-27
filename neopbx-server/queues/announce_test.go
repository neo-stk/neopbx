package queues

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// heard records the prompts played and plays them as tones.
type heard struct {
	mu   sync.Mutex
	list []string
}

func (r *heard) Play(c *engine.Call, leg *engine.Leg, lang string, prompts ...Prompt) (asterisk.PlaybackID, error) {
	r.mu.Lock()
	for _, p := range prompts {
		s := p.ID
		for k, v := range p.Vars {
			s += fmt.Sprintf(" %s=%d", k, v)
		}
		if p.Key != "" {
			s += " key=" + p.Key
		}
		r.list = append(r.list, s)
	}
	r.mu.Unlock()
	return DefaultTones.Play(c, leg, lang, prompts...)
}

func (r *heard) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.list
	r.list = nil
	return out
}

func TestTonesPlayOneToneEachWithoutCommas(t *testing.T) {
	media := DefaultTones.Media(Prompt{ID: PromptPosition}, Prompt{ID: "unknown"})
	if want := []string{"tone:!1200/1000", "tone:!1000/1000"}; !slices.Equal(media, want) {
		t.Fatalf("media %v, want %v", media, want)
	}
	for _, m := range media {
		if strings.Contains(m, ",") {
			t.Fatalf("%s has a comma, which ARI cannot take", m)
		}
	}
}

func TestPositionIsAnnouncedAtTheInterval(t *testing.T) {
	h := newHarness(t)
	rec := &heard{}
	h.m.opts.Announcer = rec
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(3)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) { q.PositionEvery = 30 * time.Second }))
	ag[0].SetOnline(false)
	for _, p := range k {
		p.Dial("801")
	}
	h.advance(29 * time.Second)
	if got := rec.take(); len(got) != 0 {
		t.Fatalf("announced %v before the interval", got)
	}
	h.advance(time.Second)
	got := rec.take()
	slices.Sort(got)
	if want := []string{"queue.position position=2", "queue.position position=3", "queue.position_next"}; !slices.Equal(got, want) {
		t.Fatalf("announced %v, want %v", got, want)
	}
	if !h.ast.Did("play c1-") {
		t.Fatal("nothing played to the first caller")
	}
	k[0].HangUp()
	h.advance(30 * time.Second)
	got = rec.take()
	slices.Sort(got)
	if want := []string{"queue.position position=2", "queue.position_next"}; !slices.Equal(got, want) {
		t.Fatalf("after the first left: %v, want %v", got, want)
	}
	for _, p := range k {
		p.HangUp()
	}
	h.assertClean()
}

func TestTheExpectedWaitIsAnnouncedOnceTheQueueKnowsItsCalls(t *testing.T) {
	h := newHarness(t)
	rec := &heard{}
	h.m.opts.Announcer = rec
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(4)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) {
		q.PositionEvery, q.AnnounceWait, q.WrapUp = 20*time.Second, true, 10*time.Second
	}))
	// One answered call of 95 s teaches the queue: handling 95 + 10 s.
	k[0].Dial("801")
	h.settle()
	ag[0].Answer()
	h.advance(95 * time.Second)
	k[0].HangUp()
	h.settle()
	rec.take()
	ag[0].SetOnline(false)
	k[1].Dial("801")
	k[2].Dial("801")
	k[3].Dial("801")
	h.advance(20 * time.Second)
	got := rec.take()
	slices.Sort(got)
	// Callers 1, 2, 3 with one agent: 105 s, 210 s, 315 s, rounded up to
	// ten seconds and said in whole minutes rounded up.
	want := []string{
		"queue.position position=2", "queue.position position=3", "queue.position_next",
		"queue.wait_minutes minutes=2", "queue.wait_minutes minutes=4", "queue.wait_minutes minutes=6",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("announced %v, want %v", got, want)
	}
	for _, p := range k {
		p.HangUp()
	}
	h.assertClean()
}

func TestEstimatedWait(t *testing.T) {
	m := New(Options{})
	q := &queueState{cfg: Queue{WrapUp: 5 * time.Second}}
	if _, ok := m.estimatedWait(q, 1); ok {
		t.Fatal("an estimate without answered calls")
	}
	// Three answered, one of them still talks: its time is not known yet
	q.stats.Answered, q.stats.Talked, q.stats.TalkMS = 3, 2, 2*62_000
	for _, mb := range []string{"a", "b"} {
		q.members = append(q.members, &member{ext: mb, loggedIn: true})
		m.agents[mb] = &agentState{ext: mb}
	}
	for _, tc := range []struct {
		pos  int
		want time.Duration
	}{{1, 70 * time.Second}, {2, 70 * time.Second}, {3, 140 * time.Second}, {200, 30 * time.Minute}} {
		got, _ := m.estimatedWait(q, tc.pos)
		if got != tc.want {
			t.Errorf("position %d: %s, want %s", tc.pos, got, tc.want)
		}
	}
}

func TestComfortPromptsPlayInOrder(t *testing.T) {
	h := newHarness(t)
	rec := &heard{}
	h.m.opts.Announcer = rec
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) {
		q.Comfort, q.ComfortEvery = []string{"queue.still_busy", "queue.thanks_for_waiting"}, 15*time.Second
	}))
	ag[0].SetOnline(false)
	k[0].Dial("801")
	h.advance(45 * time.Second)
	if got, want := rec.take(), []string{"queue.still_busy", "queue.thanks_for_waiting", "queue.still_busy"}; !slices.Equal(got, want) {
		t.Fatalf("played %v, want %v", got, want)
	}
	k[0].HangUp()
	h.assertClean()
}

func TestAnIntroThatMustBeHeardHoldsBackTheOffers(t *testing.T) {
	for _, full := range []bool{true, false} {
		t.Run(fmt.Sprint(full), func(t *testing.T) {
			h := newHarness(t)
			h.agents(1, fake.Behaviour{})
			k := h.callers(1)
			h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) { q.Intro, q.IntroFull = "queue.welcome", full }))
			k[0].Dial("801")
			h.settle()
			if got := len(h.ringing()) > 0; got == full {
				t.Fatalf("agent rings during the intro: %v", got)
			}
			// The fake plays each prompt for two seconds.
			h.advance(2 * time.Second)
			if len(h.ringing()) == 0 {
				t.Fatal("the agent does not ring after the intro")
			}
			k[0].HangUp()
			h.assertClean()
		})
	}
}

func TestCallerBooksACallbackAndKeepsTheirPlace(t *testing.T) {
	h := newHarness(t)
	rec := &heard{}
	h.m.opts.Announcer = rec
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(2)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) {
		q.Callback, q.CallbackAfter, q.CallbackKey = CallbackOffer, 30*time.Second, "2"
	}))
	ag[0].SetOnline(false)
	k[0].Dial("801")
	h.advance(10 * time.Second)
	k[1].Dial("801")
	// Pressing the key before the offer does nothing.
	k[0].SendDTMF("2")
	h.advance(20 * time.Second)
	if got := rec.take(); !slices.Equal(got, []string{"queue.callback_offer key=2"}) {
		t.Fatalf("played %v", got)
	}
	h.advance(2 * time.Second)
	k[0].SendDTMF("2")
	h.settle()
	if got := rec.take(); !slices.Equal(got, []string{"queue.callback_registered"}) {
		t.Fatalf("played %v", got)
	}
	h.advance(2 * time.Second)
	if k[0].Calls() != 0 {
		t.Fatal("the caller still has the call after booking")
	}
	l := h.live("q1")
	if l.Waiting != 2 || !l.Callers[0].Callback || l.Callers[0].Number != "3001" || l.Counters.CallbacksBooked != 1 {
		t.Fatalf("live %+v %+v", l.Callers, l.Counters)
	}
	// The agent comes back: the callback is first. The engine rings the
	// agent, then calls the caller.
	ag[0].SetOnline(true)
	h.advance(3 * time.Second)
	if !ag[0].Ringing() {
		t.Fatal("the agent does not ring for the callback")
	}
	if k[1].Hears() != "moh" {
		t.Fatal("the second caller should still wait")
	}
	ag[0].Answer()
	h.settle()
	if !k[0].Ringing() {
		t.Fatal("the caller is not called back")
	}
	k[0].Answer()
	h.settle()
	if !k[0].TalksTo(ag[0]) {
		t.Fatal("agent and caller do not talk")
	}
	k[0].HangUp()
	h.settle()
	c := h.counters("q1")
	if c.CallbacksAnswered != 1 || c.Answered != 1 || c.Abandoned != 0 {
		t.Fatalf("counters %+v", c)
	}
	first := h.rec("c1")
	last := first.Segments[len(first.Segments)-1]
	if last.Kind != SegmentWait || last.Result != "callback" {
		t.Fatalf("waiting segment %+v", last)
	}
	// The second caller is next.
	ag[0].Answer()
	h.settle()
	if !k[1].TalksTo(ag[0]) {
		t.Fatal("the second caller does not get the agent")
	}
	k[1].HangUp()
	h.assertClean()
	// The callback call is in the journal with its segment.
	found := false
	for _, r := range h.journal.All() {
		for _, s := range r.Segments {
			if s.Kind == SegmentCallback && s.Target.ID == "q1" && s.ExtensionID == "a1" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("no callback segment in the journal")
	}
}

func TestACallbackTheAgentMissesGoesToTheNextAgent(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(2, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 2, func(q *Queue) {
		q.Callback, q.CallbackAfter, q.CallbackKey = CallbackOffer, 5*time.Second, "1"
	}))
	ag[0].SetOnline(false)
	ag[1].SetOnline(false)
	k[0].Dial("801")
	h.advance(7 * time.Second)
	k[0].SendDTMF("1")
	h.advance(3 * time.Second)
	ag[0].SetOnline(true)
	ag[1].SetOnline(true)
	h.advance(3 * time.Second)
	if got := h.ringing(); !slices.Equal(got, []string{"a1"}) {
		t.Fatalf("rings %v", got)
	}
	ag[0].HangUp()
	h.settle()
	if got := h.ringing(); !slices.Equal(got, []string{"a2"}) {
		t.Fatalf("after a1 declined rings %v, want a2", got)
	}
	ag[1].Answer()
	h.settle()
	k[0].Answer()
	h.settle()
	if !k[0].TalksTo(ag[1]) {
		t.Fatal("no talk")
	}
	k[0].HangUp()
	h.assertClean()
	if c := h.counters("q1"); c.CallbacksAnswered != 1 || c.Missed != 1 {
		t.Fatalf("counters %+v", c)
	}
}

func TestACallbackTheCallerDoesNotAnswerFails(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 1, func(q *Queue) {
		q.MaxWait, q.CallbackOnTimeout = 20*time.Second, true
	}))
	ag[0].SetOnline(false)
	k[0].Dial("801")
	h.advance(25 * time.Second)
	if k[0].Calls() != 0 {
		t.Fatal("the caller still has the call after the maximum wait")
	}
	if l := h.live("q1"); l.Waiting != 1 || !l.Callers[0].Callback || l.Counters.TimedOut != 1 {
		t.Fatalf("live %+v", l.LiveSummary)
	}
	ag[0].SetOnline(true)
	h.advance(3 * time.Second)
	ag[0].Answer()
	h.settle()
	k[0].HangUp() // declines the callback
	h.settle()
	// The agent's own phone answered the callback: no menu, flow or queue
	// answered them, so the callback fails at once without a prompt
	// (#1484)
	if c := h.counters("q1"); c.CallbacksFailed != 1 || c.CallbacksAnswered != 0 {
		t.Fatalf("counters %+v", c)
	}
	h.assertClean()
}

func TestCallersWithoutANumberAreNotOfferedACallback(t *testing.T) {
	h := newHarness(t)
	rec := &heard{}
	h.m.opts.Announcer = rec
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	h.dir.AddExtension(engine.Extension{ID: "anon"})
	h.dir.AddDevice(engine.Device{ID: "danon", ExtensionID: "anon"})
	anon := h.ast.AddPhone(engine.EndpointPrefix+"danon", asterisk.Party{}, fake.Behaviour{})
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) {
		q.Callback, q.CallbackAfter, q.CallbackKey = CallbackOffer, 5*time.Second, "2"
	}))
	ag[0].SetOnline(false)
	anon.Dial("801")
	k[0].Dial("801")
	h.advance(6 * time.Second)
	if got := rec.take(); !slices.Equal(got, []string{"queue.callback_offer key=2"}) {
		t.Fatalf("played %v, want one offer to the caller with a number", got)
	}
	anon.HangUp()
	k[0].HangUp()
	h.assertClean()
}

func TestFeatureCodesLogAgentsInAndOut(t *testing.T) {
	h := newHarness(t)
	rec := &heard{}
	h.m.opts.Announcer = rec
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	q1 := h.queue("q1", "801", RingAll, 1)
	q2 := h.queue("q2", "802", RingAll, 1)
	h.load(q1, q2)

	ag[0].Dial("*63")
	h.advance(3 * time.Second)
	if got := rec.take(); !slices.Equal(got, []string{"queue.agent_logged_out"}) {
		t.Fatalf("played %v", got)
	}
	for _, id := range []string{"q1", "q2"} {
		if s := h.live(id).Members[0].State; s != AgentLoggedOut {
			t.Fatalf("%s: a1 is %s", id, s)
		}
	}
	k[0].Dial("801")
	h.settle()
	if ag[0].Ringing() {
		t.Fatal("a logged out agent rings")
	}
	ag[0].Dial("*62802")
	h.advance(3 * time.Second)
	if h.live("q1").Members[0].State != AgentLoggedOut || h.live("q2").Members[0].State != AgentAvailable {
		t.Fatal("*62802 did not log into 802 alone")
	}
	ag[0].Dial("*62")
	h.advance(3 * time.Second)
	if !ag[0].Ringing() {
		t.Fatal("the agent does not get the waiting caller after logging in")
	}
	h.mu.Lock()
	var got []string
	for _, c := range h.changes {
		got = append(got, fmt.Sprintf("%s %s %v %s", c.QueueID, c.ExtensionID, *c.LoggedIn, c.Reason))
	}
	h.mu.Unlock()
	slices.Sort(got)
	want := []string{
		"q1 a1 false feature_code", "q1 a1 true feature_code",
		"q2 a1 false feature_code", "q2 a1 true feature_code",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("persisted %v, want %v", got, want)
	}
	k[0].HangUp()
	h.assertClean()
}

// A call flow's agent login logs an agent in to or out of a queue by the
// queue's id, or of all its queues, and says whether the extension is an
// agent there (#544).
func TestACallFlowLogsAnAgentInByTheQueuesID(t *testing.T) {
	h := newHarness(t)
	h.agents(1, fake.Behaviour{})
	q1 := h.queue("q1", "801", RingAll, 1)
	q2 := h.queue("q2", "802", RingAll, 1)
	h.load(q1, q2)
	login := func(ext, queue string, in bool) bool {
		t.Helper()
		var ok bool
		if err := h.eng.Exec(t.Context(), func() { ok = h.m.AgentLogin(ext, queue, in, "f1", "c9") }); err != nil {
			t.Fatal(err)
		}
		h.settle()
		return ok
	}
	if !login("a1", "", false) || h.live("q1").Members[0].State != AgentLoggedOut || h.live("q2").Members[0].State != AgentLoggedOut {
		t.Fatal("the agent was not logged out of all queues")
	}
	if !login("a1", "q2", true) || h.live("q1").Members[0].State != AgentLoggedOut || h.live("q2").Members[0].State != AgentAvailable {
		t.Fatal("the agent was not logged in to q2 alone")
	}
	if login("nobody", "q1", true) {
		t.Fatal("someone who is no agent was logged in")
	}
	if login("a1", "q9", true) {
		t.Fatal("a queue that does not exist answered")
	}
	h.mu.Lock()
	var got []string
	for _, c := range h.changes {
		got = append(got, fmt.Sprintf("%s %s %v %s %s %s", c.QueueID, c.ExtensionID, *c.LoggedIn, c.Reason, c.FlowID, c.CallID))
	}
	h.mu.Unlock()
	slices.Sort(got)
	want := []string{"q1 a1 false call_flow f1 c9", "q2 a1 false call_flow f1 c9", "q2 a1 true call_flow f1 c9"}
	if !slices.Equal(got, want) {
		t.Fatalf("persisted %v, want %v", got, want)
	}
	h.assertClean()
}

func TestAFeatureCodeFromSomeoneWhoIsNoAgentIsRefused(t *testing.T) {
	h := newHarness(t)
	h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 1))
	k[0].Dial("*62")
	h.settle()
	if r := h.rec("c1"); r.Outcome != engine.OutcomeUnknownNumber {
		t.Fatalf("outcome %s", r.Outcome)
	}
	h.assertClean()
}

// A login by code to a queue closed by its office hours does not take,
// and the agent hears why (#308); a logout still works.
func TestALoginCodeWhileTheQueueIsClosedSaysSo(t *testing.T) {
	h := newHarness(t)
	rec := &heard{}
	h.m.opts.Announcer = rec
	ag := h.agents(1, fake.Behaviour{})
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) { q.Agents[0].LoggedIn = false; q.Closed = true }))

	ag[0].Dial("*62")
	h.advance(3 * time.Second)
	if got := rec.take(); !slices.Equal(got, []string{PromptHoursClosed}) {
		t.Fatalf("played %v, want %s", got, PromptHoursClosed)
	}
	if s := h.live("q1").Members[0].State; s != AgentLoggedOut {
		t.Fatalf("a1 is %s in a closed queue", s)
	}
	h.assertClean()
}
