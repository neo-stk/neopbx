package recording

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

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
	if _, err := h.db.Exec(context.Background(), `INSERT INTO recordings (id, call_id, reason, started_at, state, file, size_bytes,
		channels, location, keep_until, created_at) VALUES (?, 'c9', 'rule', ?, 'ready', ?, 50, 1, 'local', ?, ?)`,
		id, store.TimeValue(started), rel, keepV, store.TimeValue(started)); err != nil {
		t.Fatal(err)
	}
	r, err := Get(context.Background(), h.db, id)
	if err != nil {
		t.Fatal(err)
	}
	return r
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
	if _, err := os.Stat(filepath.Join(archive, Dir, old.ID+".wav")); err != nil {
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
	if _, err := os.Stat(filepath.Join(archive, Dir, old.ID+".wav")); !os.IsNotExist(err) {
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
