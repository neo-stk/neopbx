package meetings

import (
	"testing"
	"time"
)

// Whoever waits is told to the organiser until somebody who runs the meeting
// is in it, and a guest who comes and goes does not push each time.
func TestTheOrganiserHearsWhoWaitsWhileNobodyRunsTheMeeting(t *testing.T) {
	w := newWorld(t)
	dept := w.department("Sales")
	anna := w.person("anna", dept, "user")
	other := w.person("ben", dept, "user")
	type told struct {
		account int64
		waiting int
		push    bool
	}
	var last told
	w.svc.SetKnocked(func(account int64, k Knock, push bool) { last = told{account, len(k.Waiting), push} })
	want := func(what string, wait int, push bool) {
		t.Helper()
		if last != (told{anna.AccountID, wait, push}) {
			t.Fatalf("%s: %+v", what, last)
		}
		last = told{}
	}
	listed := func(what string, v Viewer, n int) {
		t.Helper()
		list, err := w.svc.Knocks(w.ctx, v)
		if err != nil {
			t.Fatal(err)
		}
		got := 0
		for _, k := range list {
			got += len(k.Waiting)
		}
		if got != n {
			t.Fatalf("%s: %d listed", what, got)
		}
	}
	join := func(name string, v *Viewer) *Joined {
		t.Helper()
		j, err := w.join(roomOf(w, anna), name, v, "")
		if err != nil {
			t.Fatal(err)
		}
		return j
	}

	mira := join("Mira", nil)
	want("Mira knocks", 1, true)
	listed("the organiser", anna, 1)
	listed("somebody else", other, 0)

	if err := w.svc.Leave(w.ctx, roomOf(w, anna), mira.Participant, ""); err != nil {
		t.Fatal(err)
	}
	want("Mira gives up", 0, false)
	join("Mira", nil)
	want("Mira knocks again at once", 1, false)
	w.now = w.now.Add(knockPushEvery)
	lea := join("Lea", nil)
	want("Lea a minute later", 2, true)

	// A browser that says nothing more is gone; one that asks is still there
	w.now = w.now.Add(knockerSilent)
	if err := w.svc.Me(w.ctx, roomOf(w, anna), lea.Participant); err != nil {
		t.Fatal(err)
	}
	listed("after Mira's browser broke off", anna, 1)

	organiser := join("Anna", &anna)
	want("the organiser comes in", 0, false)
	join("Ben", nil)
	want("Ben, with the organiser there", 0, false)
	listed("with the organiser there", anna, 0)

	// An organiser who never reached the room, or whose browser broke off
	// there, runs nothing
	w.now = w.now.Add(organiserComing + time.Second)
	if err := w.svc.Me(w.ctx, roomOf(w, anna), lea.Participant); err != nil {
		t.Fatal(err)
	}
	listed("the organiser is not in the room", anna, 2)
	if err := setInRoom(w.ctx, w.db, roomOf(w, anna).id, organiser.Participant.id, true); err != nil {
		t.Fatal(err)
	}
	listed("the organiser is in the room", anna, 0)
	if err := w.svc.Leave(w.ctx, roomOf(w, anna), organiser.Participant, ""); err != nil {
		t.Fatal(err)
	}
	want("the organiser leaves", 2, false)
	if _, err := w.svc.ActOnParticipant(w.ctx, roomOf(w, anna), actor(anna), 0, lea.Participant.id, ActionAdmit); err != nil {
		t.Fatal(err)
	}
	want("Lea is let in from the notice", 1, false)
}

// roomOf is a person's own room as it is now.
func roomOf(w *world, v Viewer) *Meeting {
	w.t.Helper()
	room, _, err := w.svc.EnsurePersonal(w.ctx, v, actor(v))
	if err != nil {
		w.t.Fatal(err)
	}
	return room
}
