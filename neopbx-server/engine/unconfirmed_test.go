package engine

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// recordOrGoOn records the caller; when that fails the call goes on without, as
// a call flow's step does.
type recordOrGoOn struct {
	recordUntilHash
	err     error
	discard bool
}

func (r *recordOrGoOn) Enter(c *Call) {
	c.Answer()
	r.err = c.StartRecording(c.Caller(), asterisk.RecordRequest{Name: r.name, Format: "wav"})
}

func (r *recordOrGoOn) Leave(c *Call) {
	if r.discard {
		c.DiscardRecording(r.name)
	}
}

// What an application records (a voicemail message, a step of a call flow, a
// greeting) and Asterisk does not confirm is stopped and removed whenever it
// begins, also by the next server (#2963).
func TestWhatAnApplicationGaveUpIsNotRecorded(t *testing.T) {
	for _, x := range []struct {
		name          string
		restart, down bool
	}{{name: "the same server"}, {"the next server", true, false}, {"no server runs", true, true}} {
		t.Run(x.name, func(t *testing.T) {
			app := &recordOrGoOn{recordUntilHash: recordUntilHash{name: "neopbx-vm-c1-1"}}
			h := newHarness(t, func(cfg *Config) { cfg.Route = func(*Call, Destination) Application { return app } })
			a1 := h.device(h.user("alice", "201", "Alice"), "a1", fake.Behaviour{})
			h.dir.AddExtension(Extension{ID: "step", Number: "*97"})
			h.ast.LateRecordings(1)
			a1.Dial("*97")
			h.advance(time.Second)
			if app.err == nil {
				t.Fatal("the application was not told")
			}
			begin := func() {
				if n := h.ast.BeginLate(); n != 1 {
					t.Fatalf("%d recordings began", n)
				}
			}
			if x.restart {
				h.stopEngine()
				if x.down {
					begin()
				}
				h.startEngine()
				h.ast.Disconnect()
				h.ast.Reconnect()
				h.settle()
			}
			if !x.down {
				begin()
			}
			h.settle()
			if left, err := h.ast.StoredRecordings(t.Context()); err != nil || len(left) != 0 {
				t.Errorf("Asterisk has %v %v", left, err)
			}
			a1.HangUp()
			h.advance(10 * time.Second)
			if left := h.ast.Globals(askedPrefix); len(left) != 0 {
				t.Errorf("Asterisk keeps %v", left)
			}
			h.assertClean()
		})
	}
}

// A name whose last recording may still begin is not recorded again under it: it
// would be taken for the old one.
func TestANameThatWasGivenUpIsNotUsedAgain(t *testing.T) {
	app := &recordOrGoOn{recordUntilHash: recordUntilHash{name: "room-01"}}
	h := newHarness(t, func(cfg *Config) { cfg.Route = func(*Call, Destination) Application { return app } })
	a1 := h.device(h.user("alice", "201", "Alice"), "a1", fake.Behaviour{})
	b1 := h.device(h.user("bob", "202", "Bob"), "b1", fake.Behaviour{})
	h.dir.AddExtension(Extension{ID: "step", Number: "*97"})
	h.ast.LateRecordings(1)
	a1.Dial("*97")
	h.advance(time.Second)
	b1.Dial("*97")
	h.advance(time.Second)
	if app.err == nil {
		t.Error("it was recorded under the name of the one that was given up")
	}
	a1.HangUp()
	b1.HangUp()
	h.advance(10 * time.Second)
	h.assertClean()
}

// A channel the engine asked for comes after its call is over. It is hung up and
// is no call in the journal (#2964).
func TestAChannelThatComesAfterItsCallIsNoCall(t *testing.T) {
	h := newHarness(t)
	h.device(h.user("bob", "202", "Bob"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	if _, err := h.ast.Originate(t.Context(), asterisk.OriginateRequest{ID: "c9-1", Endpoint: "PJSIP/" + EndpointPrefix + "b1", AppArgs: []string{"leg", "c9"}, Timeout: time.Minute}); err != nil {
		t.Fatal(err)
	}
	h.advance(5 * time.Second)
	if all := h.journal.All(); len(all) != 0 {
		t.Errorf("the journal has %+v", all)
	}
	h.assertClean()
}
