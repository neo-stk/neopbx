//go:build calls

package calls_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// lampsOf sets the message lamps the way presence.Service.SetMessages
// does: the mailbox of the extension's number.
type lampsOf struct {
	pbx     *calls.PBX
	numbers map[int64]string
}

func (l lampsOf) SetMessages(ctx context.Context, ext int64, n, o int) error {
	return l.pbx.ARI().SetMailbox(ctx, presence.Mailbox(l.numbers[ext]), asterisk.MailboxState{New: n, Old: o})
}

type vmOffice struct {
	pbx   *calls.PBX
	svc   *voicemail.Service
	db    *store.DB
	media string
	bob   int64
}

// startVoicemail runs Alice (201) and Bob (202, whose phone shows the
// message lamp) with voicemail on a store: *4 leaves a message, *97 is
// the menu. The prompts have no sound pack here, so the callers hear only
// the recordings; the menu takes its keys all the same.
func startVoicemail(t *testing.T) *vmOffice {
	t.Helper()
	db := storetest.Migrated(t)
	ctx := context.Background()
	now := store.TimeValue(time.Now())
	for _, x := range []struct {
		id     int64
		number string
	}{{1, "201"}, {2, "202"}} {
		if _, err := db.Exec(ctx, `INSERT INTO extensions (id, number, department_id, name, created_at, updated_at) VALUES (?, ?, 1, ?, ?, ?)`,
			x.id, x.number, "Ext "+x.number, now, now); err != nil {
			t.Fatal(err)
		}
	}
	// A recording stops by itself after ten seconds, so the test waits for
	// that and not for a time.
	set := voicemail.DefaultSettings()
	set.MaxMessageSeconds = 10
	set.SilenceSeconds = 0
	must(t, db.InTx(ctx, func(tx *store.Tx) error { return voicemail.SaveSettings(ctx, tx, set, time.Now()) }))
	media := t.TempDir()
	svc, err := voicemail.New(voicemail.Options{DB: db, Secret: "a-call-test-secret-of-some-length", MediaDir: media,
		FetchTimeout: 20 * time.Second, Refresh: time.Second})
	must(t, err)
	must(t, svc.Refresh(ctx))
	o := &vmOffice{svc: svc, db: db, media: media, bob: 2}
	o.pbx = calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "1", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1"}}},
			{ID: "2", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1", Mailbox: true}}},
		},
		Destinations: func(*calls.PBX) *engine.Destinations {
			d := engine.NewDestinations(20 * time.Second)
			svc.Register(d)
			return d
		},
		DialCodes: func(*calls.PBX) *engine.DialCodes {
			codes := engine.NewDialCodes(engine.StaticDialCodes{{Code: "*97", Feature: voicemail.FeatureMenu}, {Code: "*4", Feature: voicemail.FeatureLeave}})
			svc.RegisterDialCodes(codes)
			return codes
		},
	})
	// The installers make Asterisk's recording folder, which Asterisk
	// does not make itself; the image alone has none.
	mk, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if out, code, err := o.pbx.Asterisk.Exec(mk, "mkdir", "-p", "/var/spool/asterisk/recording"); err != nil || code != 0 {
		t.Fatalf("make the recording folder: %d %s %v", code, out, err)
	}
	svc.Attach(o.pbx.ARI(), lampsOf{pbx: o.pbx, numbers: map[int64]string{1: "201", 2: "202"}}, nil)
	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = svc.Run(runCtx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return o
}

// messages lists Bob's messages, waiting until there are n.
func (o *vmOffice) waitMessages(t *testing.T, ctx context.Context, n int) []voicemail.Message {
	t.Helper()
	b, err := voicemail.BoxOfExtension(ctx, o.db, o.bob)
	must(t, err)
	for {
		list, _, err := voicemail.ListMessages(ctx, o.db, b.ID, voicemail.MessageFilter{}, 10, 0)
		must(t, err)
		if len(list) == n {
			return list
		}
		select {
		case <-ctx.Done():
			t.Fatalf("Bob's box has %d messages, want %d", len(list), n)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// share copies the voicemail folder into Asterisk's container under the
// same path, as the install's shared media volume does.
func (o *vmOffice) share(t *testing.T, ctx context.Context) {
	t.Helper()
	files := map[string][]byte{}
	root := filepath.Join(o.media, voicemail.Folder)
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("/tmp", p)
		files[rel] = data
		return nil
	})
	must(t, err)
	if !strings.HasPrefix(o.media, "/tmp/") {
		t.Fatalf("the media folder %s is not below /tmp", o.media)
	}
	must(t, o.pbx.Asterisk.Put(ctx, sandbox.Upload{Dir: "/tmp", Files: files}))
}

func lampIs(on bool, n, old int) func(phonefarm.Notification) bool {
	return func(x phonefarm.Notification) bool {
		w, nn, oo, ok := x.MessagesWaiting()
		return ok && w == on && nn == n && oo == old
	}
}

// TestACallerLeavesAToneAndTheOwnerHearsItInTheMenu: Alice leaves a
// message with her tone in Bob's box, the lamp of Bob's phone goes on,
// Bob dials the menu, presses 1 and hears Alice's tone from the
// recording, the message counts as heard and the lamp goes off; 7 deletes
// it.
func TestACallerLeavesAToneAndTheOwnerHearsItInTheMenu(t *testing.T) {
	t.Parallel()
	o := startVoicemail(t)
	pbx := o.pbx
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")

	out, err := a1.Dial(ctx, "*4202")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	// Alice speaks (her phone sends its tone) until the recording reaches
	// its maximum length, then hangs up while she may choose what to do.
	if _, err := pbx.WaitEvent(ctx, func(ev asterisk.Event) bool { _, ok := ev.(asterisk.RecordingFinished); return ok }); err != nil {
		t.Fatalf("the recording did not finish: %v", err)
	}
	must(t, out.Hangup(ctx))

	msgs := o.waitMessages(t, ctx, 1)
	m := msgs[0]
	// Asterisk stops the recording only to the whole second, up to a
	// second past the limit; the message keeps the limit's 10 seconds (#573).
	if m.CallerNumber != "201" || m.DurationMS < 9000 || m.DurationMS > 10000 || m.Heard {
		t.Fatalf("the message %+v", m)
	}
	if _, err := b1.WaitNotification(ctx, lampIs(true, 1, 0)); err != nil {
		t.Fatalf("the lamp did not go on: %v", err)
	}
	o.share(t, ctx)

	in, err := b1.Dial(ctx, "*97")
	must(t, err)
	must(t, in.WaitAnswered(ctx))
	must(t, in.SendDTMF(ctx, "1"))
	if err := in.Hears(ctx, a1.Tone()); err != nil {
		t.Fatalf("Bob does not hear Alice's message: %v", err)
	}
	if _, err := b1.WaitNotification(ctx, lampIs(false, 0, 1)); err != nil {
		t.Fatalf("the lamp did not go off after listening: %v", err)
	}
	// 7 deletes it; the lamp knows no message at all then.
	must(t, in.SendDTMF(ctx, "7"))
	o.waitMessages(t, ctx, 0)
	if _, err := b1.WaitNotification(ctx, lampIs(false, 0, 0)); err != nil {
		t.Fatalf("the lamp still counts the deleted message: %v", err)
	}
	must(t, in.Hangup(ctx))
	o.svc.Wait()
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Outcome != voicemail.OutcomeVoicemail {
		t.Errorf("the caller's call ended with %s", rec.Outcome)
	}
	pbx.AssertIdle(ctx)
}

// TestAMessageLeftWhileTheDriveIsAwayStaysNewUntilItPlays: Alice leaves a
// message while the drive with the messages is away. The lamp of Bob's phone
// goes on and the menu takes him to the message, which Asterisk cannot play
// yet: it stays new and the call goes on. Once the drive is back and the
// message is on it, he hears it and the lamp goes off (#2888).
func TestAMessageLeftWhileTheDriveIsAwayStaysNewUntilItPlays(t *testing.T) {
	t.Parallel()
	o := startVoicemail(t)
	pbx := o.pbx
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	drive := filepath.Join(o.media, voicemail.MessagesFolder)
	must(t, os.MkdirAll(drive, 0o750))
	if _, err := o.svc.Housekeeping(ctx, nil); err != nil { // marks the folder
		t.Fatal(err)
	}
	must(t, os.Rename(drive, drive+"-off"))
	must(t, os.Mkdir(drive, 0o750))
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")

	out, err := a1.Dial(ctx, "*4202")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	if _, err := pbx.WaitEvent(ctx, func(ev asterisk.Event) bool { _, ok := ev.(asterisk.RecordingFinished); return ok }); err != nil {
		t.Fatalf("the recording did not finish: %v", err)
	}
	must(t, out.Hangup(ctx))
	o.waitMessages(t, ctx, 1)
	if n, _, err := o.svc.Waiting(ctx); n != 1 || err != nil {
		t.Fatalf("%d messages wait for the drive, %v", n, err)
	}
	if _, err := b1.WaitNotification(ctx, lampIs(true, 1, 0)); err != nil {
		t.Fatalf("the lamp did not go on: %v", err)
	}

	in, err := b1.Dial(ctx, "*97")
	must(t, err)
	must(t, in.WaitAnswered(ctx))
	must(t, in.SendDTMF(ctx, "1"))
	time.Sleep(3 * time.Second) // long enough for the menu to mark it, were it to
	if m := o.waitMessages(t, ctx, 1)[0]; m.Heard {
		t.Error("a message nobody could hear counts as heard")
	}

	must(t, os.Remove(drive))
	must(t, os.Rename(drive+"-off", drive))
	for { // the server looks once a minute
		n, why, err := o.svc.Waiting(ctx)
		must(t, err)
		if n == 0 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("the message did not move to its drive: %s", why)
		case <-time.After(200 * time.Millisecond):
		}
	}
	must(t, in.Hangup(ctx))
	o.share(t, ctx)
	in, err = b1.Dial(ctx, "*97")
	must(t, err)
	must(t, in.WaitAnswered(ctx))
	must(t, in.SendDTMF(ctx, "1"))
	if err := in.Hears(ctx, a1.Tone()); err != nil {
		t.Fatalf("Bob does not hear the message once the drive is back: %v", err)
	}
	if _, err := b1.WaitNotification(ctx, lampIs(false, 0, 1)); err != nil {
		t.Fatalf("the lamp did not go off after listening: %v", err)
	}
	must(t, in.Hangup(ctx))
	pbx.AssertIdle(ctx)
}
