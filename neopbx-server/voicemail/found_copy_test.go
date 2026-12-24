package voicemail

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	lostfiles "github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// After a restore that does not know them, messages go back to their mailbox
// from the copies this server made of them, also from those made before a copy's
// name had the server's code. Any other file on the target is listed with the
// reason and goes to nobody (#2945).
func TestOnlyCopiesThisServerMadeGoBackToAMailbox(t *testing.T) {
	h := newHarness(t)
	ann, _ := h.extension("201", "Ann Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	box, other := h.box(ann), h.box(bob)
	nas, id, names := h.onNAS()
	var made []Message
	for i := range 4 {
		made = append(made, h.putMessage(box, "+493023125017", start.Add(-time.Duration(48+i)*time.Hour), false))
	}
	if n, err := h.svc.RunArchive(h.ctx); n != len(made) || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	dir := filepath.Join(nas, "voicemail", "server1")
	nameOf := func(m Message) string {
		t.Helper()
		for _, n := range names() {
			if token(n) == token(m.file) {
				return n
			}
		}
		t.Fatalf("no copy of %s", m.file)
		return ""
	}
	code := regexp.MustCompile("-code[0-9a-f]{64}")
	hash := regexp.MustCompile("-sha[0-9a-f]{64}")
	genuine, hashed, plain, changed := made[0], made[1], made[2], made[3]
	// Two from before the code, one of them from before the hash too
	for m, strip := range map[*Message]func(string) string{
		&hashed: func(n string) string { return code.ReplaceAllString(n, "") },
		&plain:  func(n string) string { return hash.ReplaceAllString(code.ReplaceAllString(n, ""), "") },
	} {
		old := nameOf(*m)
		if err := os.Rename(filepath.Join(dir, old), filepath.Join(dir, strip(old))); err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.Exec(h.ctx, `UPDATE voicemail_messages SET archive_name = ? WHERE id = ?`, strip(old), m.ID); err != nil {
			t.Fatal(err)
		}
	}
	// The server's next run says of them what they are, also with the archive off
	h.setSettings(func(s *Settings) { s.ArchiveTargetID = "" })
	if _, err := h.svc.RunArchive(h.ctx); err != nil {
		t.Fatal(err)
	}

	// The database is put back to before the messages came, the files are gone
	if _, err := h.db.Exec(h.ctx, `DELETE FROM voicemail_messages`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(h.ctx, `UPDATE voicemail_boxes SET created_at = ?`, store.TimeValue(start.AddDate(0, 0, -60))); err != nil {
		t.Fatal(err)
	}
	var data []byte
	for _, m := range made {
		data, _ = os.ReadFile(filepath.Join(h.media, m.file))
		if err := os.Remove(filepath.Join(h.media, m.file)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(h.media, MessagesFolder, copies.Marker), nil, 0o640); err != nil {
		t.Fatal(err)
	}
	put := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Files nobody here archived: with no code, and with the code of another copy
	invented := func(from, token string) string {
		return regexp.MustCompile("[0-9a-f]+\\.wav$").ReplaceAllString(from, token+".wav")
	}
	strays := map[string]string{
		strings.Repeat("a1", 12): code.ReplaceAllString(nameOf(genuine), ""),
		strings.Repeat("a2", 12): nameOf(genuine),
		strings.Repeat("a3", 12): strings.Replace(nameOf(genuine), "-box"+idText(box.ID)+"-", "-box"+idText(other.ID)+"-", 1),
	}
	for tok, from := range strays {
		put(invented(from, tok), data)
	}
	// Beside the server's own copy of a message, one before and one after it in the list
	for _, day := range []string{"20261201", "20261204"} {
		put("voicemail-"+day+"-000000-0-box"+idText(other.ID)+"-"+token(genuine.file)+".wav", data)
	}
	// The server's name on another sound of the same length
	sound := append([]byte(nil), data...)
	sound[len(sound)-1] ^= 1
	put(nameOf(changed), sound)

	gap := lostfiles.Gap{From: start.AddDate(0, 0, -30), SeenAt: start, Until: start.Add(lostfiles.KeepFor)}
	find := func() map[string]lostfiles.Item {
		t.Helper()
		items, not, err := h.svc.Found().Find(h.ctx, gap, []lostfiles.TargetRef{{ID: id, Name: "NAS"}})
		if err != nil || len(not) != 0 {
			t.Fatalf("not looked at %v, %v", not, err)
		}
		out := map[string]lostfiles.Item{}
		for _, it := range items {
			out[strings.TrimPrefix(it.ID, lostfiles.KindVoicemail+":")] = it
		}
		return out
	}
	items := find()
	if len(items) != len(made)+len(strays) {
		t.Errorf("%d are listed, want %d", len(items), len(made)+len(strays))
	}
	for tok := range strays {
		it, listed := items[tok]
		if !listed || it.CanAdopt || it.Into != "" || it.Reason != lostfiles.ReasonUnproven {
			t.Errorf("a stray file is listed as %+v", it)
		}
		it.CanAdopt = true
		if err := h.svc.Found().Adopt(h.ctx, gap, it); !errors.Is(err, lostfiles.ErrChanged) {
			t.Errorf("a stray file is taken back: %v", err)
		}
	}
	if err := h.svc.Found().Adopt(h.ctx, gap, items[token(changed.file)]); !errors.Is(err, lostfiles.ErrChanged) {
		t.Errorf("another sound is taken back: %v", err)
	}
	if n := len(h.messages(box)) + len(h.messages(other)); n != 0 {
		t.Fatalf("%d messages came from files the server did not archive", n)
	}

	// A list somebody wrote to counts for nothing
	list := filepath.Join(dir, copies.OlderFile)
	signed, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	stray := invented(code.ReplaceAllString(nameOf(genuine), ""), strings.Repeat("a1", 12))
	put(copies.OlderFile, append(append([]byte(nil), signed...), strings.Join([]string{stray, "8044", strings.Repeat("0", 64)}, " ")+"\n"...))
	if again := find(); again[strings.Repeat("a1", 12)].CanAdopt || again[token(hashed.file)].CanAdopt {
		t.Error("a list this server did not sign counts")
	}
	put(copies.OlderFile, signed)

	items = find()
	for _, m := range []Message{genuine, hashed, plain} {
		it := items[token(m.file)]
		if !it.CanAdopt || it.Into != "201 Ann Example" || it.Reason != "" {
			t.Errorf("a copy this server made is listed as %+v", it)
			continue
		}
		if err := h.svc.Found().Adopt(h.ctx, gap, it); err != nil {
			t.Errorf("a copy this server made is not taken back: %v", err)
		}
	}
	if n := len(h.messages(box)); n != 3 {
		t.Errorf("the mailbox has %d messages, want 3", n)
	}
}

// A message whose file is on the server goes back from there. A copy that is
// another file is not taken for its copy: it is replaced by the next run.
func TestAMessageOnTheServerIsNotGivenAnotherFileAsItsCopy(t *testing.T) {
	h := newHarness(t)
	ann, _ := h.extension("201", "Ann Example", "a1", fake.Behaviour{})
	box := h.box(ann)
	nas, id, names := h.onNAS()
	m := h.putMessage(box, "+493023125017", start.Add(-48*time.Hour), false)
	if n, err := h.svc.RunArchive(h.ctx); n != 1 || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	copied := names()[0]
	stray := "voicemail-20261201-000000-201-box" + idText(box.ID) + "-" + token(m.file) + ".wav"
	dir := filepath.Join(nas, "voicemail", "server1")
	if err := errors.Join(os.Remove(filepath.Join(dir, copied)), os.WriteFile(filepath.Join(dir, stray), []byte("RIFF"), 0o600)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(h.ctx, `DELETE FROM voicemail_messages`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(h.ctx, `UPDATE voicemail_boxes SET created_at = ?`, store.TimeValue(start.AddDate(0, 0, -60))); err != nil {
		t.Fatal(err)
	}
	old := start.Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(h.media, m.file), old, old); err != nil {
		t.Fatal(err)
	}
	gap := lostfiles.Gap{From: start.AddDate(0, 0, -30), SeenAt: start, Until: start.Add(lostfiles.KeepFor)}
	items, _, err := h.svc.Found().Find(h.ctx, gap, []lostfiles.TargetRef{{ID: id, Name: "NAS"}})
	if err != nil || len(items) != 1 || !items[0].CanAdopt || !items[0].OnServer {
		t.Fatalf("listed are %+v, %v", items, err)
	}
	if err := h.svc.Found().Adopt(h.ctx, gap, items[0]); err != nil {
		t.Fatal(err)
	}
	if n, err := h.svc.RunArchive(h.ctx); n != 1 || err != nil {
		t.Errorf("archived again %d, %v", n, err)
	}
	if err := h.svc.FollowMoves(h.ctx); err != nil {
		t.Fatal(err)
	}
	if got := names(); len(got) != 1 || !strings.Contains(got[0], "-code") {
		t.Errorf("the target holds %v", got)
	}
}
