package recording

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func TestSpeechUsesASeparateKeyFromAudio(t *testing.T) {
	key, err := NewKey(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	const id, field, text = "recording-one", "transcript", "Please call me back."
	sealed, err := key.SealSpeech(id, field, text)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(sealed, SpeechPrefix))
	if err != nil || len(raw) < key.aead.NonceSize() {
		t.Fatal("missing sealed speech")
	}
	nonce := raw[:key.aead.NonceSize()]
	binding := []byte(SpeechPrefix + field + ":" + id)
	if _, err := key.aead.Open(nil, nonce, raw[len(nonce):], binding); err == nil {
		t.Error("the audio key opened the transcript")
	}
	usingAudioKey := key.aead.Seal(nil, nonce, []byte(text), binding)
	other := SpeechPrefix + base64.RawStdEncoding.EncodeToString(append(nonce, usingAudioKey...))
	if _, err := key.OpenSpeech(id, field, other); !errors.Is(err, ErrDecrypt) {
		t.Errorf("the speech reader accepted the audio key: %v", err)
	}
	if got, err := key.OpenSpeech(id, field, sealed); err != nil || got != text {
		t.Errorf("speech round trip: %q, %v", got, err)
	}
}

func TestEncryptedFilesAnswerRanges(t *testing.T) {
	k, err := NewKey(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	plain := make([]byte, 3*chunkSize+1234)
	_, _ = rand.Read(plain)
	var sealed bytes.Buffer
	if err := k.Encrypt(&sealed, bytes.NewReader(plain), int64(len(plain))); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed.Bytes(), plain[1000:1100]) {
		t.Fatal("the plain text is in the file")
	}
	r, err := k.OpenReader(bytes.NewReader(sealed.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		http.ServeContent(w, req, "", time.Time{}, r)
	}))
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req.Header.Set("Range", "bytes=65530-131080")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || !bytes.Equal(got, plain[65530:131081]) {
		t.Fatalf("range: status %d, %d bytes, equal %v", resp.StatusCode, len(got), bytes.Equal(got, plain[65530:131081]))
	}
	// A changed byte in the middle fails that chunk.
	broken := append([]byte(nil), sealed.Bytes()...)
	broken[headerSize+chunkSize+tagSize+10] ^= 1
	br, _ := k.OpenReader(bytes.NewReader(broken))
	if _, err := io.ReadAll(br); !errors.Is(err, ErrDecrypt) {
		t.Errorf("a changed file read: %v", err)
	}
	// A cut file fails at the end.
	cut, _ := k.OpenReader(bytes.NewReader(sealed.Bytes()[:sealed.Len()-5]))
	if _, err := io.ReadAll(cut); !errors.Is(err, ErrDecrypt) {
		t.Errorf("a cut file read: %v", err)
	}
}

func writeMono(t *testing.T, dir, name string, samples []int16) string {
	t.Helper()
	var b bytes.Buffer
	if err := writeWAVHeader(&b, 8000, 1, int64(2*len(samples))); err != nil {
		t.Fatal(err)
	}
	_ = binary.Write(&b, binary.LittleEndian, samples)
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestMergeLinesTracksUpByTheirOffsets(t *testing.T) {
	dir := t.TempDir()
	a := writeMono(t, dir, "a.wav", []int16{1, 2, 3, 4})
	b := writeMono(t, dir, "b.wav", []int16{9, 9})
	var out bytes.Buffer
	ms, ch, err := mergeTracks(&out, []track{{Path: a}, {Path: b, OffsetMS: 1}}, 0) // 1 ms = 8 samples at 8 kHz
	if err != nil {
		t.Fatal(err)
	}
	if ch != 2 || ms != 1 {
		t.Fatalf("%d channels, %d ms", ch, ms)
	}
	data := out.Bytes()[44:]
	frames := make([]int16, len(data)/2)
	_ = binary.Read(bytes.NewReader(data), binary.LittleEndian, frames)
	want := []int16{1, 0, 2, 0, 3, 0, 4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 9, 0, 9}
	if len(frames) != len(want) {
		t.Fatalf("frames %v", frames)
	}
	for i := range want {
		if frames[i] != want[i] {
			t.Fatalf("frames %v, want %v", frames, want)
		}
	}
}

// addReady writes a ready recording with a file and returns its row.
func addReady(t *testing.T, h *harness, id string, started time.Time, keep *time.Time) Row {
	t.Helper()
	rel := filepath.Join(Dir, "2026", "11", id+".wav")
	path := writeMono(t, filepath.Join(h.media), "x.wav", []int16{100, 200, 300})
	if err := os.MkdirAll(filepath.Dir(filepath.Join(h.media, rel)), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, filepath.Join(h.media, rel)); err != nil {
		t.Fatal(err)
	}
	var keepV any
	if keep != nil {
		keepV = store.TimeValue(*keep)
	}
	size, sum, err := copies.Sum(t.Context(), filepath.Join(h.media, rel))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `INSERT INTO recordings (id, call_id, reason, started_at, state, file, size_bytes, sha256,
		channels, location, keep_until, created_at) VALUES (?, 'c9', 'rule', ?, 'ready', ?, ?, ?, 1, 'local', ?, ?)`,
		id, store.TimeValue(started), rel, size, sum, keepV, store.TimeValue(started)); err != nil {
		t.Fatal(err)
	}
	r, err := Get(context.Background(), h.db, id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// copied is the name of a recording's copy.
func (h *harness) copied(r Row) string {
	return h.svc.copyName(testServer, r.ID+".wav", proof{Size: r.SizeBytes, Sum: r.SHA256})
}

func TestRetentionDeletesExpiredRecordings(t *testing.T) {
	h := newHarness(t, nil)
	past := start.Add(-time.Hour)
	future := start.Add(time.Hour)
	old := addReady(t, h, "00000000000000a1", start.AddDate(0, 0, -100), &past)
	young := addReady(t, h, "00000000000000a2", start.AddDate(0, 0, -1), &future)
	kept := addReady(t, h, "00000000000000a3", start.AddDate(0, 0, -400), nil)
	var audited []string
	n, err := h.svc.RunRetention(context.Background(), func(_ context.Context, action string, _ map[string]any) {
		audited = append(audited, action)
	})
	if err != nil || n != 1 {
		t.Fatalf("deleted %d, %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(h.media, old.File)); !os.IsNotExist(err) {
		t.Error("the expired file is still there")
	}
	for _, r := range []Row{young, kept} {
		if _, err := Get(context.Background(), h.db, r.ID); err != nil {
			t.Errorf("%s went: %v", r.ID, err)
		}
	}
	if _, err := Get(context.Background(), h.db, old.ID); !errors.Is(err, ErrRecordingNotFound) {
		t.Errorf("the expired row: %v", err)
	}
	if len(audited) != 1 || audited[0] != "recording.expired" {
		t.Errorf("audit %v", audited)
	}
}

// brokenArchive archives the recordings to a folder and then puts a full
// folder in place of each copy, which cannot be removed like a file.
func brokenArchive(t *testing.T, h *harness, folder string, rows ...Row) {
	t.Helper()
	if _, err := h.svc.RunArchive(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		copied := filepath.Join(folder, Dir, testServer, h.copied(r))
		if err := os.Remove(copied); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(copied, "x"), 0o750); err != nil {
			t.Fatal(err)
		}
	}
}

// A recording whose copy in the archive cannot be removed is not deleted:
// it says so, and its entry and its file stay until the copy can go
// (#2758). A copy that is gone already, or whose target was deleted, holds
// nothing up.
func TestARecordingStaysWhileItsArchiveCopyDoes(t *testing.T) {
	folder := t.TempDir()
	h := newHarness(t, nil, func(s *Settings) { s.ArchiveTargetID, s.ArchiveAfterDays = "4", 30 })
	var problem error
	h.svc.o.Target = func(context.Context, int64) (target.Settings, error) {
		return target.Settings{Kind: target.KindFolder, Path: folder}, problem
	}
	ctx := context.Background()
	past := start.Add(-time.Hour)
	stuck := addReady(t, h, "00000000000000c1", start.AddDate(0, 0, -50), &past)
	free := addReady(t, h, "00000000000000c2", start.AddDate(0, 0, -40), nil)
	brokenArchive(t, h, folder, stuck)
	stuck, _ = Get(ctx, h.db, stuck.ID)
	free, _ = Get(ctx, h.db, free.ID)
	stays := func(r Row, why string) {
		t.Helper()
		if err := h.svc.Remove(ctx, r); !errors.Is(err, ErrArchiveCopy) {
			t.Errorf("%s: %v", why, err)
		}
		if _, err := Get(ctx, h.db, r.ID); err != nil {
			t.Errorf("%s: the entry: %v", why, err)
		}
		if _, err := os.Stat(filepath.Join(h.media, r.File)); err != nil {
			t.Errorf("%s: the file on the server: %v", why, err)
		}
	}
	failed := func(want ...string) {
		t.Helper()
		list, _, err := List(ctx, h.db, Filter{Scope: "1=1", State: FilterNotDeleted})
		var got []string
		for _, r := range list {
			if r.DeleteFailedAt == nil {
				t.Errorf("%s does not say when", r.ID)
			}
			got = append(got, r.ID)
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("not deleted: %v, %v, want %v", got, err, want)
		}
	}
	stays(stuck, "a copy that does not go")
	problem = errors.New("the target's secrets do not open")
	stays(free, "a target that does not open")
	failed(free.ID, stuck.ID)

	// The server tries again: the kept one goes once its target opens, and
	// the retention tells an expired one as deleted only once it is
	var said []string
	audit := func(_ context.Context, action string, d map[string]any) {
		said = append(said, fmt.Sprint(action, " ", d["recording_id"]))
	}
	if n, err := h.svc.RunRetention(ctx, audit); n != 0 || err != nil || said != nil {
		t.Errorf("while the target does not open the retention deleted %d, %v, %q", n, err, said)
	}
	problem = nil
	if n, err := h.svc.RunRetention(ctx, audit); n != 1 || err != nil || !slices.Equal(said, []string{"recording.deleted " + free.ID}) {
		t.Errorf("the retention deleted %d, %v, %q", n, err, said)
	}
	failed(stuck.ID)
	if err := os.RemoveAll(filepath.Join(folder, Dir, testServer, h.copied(stuck))); err != nil {
		t.Fatal(err)
	}
	if n, err := h.svc.RunRetention(ctx, nil); n != 1 || err != nil {
		t.Errorf("once the copy is gone the retention deleted %d, %v", n, err)
	}
	failed()
	last := addReady(t, h, "00000000000000c3", start.AddDate(0, 0, -40), nil)
	if n, err := h.svc.RunArchive(ctx, nil); n != 1 || err != nil {
		t.Errorf("archived %d, %v", n, err)
	}
	problem = backup.ErrTargetNotFound
	if err := h.svc.Remove(ctx, last); err != nil {
		t.Errorf("a target that was deleted: %v", err)
	}
}

// Expired recordings that cannot go do not keep the others back, however
// many there are.
func TestRecordingsThatStayDoNotStopTheRetention(t *testing.T) {
	folder := t.TempDir()
	h := newHarness(t, nil, func(s *Settings) { s.ArchiveTargetID, s.ArchiveAfterDays = "4", 30 })
	defer func(n int) { batch = n }(batch)
	batch = 2
	h.svc.o.Target = func(context.Context, int64) (target.Settings, error) {
		return target.Settings{Kind: target.KindFolder, Path: folder}, nil
	}
	past, later := start.Add(-2*time.Hour), start.Add(-time.Hour)
	a := addReady(t, h, "00000000000000d1", start.AddDate(0, 0, -50), &past)
	b := addReady(t, h, "00000000000000d2", start.AddDate(0, 0, -50), &past)
	brokenArchive(t, h, folder, a, b)
	// It has a copy on the same target, which can go
	last := addReady(t, h, "00000000000000d3", start.AddDate(0, 0, -45), &later)
	if n, err := h.svc.RunArchive(context.Background(), nil); n != 1 || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	if n, err := h.svc.RunRetention(context.Background(), nil); n != 1 || err != nil {
		t.Errorf("deleted %d, %v", n, err)
	}
	if _, err := Get(context.Background(), h.db, last.ID); !errors.Is(err, ErrRecordingNotFound) {
		t.Errorf("the one that could go: %v", err)
	}
}

// slowTarget runs a function while a copy is written.
type slowTarget struct {
	target.Target
	during func(ctx context.Context)
}

func (s slowTarget) Put(ctx context.Context, name, local string) error {
	s.during(ctx)
	// The end comes too late: the copy is there all the same
	return s.Target.Put(context.WithoutCancel(ctx), name, local)
}

// A recording deleted while it is archived leaves no copy behind: the
// deletion ends the copy and waits, and the row names it until it is gone.
func TestARecordingDeletedWhileItIsArchivedLeavesNoCopy(t *testing.T) {
	folder := t.TempDir()
	h := newHarness(t, nil, func(s *Settings) { s.ArchiveTargetID, s.ArchiveAfterDays = "4", 30 })
	h.svc.o.Target = func(context.Context, int64) (target.Settings, error) {
		return target.Settings{Kind: target.KindFolder, Path: folder}, nil
	}
	ctx := context.Background()
	r := addReady(t, h, "00000000000000e1", start.AddDate(0, 0, -50), nil)
	open, err := h.svc.openArchive(ctx, "4", testServer)
	if err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(h.media, r.File)
	held, err := os.ReadFile(local)
	if err != nil {
		t.Fatal(err)
	}
	deleted := make(chan error, 1)
	_, _, err = h.svc.archive(ctx, slowTarget{open, func(copying context.Context) {
		go func() { deleted <- h.svc.Remove(ctx, r) }()
		select {
		case <-copying.Done():
		case err := <-deleted:
			t.Errorf("deleted while the copy was written: %v", err)
			deleted <- err
			// The copy was read before the file went
			_ = os.WriteFile(local, held, 0o600)
		}
		if named, err := Get(ctx, h.db, r.ID); err != nil || named.ArchiveName == "" {
			t.Errorf("nothing names the copy that is being written: %v, %q", err, named.ArchiveName)
		}
	}}, r, 4, testServer, ArchiveCopy, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-deleted; err != nil {
		t.Errorf("delete: %v", err)
	}
	if _, err := Get(ctx, h.db, r.ID); !errors.Is(err, ErrRecordingNotFound) {
		t.Errorf("the deleted recording: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(folder, Dir, testServer, "*.wav")); len(left) != 0 {
		t.Errorf("the archive holds %v of a deleted recording", left)
	}

	// Deleted from a list read before it was archived
	old := addReady(t, h, "00000000000000e2", start.AddDate(0, 0, -50), nil)
	if n, err := h.svc.RunArchive(ctx, nil); n != 1 || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	if err := h.svc.Remove(ctx, old); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(folder, Dir, testServer, "*.wav")); len(left) != 0 {
		t.Errorf("the archive holds %v of a recording deleted from an older list", left)
	}
}

// A copy of a recording deleted meanwhile that cannot be removed is named in
// the audit log, also when the copy says it failed: no entry names it.
func TestACopyLeftBehindIsInTheAuditLog(t *testing.T) {
	for _, failing := range []bool{false, true} {
		h := newHarness(t, nil)
		ctx := context.Background()
		r := addReady(t, h, "00000000000000e3", start.AddDate(0, 0, -50), nil)
		var said []string
		stuck := &stuckTarget{during: func() {
			if _, err := h.db.Exec(ctx, `DELETE FROM recordings WHERE id = ?`, r.ID); err != nil {
				t.Fatal(err)
			}
		}}
		if failing {
			stuck.put = errors.New("no answer")
		}
		done, _, err := h.svc.archive(ctx, stuck, r, 4, testServer, ArchiveCopy, func(_ context.Context, action string, d map[string]any) {
			said = append(said, fmt.Sprint(action, " ", d["recording_id"], " ", d["target_id"], " ", d["file"]))
		})
		if done || err != nil {
			t.Errorf("failing %v: %v, %v", failing, done, err)
		}
		if want := "recording.archive_copy_left " + r.ID + " 4 recordings/" + testServer + "/" + h.copied(r); len(said) != 1 || said[0] != want {
			t.Errorf("failing %v: the audit log says %q", failing, said)
		}
	}
}

// Whoever may leaves the copy where it cannot be removed: the recording goes,
// and the transaction that deletes it hears which file stays where. While
// that cannot be written down, the recording stays.
func TestARecordingGoesAndItsCopyIsLeftKnowingly(t *testing.T) {
	folder := t.TempDir()
	h := newHarness(t, nil, func(s *Settings) { s.ArchiveTargetID, s.ArchiveAfterDays = "4", 30 })
	h.svc.o.Target = func(context.Context, int64) (target.Settings, error) {
		return target.Settings{Kind: target.KindFolder, Path: folder}, nil
	}
	ctx := context.Background()
	if _, err := h.db.Exec(ctx, `INSERT INTO backup_targets (id, name, kind, settings, created_at, updated_at) VALUES (4, 'Archive', 'folder', '{}', ?, ?)`,
		store.TimeValue(start), store.TimeValue(start)); err != nil {
		t.Fatal(err)
	}
	r := addReady(t, h, "00000000000000e4", start.AddDate(0, 0, -50), nil)
	brokenArchive(t, h, folder, r)
	// The hourly job marks the folder, or it counts as away without its file
	if n, err := h.svc.RunRetention(ctx, nil); n != 0 || err != nil {
		t.Fatalf("the retention deleted %d, %v", n, err)
	}
	var left []Copy
	refuse := errors.New("the audit log does not write")
	run := h.svc.NewRemoval()
	run.LeaveCopy = folder + "/recordings/another.wav"
	run.Deleted = func(_ *store.Tx, _ Row, c *Copy) error {
		if c != nil {
			left = append(left, *c)
		}
		return refuse
	}
	if err := run.Remove(ctx, r); !errors.Is(err, ErrArchiveCopy) || len(left) != 0 {
		t.Errorf("with the answer to another copy: %v, left %+v", err, left)
	}
	run.LeaveCopy = folder + "/recordings/" + testServer + "/" + h.copied(r)
	if err := run.Remove(ctx, r); !errors.Is(err, refuse) {
		t.Errorf("without a word in the audit log: %v", err)
	}
	if _, err := Get(ctx, h.db, r.ID); err != nil {
		t.Errorf("without a word in the audit log the entry is gone: %v", err)
	}
	refuse = nil
	if err := run.Remove(ctx, r); err != nil {
		t.Errorf("delete and leave the copy: %v", err)
	}
	want := Copy{TargetID: "4", Target: "Archive", Place: folder, File: "recordings/" + testServer + "/" + h.copied(r)}
	if len(left) != 2 || left[1] != want {
		t.Errorf("left %+v, want %+v", left, want)
	}
	if _, err := Get(ctx, h.db, r.ID); !errors.Is(err, ErrRecordingNotFound) {
		t.Errorf("the deleted recording: %v", err)
	}
	if _, err := os.Stat(filepath.Join(h.media, r.File)); !os.IsNotExist(err) {
		t.Errorf("its file on the server: %v", err)
	}
	// One whose copy can go leaves none
	free := addReady(t, h, "00000000000000e5", start.AddDate(0, 0, -50), nil)
	if n, err := h.svc.RunArchive(ctx, nil); n != 1 || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	if err := run.Remove(ctx, free); err != nil || len(left) != 2 {
		t.Errorf("a copy that can go: %v, left %+v", err, left)
	}
	if _, err := os.Stat(filepath.Join(folder, Dir, testServer, h.copied(free))); !os.IsNotExist(err) {
		t.Errorf("the copy that could go: %v", err)
	}
}

// A recording whose archive folder is away keeps its entry and its file, and
// no other is moved beside the drive (#2790).
func TestNoRecordingGoesWhileTheDriveOfItsArchiveIsAway(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "drive")
	h := newHarness(t, nil, func(s *Settings) {
		s.ArchiveTargetID, s.ArchiveAfterDays, s.ArchiveMode = "4", 30, ArchiveMove
	})
	h.svc.o.Target = func(context.Context, int64) (target.Settings, error) {
		return target.Settings{Kind: target.KindFolder, Path: folder}, nil
	}
	ctx := context.Background()
	if _, err := h.db.Exec(ctx, `INSERT INTO backup_targets (id, name, kind, settings, created_at, updated_at) VALUES (4, 'Archive', 'folder', '{}', ?, ?)`,
		store.TimeValue(start), store.TimeValue(start)); err != nil {
		t.Fatal(err)
	}
	moved := addReady(t, h, "0000000000000111", start.AddDate(0, 0, -50), nil)
	if n, err := h.svc.RunArchive(ctx, nil); n != 1 || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	next := addReady(t, h, "0000000000000112", start.AddDate(0, 0, -50), nil)
	if err := os.Rename(folder, folder+"-off"); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Remove(ctx, moved); !errors.Is(err, copies.ErrAway) || !errors.Is(err, ErrArchiveCopy) {
		t.Errorf("delete: %v", err)
	}
	if n, err := h.svc.RunArchive(ctx, nil); n != 0 || !errors.Is(err, copies.ErrAway) {
		t.Errorf("archived %d, %v", n, err)
	}
	if p, err := copies.AwayPlaces(ctx, h.db); err != nil || len(p) != 1 {
		t.Errorf("away are %v, %v", p, err)
	}
	if n, err := h.svc.RunRetention(ctx, nil); n != 0 || err != nil {
		t.Errorf("the retention deleted %d, %v", n, err)
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Errorf("something made the folder again: %v", err)
	}
	if err := os.Rename(folder+"-off", folder); err != nil {
		t.Fatal(err)
	}
	// Admin home hears of it also when the archive is off by now
	on := h.svc.settings()
	off := on
	off.ArchiveTargetID = ""
	h.svc.settingsV.Store(&off)
	if n, err := h.svc.RunArchive(ctx, nil); n != 0 || err != nil {
		t.Errorf("with the archive off: %d, %v", n, err)
	}
	if p, err := copies.AwayPlaces(ctx, h.db); err != nil || len(p) != 0 {
		t.Errorf("once the drive is back away are %v, %v", p, err)
	}
	h.svc.settingsV.Store(&on)
	if n, err := h.svc.RunRetention(ctx, nil); n != 1 || err != nil {
		t.Errorf("once the drive is back the retention deleted %d, %v", n, err)
	}
	if n, err := h.svc.RunArchive(ctx, nil); n != 1 || err != nil {
		t.Errorf("once the drive is back archived %d, %v", n, err)
	}
	if left, _ := filepath.Glob(filepath.Join(folder, Dir, testServer, "*.wav")); len(left) != 1 || filepath.Base(left[0]) != h.copied(next) {
		t.Errorf("the archive holds %v", left)
	}
}

// A recording whose copy is on the target plays also while others are missing
// there, and why the archive stopped is kept until a run goes through.
func TestARecordingPlaysWhileOtherCopiesAreMissing(t *testing.T) {
	folder := t.TempDir()
	h := newHarness(t, nil, func(s *Settings) {
		s.ArchiveTargetID, s.ArchiveAfterDays, s.ArchiveMode = "4", 30, ArchiveMove
	})
	h.svc.o.Target = func(context.Context, int64) (target.Settings, error) {
		return target.Settings{Kind: target.KindFolder, Path: folder}, nil
	}
	ctx := context.Background()
	if err := SaveSettings(ctx, h.db, h.svc.settings(), start); err != nil {
		t.Fatal(err)
	}
	lost := addReady(t, h, "00000000000001b1", start.AddDate(0, 0, -60), nil)
	kept := addReady(t, h, "00000000000001b2", start.AddDate(0, 0, -50), nil)
	if n, err := h.svc.RunArchive(ctx, nil); n != 2 || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	marker := filepath.Join(folder, Dir, testServer, copies.Marker)
	for _, f := range []string{marker, filepath.Join(folder, Dir, testServer, h.copied(lost))} {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	addReady(t, h, "00000000000001b3", start.AddDate(0, 0, -40), nil)
	if n, err := h.svc.RunArchive(ctx, nil); n != 0 || !errors.Is(err, copies.ErrAway) {
		t.Errorf("archived %d, %v", n, err)
	}
	if why, waiting, err := ReadArchiveFailure(ctx, h.db, start); why == "" || waiting != 1 || err != nil {
		t.Errorf("kept why: %q, %d wait, %v", why, waiting, err)
	}
	row, err := Get(ctx, h.db, kept.ID)
	if err != nil {
		t.Fatal(err)
	}
	if f, _, err := h.svc.Open(ctx, row); err != nil {
		t.Errorf("the recording whose copy is there: %v", err)
	} else {
		f.Close()
	}
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := h.svc.RunArchive(ctx, nil); n != 1 || err != nil {
		t.Errorf("after the admin's word: archived %d, %v", n, err)
	}
	if why, _, err := ReadArchiveFailure(ctx, h.db, start); why != "" || err != nil {
		t.Errorf("after a run that went through: %q, %v", why, err)
	}
}

// stuckTarget takes a copy, or says it did not, and removes none.
type stuckTarget struct {
	target.Target
	during func()
	put    error
}

func (s *stuckTarget) Put(context.Context, string, string) error { s.during(); return s.put }
func (s *stuckTarget) Delete(context.Context, string) error {
	return errors.New("read-only")
}

// A recording that cannot be archived does not keep the ones after it back,
// however many there are (#2780).
func TestRecordingsThatCannotBeArchivedDoNotStopTheOthers(t *testing.T) {
	folder := t.TempDir()
	h := newHarness(t, nil, func(s *Settings) { s.ArchiveTargetID, s.ArchiveAfterDays = "4", 30 })
	defer func(n int) { batch = n }(batch)
	batch = 2
	h.svc.o.Target = func(context.Context, int64) (target.Settings, error) {
		return target.Settings{Kind: target.KindFolder, Path: folder}, nil
	}
	ctx := context.Background()
	for i, id := range []string{"00000000000000f1", "00000000000000f2", "00000000000000f3", "00000000000000f4", "00000000000000f5"} {
		r := addReady(t, h, id, start.AddDate(0, 0, -50+i), nil)
		if i < 2 {
			if err := os.Remove(filepath.Join(h.media, r.File)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for run, want := range []int{2, 1, 0} {
		if n, err := h.svc.RunArchive(ctx, nil); n != want || err != nil {
			t.Errorf("run %d archived %d, %v, want %d", run+1, n, err, want)
		}
	}
}

// A server that stopped after it moved a recording to the archive left the
// file on the server; it goes with the recording.
func TestAFileLeftByAMoveGoesWithItsRecording(t *testing.T) {
	folder := t.TempDir()
	h := newHarness(t, nil, func(s *Settings) {
		s.ArchiveTargetID, s.ArchiveAfterDays, s.ArchiveMode = "4", 30, ArchiveMove
	})
	h.svc.o.Target = func(context.Context, int64) (target.Settings, error) {
		return target.Settings{Kind: target.KindFolder, Path: folder}, nil
	}
	ctx := context.Background()
	r := addReady(t, h, "00000000000000f6", start.AddDate(0, 0, -50), nil)
	if n, err := h.svc.RunArchive(ctx, nil); n != 1 || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	local := filepath.Join(h.media, r.File)
	if err := os.WriteFile(local, []byte("left"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, _ = Get(ctx, h.db, r.ID)
	if err := h.svc.Remove(ctx, r); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(local); !os.IsNotExist(err) {
		t.Errorf("the file on the server outlived its recording: %v", err)
	}
}

// An S3 target opens without a connection. One that does not answer is
// asked once in a run, not once for each recording, so the others go.
func TestAnS3TargetThatDoesNotAnswerIsAskedOnce(t *testing.T) {
	h := newHarness(t, nil)
	asked := 0
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	h.svc.o.TargetOptions = target.Options{AllowLoopback: true, Timeout: time.Second}
	h.svc.o.Target = func(context.Context, int64) (target.Settings, error) {
		asked++
		return target.Settings{Kind: target.KindS3, Endpoint: "http://" + l.Addr().String(), Region: "eu", Bucket: "b", PathStyle: true,
			AccessKeyID: "k", SecretAccessKey: "s"}, nil
	}
	ctx := context.Background()
	past, later := start.Add(-2*time.Hour), start.Add(-time.Hour)
	for _, id := range []string{"0000000000000101", "0000000000000102", "0000000000000103"} {
		addReady(t, h, id, start.AddDate(0, 0, -50), &past)
		if _, err := h.db.Exec(ctx, `UPDATE recordings SET location = 'both', archive_target_id = 4, archive_name = ? WHERE id = ?`, id+".wav", id); err != nil {
			t.Fatal(err)
		}
	}
	addReady(t, h, "0000000000000104", start.AddDate(0, 0, -50), &later)
	if n, err := h.svc.RunRetention(ctx, nil); n != 1 || err != nil || asked != 1 {
		t.Errorf("deleted %d, %v, asked the target %d times", n, err, asked)
	}
}

func TestArchiveMovesOldRecordingsToTheTargetAndPlaysThemFromThere(t *testing.T) {
	archive := t.TempDir()
	h := newHarness(t, nil, func(s *Settings) {
		s.ArchiveTargetID, s.ArchiveAfterDays, s.ArchiveMode = "4", 30, ArchiveMove
	})
	h.svc.o.Target = func(_ context.Context, id int64) (target.Settings, error) {
		if id != 4 {
			return target.Settings{}, errors.New("no such target")
		}
		return target.Settings{Kind: target.KindFolder, Path: archive}, nil
	}
	old := addReady(t, h, "00000000000000b1", start.AddDate(0, 0, -40), nil)
	young := addReady(t, h, "00000000000000b2", start.AddDate(0, 0, -2), nil)
	n, err := h.svc.RunArchive(context.Background(), nil)
	if err != nil || n != 1 {
		t.Fatalf("archived %d, %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(archive, Dir, testServer, h.copied(old))); err != nil {
		t.Fatalf("not in the archive: %v", err)
	}
	if _, err := os.Stat(filepath.Join(h.media, old.File)); !os.IsNotExist(err) {
		t.Error("a moved recording stayed on the server")
	}
	moved, _ := Get(context.Background(), h.db, old.ID)
	if moved.Location != LocationArchive || moved.ArchivedAt == nil {
		t.Fatalf("row %+v", moved)
	}
	if y, _ := Get(context.Background(), h.db, young.ID); y.Location != LocationLocal {
		t.Errorf("a young recording was archived: %+v", y)
	}
	_, pcm := h.file(moved)
	if len(pcm) != 3 || pcm[2] != 300 {
		t.Errorf("played from the archive: %v", pcm)
	}
	if err := h.svc.Remove(context.Background(), moved); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(archive, Dir, testServer, h.copied(old))); !os.IsNotExist(err) {
		t.Error("deleting the recording left its archive copy")
	}
	// The archive's folder takes only recordings' names.
	ft, err := target.OpenFiles(context.Background(), target.Settings{Kind: target.KindFolder, Path: archive}, target.Options{}, Dir,
		regexp.MustCompile(`^[0-9a-f]{16}\.wav$`))
	if err != nil {
		t.Fatal(err)
	}
	if err := ft.Put(context.Background(), "../escape.wav", filepath.Join(h.media, young.File)); err == nil {
		t.Error("the archive took a name outside its pattern")
	}
}
