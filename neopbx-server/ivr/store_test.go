package ivr

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
)

func want(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("got %v, want %v", err, target)
	}
}

func TestTheStoreKeepsMenusInTheNumberSpace(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		dept, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		calls, err := calling.New(db, "test-only-server-secret-of-some-length")
		if err != nil {
			t.Fatal(err)
		}
		s := New(db)
		in := func(fn func(tx *store.Tx) error) error { return db.InTx(ctx, fn) }
		var bob int64
		if err := in(func(tx *store.Tx) error {
			bob, err = calls.CreateExtension(ctx, tx, calling.Extension{Number: "202", DepartmentID: dept, Name: "Bob", Enabled: true})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		toBob := &calling.Destination{Kind: calling.KindExtension, ID: idText(bob)}
		m := Menu{Number: "500", DepartmentID: dept, Name: "Main",
			Options: []Option{{Key: "9", Action: ActionEndCall}, {Key: "1", Action: ActionDestination, Destination: toBob, Prompt: "ivr.option_sales"}}}
		var id int64
		if err := in(func(tx *store.Tx) error { id, err = s.Create(ctx, tx, m); return err }); err != nil {
			t.Fatal(err)
		}
		// The number space names the menu's number by the menu.
		numbers, _, err := calling.ListNumbers(ctx, db, access.Scope{All: true}, calling.NumberFilter{}, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		named := false
		for _, n := range numbers {
			named = named || n.Number == "500" && n.Name == "Main"
		}
		if !named {
			t.Errorf("the number space does not name the menu's number: %+v", numbers)
		}
		// The number plan's search finds the menu by its name.
		byName, _, err := calling.ListNumbers(ctx, db, access.Scope{All: true}, calling.NumberFilter{Search: "mai"}, 100, 0)
		if err != nil || len(byName) != 1 || byName[0].Number != "500" {
			t.Errorf("a search for the menu's name: %+v %v", byName, err)
		}
		// The pickers of the trunk and number pages name it too.
		dests, _, err := calling.ListDestinations(ctx, db, access.Scope{All: true}, calling.DestinationQuery{Kinds: []string{string(Kind)}}, 100, 0)
		if err != nil || len(dests) != 1 || dests[0].Name == "" || dests[0].Number != "500" {
			t.Errorf("the destinations name the menu: %+v %v", dests, err)
		}
		if found, _, err := calling.ListDestinations(ctx, db, access.Scope{All: true}, calling.DestinationQuery{Search: "mai"}, 100, 0); err != nil || len(found) != 1 {
			t.Errorf("a search of the destinations for the menu's name: %+v %v", found, err)
		}
		got, err := Get(ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Options[0].Key != "1" || got.TimeoutSeconds != DefaultTimeoutSeconds || got.MaxInvalid != DefaultMaxInvalid ||
			len(got.Greetings) != 1 || got.Greetings[0].Prompt != "ivr.welcome" {
			t.Fatalf("read back %+v", got)
		}
		e, found, _ := calling.Lookup(ctx, db, "500")
		if !found || e.Kind != Kind || e.OwnerID != idText(id) {
			t.Fatalf("number space %+v %v", e, found)
		}
		// The number space refuses a second owner of 500 and an
		// extension cannot take it.
		want(t, in(func(tx *store.Tx) error {
			_, err := s.Create(ctx, tx, Menu{Number: "500", DepartmentID: dept, Name: "Twin"})
			return err
		}),
			calling.ErrNumberTaken)
		want(t, in(func(tx *store.Tx) error {
			_, err := calls.CreateExtension(ctx, tx, calling.Extension{Number: "500", DepartmentID: dept, Name: "X", Enabled: true})
			return err
		}), calling.ErrNumberTaken)
		// Options and settings are checked.
		for _, bad := range []struct {
			change func(*Menu)
			err    error
		}{
			{func(m *Menu) {
				m.Options = []Option{{Key: "1", Action: ActionEndCall}, {Key: "1", Action: ActionRepeat}}
			}, ErrOptionInvalid},
			{func(m *Menu) { m.Options = []Option{{Key: "A", Action: ActionEndCall}} }, ErrOptionInvalid},
			{func(m *Menu) { m.Options = []Option{{Key: "1", Action: ActionDestination}} }, ErrOptionInvalid},
			{func(m *Menu) { m.Options = []Option{{Key: "1", Action: ActionLanguage, Language: "deutsch"}} }, ErrOptionInvalid},
			{func(m *Menu) {
				m.Options = []Option{{Key: "1", Action: ActionDestination, Destination: &calling.Destination{Kind: Kind, ID: "999"}}}
			}, calling.ErrDestinationInvalid},
			{func(m *Menu) { m.TimeoutSeconds = 61 }, ErrSettingsInvalid},
			{func(m *Menu) { m.Greetings = []Greeting{{Prompt: "Hello there"}} }, ErrGreetingInvalid},
			{func(m *Menu) { m.LanguageRules = []LanguageRule{{CallerPattern: "+43*", Language: "x"}} }, ErrLanguageInvalid},
			{func(m *Menu) { m.ClosedDestination = toBob }, calling.ErrScheduleInvalid},
		} {
			x := got
			bad.change(&x)
			want(t, in(func(tx *store.Tx) error { return s.Update(ctx, tx, x) }), bad.err)
		}
		// A second menu whose timeout goes back to the first, while the
		// first's goes to the second, would send a silent caller round.
		var second int64
		if err := in(func(tx *store.Tx) error {
			second, err = s.Create(ctx, tx, Menu{Number: "501", DepartmentID: dept, Name: "Second",
				TimeoutDestination: &calling.Destination{Kind: Kind, ID: idText(id)}})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		x := got
		x.TimeoutDestination = &calling.Destination{Kind: Kind, ID: idText(second)}
		want(t, in(func(tx *store.Tx) error { return s.Update(ctx, tx, x) }), ErrLoop)
		// An option may go to the second menu: the caller pressed a key.
		x.TimeoutDestination = nil
		x.Options = append(x.Options, Option{Key: "2", Action: ActionDestination, Destination: &calling.Destination{Kind: Kind, ID: idText(second)}})
		x.Number = "510"
		if err := in(func(tx *store.Tx) error { return s.Update(ctx, tx, x) }); err != nil {
			t.Fatal(err)
		}
		if _, found, _ := calling.Lookup(ctx, db, "500"); found {
			t.Fatal("500 is still taken after the renumber")
		}
		// The engine reads from memory until the cache is emptied.
		if m, err := s.Menu(ctx, id); err != nil || m.Number != "510" {
			t.Fatalf("engine %+v %v", m, err)
		}
		// A recording marks its greeting.
		if err := in(func(tx *store.Tx) error { return s.SetRecording(ctx, tx, id, "de", true) }); err != nil {
			t.Fatal(err)
		}
		got, _ = Get(ctx, db, id)
		if len(got.Greetings) != 2 || !got.Greetings[1].HasRecording || got.Greetings[1].Language != "de" {
			t.Fatalf("greetings %+v", got.Greetings)
		}
		// A PATCH of the greetings keeps the recording of its language.
		got.Greetings = []Greeting{{Language: "de", Prompt: "ivr.welcome"}}
		if err := in(func(tx *store.Tx) error { return s.Update(ctx, tx, got) }); err != nil {
			t.Fatal(err)
		}
		if got, _ := Get(ctx, db, id); !got.Greetings[0].HasRecording {
			t.Fatal("the update dropped the recording")
		}
		// Office hours of the menu.
		var sched int64
		if err := in(func(tx *store.Tx) error {
			sched, err = calls.Schedules().Create(ctx, tx, schedules.Schedule{Name: "Office", DepartmentID: dept})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		got.ScheduleID, got.ClosedDestination = idText(sched), toBob
		if err := in(func(tx *store.Tx) error { return s.Update(ctx, tx, got) }); err != nil {
			t.Fatal(err)
		}
		if uses, _ := schedules.Uses(ctx, db, sched); len(uses) != 1 || uses[0].Kind != schedules.UseIVRMenu {
			t.Fatalf("uses %+v", uses)
		}
		// Deleting frees the number, and the key that went there goes.
		if err := in(func(tx *store.Tx) error { return s.Delete(ctx, tx, second) }); err != nil {
			t.Fatal(err)
		}
		if _, found, _ := calling.Lookup(ctx, db, "501"); found {
			t.Fatal("501 is still taken after the delete")
		}
		got, _ = Get(ctx, db, id)
		for _, o := range got.Options {
			if o.Destination != nil && o.Destination.Kind == Kind {
				t.Fatalf("a key still goes to the deleted menu: %+v", got.Options)
			}
		}
		if len(got.Options) != 2 {
			t.Fatalf("options %+v", got.Options)
		}
	})
}

func idText(id int64) string { return itoa(id) }

func itoa(n int64) string {
	b := []byte{}
	if n == 0 {
		return "0"
	}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// wav makes a WAV file of a tone.
func wav(rate, channels, bits int, hz float64, d time.Duration) []byte {
	n := int(d.Seconds() * float64(rate))
	var data bytes.Buffer
	for i := 0; i < n; i++ {
		v := math.Sin(2 * math.Pi * hz * float64(i) / float64(rate))
		for c := 0; c < channels; c++ {
			if bits == 8 {
				data.WriteByte(byte(128 + int(v*100)))
			} else {
				_ = binary.Write(&data, binary.LittleEndian, int16(v*12000))
			}
		}
	}
	var b bytes.Buffer
	put := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	put(uint32(36 + data.Len()))
	b.WriteString("WAVEfmt ")
	put(uint32(16))
	put(uint16(1))
	put(uint16(channels))
	put(uint32(rate))
	put(uint32(rate * channels * bits / 8))
	put(uint16(channels * bits / 8))
	put(uint16(bits))
	b.WriteString("data")
	put(uint32(data.Len()))
	b.Write(data.Bytes())
	return b.Bytes()
}

// strength is the power of a frequency in 16-bit mono samples at 8 kHz
// (Goertzel), relative to the whole signal.
func strength(samples []int16, hz float64) float64 {
	k := 2 * math.Cos(2*math.Pi*hz/8000)
	var s1, s2, total float64
	for _, x := range samples {
		s := float64(x) + k*s1 - s2
		s2, s1 = s1, s
		total += float64(x) * float64(x)
	}
	p := s1*s1 + s2*s2 - k*s1*s2
	return p / (total * float64(len(samples)) / 2)
}

func TestUploadsAreConvertedToEightKilohertzMono(t *testing.T) {
	for _, tc := range []struct{ rate, channels, bits int }{{44100, 2, 16}, {16000, 1, 16}, {8000, 1, 8}, {48000, 1, 16}} {
		out, err := Convert(context.Background(), wav(tc.rate, tc.channels, tc.bits, 1000, 2*time.Second))
		if err != nil {
			t.Fatalf("%+v: %v", tc, err)
		}
		if got := Length(out); got < 1990*time.Millisecond || got > 2010*time.Millisecond {
			t.Errorf("%+v: %v long", tc, got)
		}
		if binary.LittleEndian.Uint32(out[24:28]) != 8000 || binary.LittleEndian.Uint16(out[22:24]) != 1 {
			t.Errorf("%+v: header %x", tc, out[:44])
		}
		samples := make([]int16, (len(out)-44)/2)
		_ = binary.Read(bytes.NewReader(out[44:]), binary.LittleEndian, samples)
		if s := strength(samples, 1000); s < 0.8 {
			t.Errorf("%+v: the tone is gone after the conversion (%.2f)", tc, s)
		}
	}
	for _, bad := range [][]byte{nil, []byte("RIFF0000WAVE"), []byte("ID3 not a wav file at all"), wav(4000, 1, 16, 440, time.Second)} {
		if _, err := Convert(context.Background(), bad); !errors.Is(err, ErrAudioInvalid) {
			t.Errorf("%q: %v", bad[:min(len(bad), 12)], err)
		}
	}
}

// Greetings of an earlier version move to their new folder once, and never over
// one uploaded since.
func TestGreetingsOfAnEarlierVersionMove(t *testing.T) {
	root := t.TempDir()
	old, r := filepath.Join(root, "spool"), &Recordings{Dir: filepath.Join(root, "media", GreetingsFolder)}
	if err := r.TakeOver(old); err != nil {
		t.Fatalf("without any: %v", err)
	}
	put := func(dir, file, text string) {
		t.Helper()
		if err := errors.Join(os.MkdirAll(dir, 0o750), os.WriteFile(filepath.Join(dir, file), []byte(text), 0o640)); err != nil {
			t.Fatal(err)
		}
	}
	put(old, "ivr-3-de.wav", "old")
	put(old, "ivr-4-default.wav", "old")
	put(r.Dir, "ivr-4-default.wav", "new")
	if err := r.TakeOver(old); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{r.Path(3, "de"): "old", r.Path(4, ""): "new"} {
		if b, err := os.ReadFile(file); err != nil || string(b) != want {
			t.Errorf("%s says %q, %v, want %q", file, b, err, want)
		}
	}
	if left, _ := os.ReadDir(old); len(left) != 0 {
		t.Errorf("left are %v", left)
	}
}

func TestRecordingsAreKeptPerMenuAndLanguage(t *testing.T) {
	r := &Recordings{Dir: filepath.Join(t.TempDir(), "greetings")}
	if err := r.Save(context.Background(), 3, "", wav(8000, 1, 16, 440, time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(context.Background(), 3, "de", wav(8000, 1, 16, 440, time.Second)); err != nil {
		t.Fatal(err)
	}
	if r.Media(3, "") != "sound:"+filepath.Join(r.Dir, "ivr-3-default") {
		t.Fatalf("media %s", r.Media(3, ""))
	}
	if _, err := r.Read(3, "de"); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveAll(3); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Read(3, ""); !errors.Is(err, ErrRecordingMissing) {
		t.Fatalf("after remove: %v", err)
	}
	left, _ := os.ReadDir(r.Dir)
	if len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}
