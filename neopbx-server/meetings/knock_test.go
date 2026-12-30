package meetings

import (
	"errors"
	"fmt"
	"slices"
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
	w.svc.SetKnocked(func(account int64, k Knock, push bool) { last = told{account, k.Count, push} })
	w.svc.later = func(_ time.Duration, fn func()) { fn() }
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
	want("Mira gives up", 0, true)
	mira = join("Mira", nil)
	want("Mira knocks again at once", 1, false)
	w.svc.lookAtKnocks(w.ctx)
	if last != (told{}) {
		t.Fatalf("pushed twice in a minute: %+v", last)
	}
	w.now = w.now.Add(knockPushEvery)
	w.svc.lookAtKnocks(w.ctx)
	want("the push that was held back", 1, true)
	w.svc.lookAtKnocks(w.ctx)
	if last != (told{}) {
		t.Fatalf("pushed again for the same wait: %+v", last)
	}
	w.now = w.now.Add(knockPushEvery)
	if err := w.svc.Me(w.ctx, roomOf(w, anna), mira.Participant); err != nil {
		t.Fatal(err)
	}
	lea := join("Lea", nil)
	want("Lea a minute later", 2, true)

	// A browser that says nothing more is gone; one that asks is still there
	w.now = w.now.Add(knockerSilent)
	if err := w.svc.Me(w.ctx, roomOf(w, anna), lea.Participant); err != nil {
		t.Fatal(err)
	}
	listed("after Mira's browser broke off", anna, 1)
	w.svc.lookAtKnocks(w.ctx)
	if last != (told{}) {
		t.Fatalf("Lea still waits: %+v", last)
	}

	organiser := join("Anna", &anna)
	want("the organiser comes in", 0, true)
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

// The phones take the notice back also when the only browser in the lobby
// broke off without a word, and when the meeting is deleted.
func TestTheOrganisersPhonesHearThatNobodyWaitsAnyMore(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	var pushed []int
	w.svc.SetKnocked(func(_ int64, k Knock, push bool) {
		if push {
			pushed = append(pushed, len(k.Waiting))
		}
	})
	if _, err := w.join(roomOf(w, anna), "Mira", nil, ""); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(knockerSilent)
	w.svc.lookAtKnocks(w.ctx)
	w.svc.lookAtKnocks(w.ctx)
	if !slices.Equal(pushed, []int{1, 0}) {
		t.Fatalf("a browser that broke off: %v", pushed)
	}

	pushed = nil
	m := w.instant(anna, Input{Lobby: yes()})
	if _, err := w.join(m, "Lea", nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Delete(w.ctx, anna, actor(anna), m.id); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(pushed, []int{1, 0}) {
		t.Fatalf("a deleted meeting: %v", pushed)
	}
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

// What happens in a lobby within a second is told together, with the first who
// wait and how many they are.
func TestABusyLobbyIsToldOnceASecond(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	var told []Knock
	pushes := 0
	w.svc.SetKnocked(func(_ int64, k Knock, push bool) {
		told = append(told, k)
		if push {
			pushes++
		}
	})
	var later []func()
	w.svc.later = func(d time.Duration, fn func()) {
		if d <= 0 || d > knockTellEvery {
			t.Errorf("told after %v", d)
		}
		later = append(later, fn)
	}
	m := roomOf(w, anna)
	names := []string{}
	for i := range 8 {
		w.now = w.now.Add(50 * time.Millisecond)
		names = append(names, fmt.Sprintf("Guest %d", 9-i))
		if _, err := w.join(m, names[i], nil, ""); err != nil {
			t.Fatal(err)
		}
	}
	if len(told) != 1 || told[0].Count != 1 || len(later) != 1 {
		t.Fatalf("eight came at once: told %+v, %d waits", told, len(later))
	}
	w.now = w.now.Add(knockTellEvery)
	later[0]()
	first := []string{}
	for _, k := range told[1].Waiting {
		first = append(first, k.Name)
	}
	if len(told) != 2 || told[1].Count != 8 || !slices.Equal(first, names[:knockersNamed]) || pushes != 1 {
		t.Errorf("then: %+v, %d pushes", told[1:], pushes)
	}
	w.now = w.now.Add(knockTellEvery)
	if _, err := w.join(m, "Late", nil, ""); err != nil {
		t.Fatal(err)
	}
	if len(told) != 3 || told[2].Count != 9 || len(later) != 1 {
		t.Errorf("one more later: %+v, %d waits", told[2:], len(later))
	}
}

// A meeting has room for so many who wait; whoever broke off takes none.
func TestALobbyHasRoomForSoMany(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := roomOf(w, anna)
	for i := range maxWaiting {
		if _, err := w.join(m, fmt.Sprint("Guest ", i), nil, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.join(m, "Mira", nil, ""); !errors.Is(err, ErrLobbyFull) {
		t.Errorf("one more: %v", err)
	}
	if _, _, err := w.svc.JoinByPhone(w.ctx, m, "+493023125017"); !errors.Is(err, ErrLobbyFull) {
		t.Errorf("one more by phone: %v", err)
	}
	if _, err := w.join(m, "Anna", &anna, ""); err != nil {
		t.Errorf("the organiser: %v", err)
	}
	w.now = w.now.Add(knockerSilent)
	if _, err := w.join(m, "Mira", nil, ""); err != nil {
		t.Errorf("once the others broke off: %v", err)
	}
}

// Who waits is for whoever may let them in: an organiser who may not change
// the meeting any more reads nobody.
func TestWhoWaitsIsReadWithTheRightToLetThemIn(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	if _, err := w.join(roomOf(w, anna), "Mira", nil, ""); err != nil {
		t.Fatal(err)
	}
	if list, err := w.svc.Knocks(w.ctx, anna); err != nil || len(list) != 1 {
		t.Fatalf("%+v, %v", list, err)
	}
	narrow := anna
	narrow.Grants = nil
	if list, err := w.svc.Knocks(w.ctx, narrow); err != nil || len(list) != 0 {
		t.Errorf("without the right: %+v, %v", list, err)
	}
}

// Whoever waits is told of also when the store gave no answer the first time.
func TestAnUnreadLobbyIsToldInAMoment(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	var told []Knock
	w.svc.SetKnocked(func(_ int64, k Knock, _ bool) { told = append(told, k) })
	var later []func()
	w.svc.later = func(_ time.Duration, fn func()) { later = append(later, fn) }
	m := roomOf(w, anna)
	for _, name := range []string{"Mira", "Lea"} {
		if _, err := w.join(m, name, nil, ""); err != nil {
			t.Fatal(err)
		}
	}
	// The second one waits to be told, and the store answers nothing meanwhile
	if len(told) != 1 || len(later) != 1 {
		t.Fatalf("told %+v, %d waits", told, len(later))
	}
	if _, err := w.db.Exec(w.ctx, `ALTER TABLE meeting_participants RENAME TO away`); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(knockTellEvery)
	later[0]()
	if len(told) != 1 || len(later) != 2 {
		t.Fatalf("without the store: told %+v, %d waits", told[1:], len(later))
	}
	if _, err := w.db.Exec(w.ctx, `ALTER TABLE away RENAME TO meeting_participants`); err != nil {
		t.Fatal(err)
	}
	later[1]()
	if len(told) != 2 || told[1].Count != 2 || len(later) != 2 {
		t.Errorf("once it answers: told %+v, %d waits", told[1:], len(later))
	}
	// A meeting that is gone is nobody's news
	if _, err := w.join(m, "Ben", nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := w.db.Exec(w.ctx, `DELETE FROM meetings`); err != nil {
		t.Fatal(err)
	}
	n := len(later)
	later[n-1]()
	if len(later) != n {
		t.Error("a deleted meeting is tried again")
	}
}
