package chat

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 200, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestTypeOfTakesOnlyFilesWhoseContentMatchesTheirName(t *testing.T) {
	pic := pngOf(t, 3, 2)
	zipHead := []byte("PK\x03\x04\x14\x00\x06\x00rest of an office file")
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"photo.PNG", pic, "image/png"},
		{"notes.txt", []byte("Hello, Grüße"), "text/plain; charset=utf-8"},
		{"list.csv", []byte("a;b\n1;2\n"), "text/csv; charset=utf-8"},
		{"offer.docx", zipHead, "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
		{"old.doc", append(append([]byte{}, oleMagic...), 1, 2, 3), "application/msword"},
		{"manual.pdf", []byte("%PDF-1.7\n..."), "application/pdf"},
	}
	for _, c := range cases {
		got, err := TypeOf(c.name, c.data)
		if err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.name, got, err, c.want)
		}
	}
	for name, data := range map[string][]byte{
		"logo.svg":     []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"page.html":    []byte("<html><script>alert(1)</script></html>"),
		"fake.png":     []byte("<html>not a picture</html>"),
		"tool.exe":     []byte("MZ\x90\x00"),
		"binary.txt":   {0, 1, 2, 3, 0xff},
		"empty.pdf":    {},
		"script.docx":  []byte("#!/bin/sh\nrm -rf /\n"),
		"no extension": pic,
	} {
		if _, err := TypeOf(name, data); !errors.Is(err, ErrFileType) {
			t.Errorf("%s was taken: %v", name, err)
		}
	}
}

type fakeScanner struct {
	infected bool
	err      error
}

func (f fakeScanner) Scan(context.Context, []byte) (bool, string, error) {
	return f.infected, "Eicar-Test-Signature", f.err
}

func TestUploadsAreCheckedKeptAndOnlyTheirReadersOpenThem(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		ada, ben, carl := w.account("ada", w.main, "user"), w.account("ben", w.main, "user"), w.account("carl", w.main, "user")
		av, bv, cv := w.viewer(ada), w.viewer(ben), w.viewer(carl)
		f := must(w.s.Upload(w.ctx, av, act, "../../etc/photo.png", pngOf(t, 4, 3)))
		if f.Name != "photo.png" || f.MediaType != "image/png" || f.Width == nil || *f.Width != 4 || *f.Height != 3 {
			t.Errorf("the upload %+v", f)
		}
		// Before a message takes it, only its uploader opens it.
		if _, err := w.s.ReadFile(w.ctx, bv, mustID(f.ID)); !errors.Is(err, ErrFileNotFound) {
			t.Errorf("ben opens ada's upload: %v", err)
		}
		c, _, _ := w.s.Create(w.ctx, av, act, CreateInput{Kind: KindDirect, AccountID: idText(ben)})
		m := must(w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{FileIDs: []string{f.ID}}))
		if len(m.Attachments) != 1 || m.Attachments[0].URL != "/api/chat/files/"+f.ID {
			t.Errorf("the message's files %+v", m.Attachments)
		}
		if got := must(w.s.ReadFile(w.ctx, bv, mustID(f.ID))); got.MediaType != "image/png" || len(got.Data) == 0 {
			t.Errorf("ben opens the file: %+v", got.MediaType)
		}
		if _, err := w.s.ReadFile(w.ctx, cv, mustID(f.ID)); !errors.Is(err, ErrFileNotFound) {
			t.Errorf("carl opens it: %v", err)
		}
		// A file goes into one message only, and only its uploader sends it.
		if _, err := w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{FileIDs: []string{f.ID}}); !errors.Is(err, ErrAttachmentInvalid) {
			t.Errorf("the same file twice: %v", err)
		}
		other := must(w.s.Upload(w.ctx, bv, act, "b.txt", []byte("hello")))
		if _, err := w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{FileIDs: []string{other.ID}}); !errors.Is(err, ErrAttachmentInvalid) {
			t.Errorf("someone else's upload: %v", err)
		}
		// Size, type and the scanner.
		w.tx(func(tx *store.Tx) error {
			st := DefaultSettings()
			st.MaxFileBytes = 2048
			return WriteSettings(w.ctx, tx, st, w.clock.now())
		})
		if _, err := w.s.Upload(w.ctx, av, act, "big.txt", bytes.Repeat([]byte("a"), 2049)); !errors.Is(err, ErrFileTooLarge) {
			t.Errorf("a file above the limit: %v", err)
		}
		w.s.o.Scanner = fakeScanner{infected: true}
		if _, err := w.s.Upload(w.ctx, av, act, "eicar.txt", []byte("X5O!P%@AP")); !errors.Is(err, ErrFileInfected) {
			t.Errorf("an infected file: %v", err)
		}
		w.s.o.Scanner = fakeScanner{err: errors.New("clamd is down")}
		if _, err := w.s.Upload(w.ctx, av, act, "a.txt", []byte("fine")); !errors.Is(err, ErrScanFailed) {
			t.Errorf("a scanner that fails: %v", err)
		}
		w.s.o.Scanner = fakeScanner{}
		clean := must(w.s.Upload(w.ctx, av, act, "a.txt", []byte("fine")))
		var scan string
		if err := db.QueryRow(w.ctx, `SELECT scan FROM chat_files WHERE id = ?`, mustID(clean.ID)).Scan(&scan); err != nil || scan != "clean" {
			t.Errorf("the scan of a clean file: %q %v", scan, err)
		}
		// Unused uploads are swept after a day, with their file.
		var token string
		if err := db.QueryRow(w.ctx, `SELECT token FROM chat_files WHERE id = ?`, mustID(clean.ID)).Scan(&token); err != nil {
			t.Fatal(err)
		}
		w.clock.add(UnusedFileAge + time.Minute)
		if n := must(w.s.SweepFiles(w.ctx)); n != 2 {
			t.Errorf("swept %d, want the two unused uploads", n)
		}
		if _, err := os.Stat(w.s.filePath(token)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the swept file is still there: %v", err)
		}
		if _, err := w.s.ReadFile(w.ctx, bv, mustID(f.ID)); err != nil {
			t.Errorf("the sent file was swept: %v", err)
		}
		// Deleting the message removes its file.
		must(w.s.DeleteMessage(w.ctx, av, act, mustID(m.ID)))
		if _, err := w.s.ReadFile(w.ctx, av, mustID(f.ID)); !errors.Is(err, ErrFileNotFound) {
			t.Errorf("the file of a deleted message: %v", err)
		}
	})
}

// fakeClamd answers one INSTREAM like clamd does: FOUND when the stream
// holds the EICAR marker.
func fakeClamd(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				cmd := make([]byte, 10)
				if _, err := io.ReadFull(c, cmd); err != nil || string(cmd) != "zINSTREAM\x00" {
					return
				}
				var data []byte
				for {
					size := make([]byte, 4)
					if _, err := io.ReadFull(c, size); err != nil {
						return
					}
					n := binary.BigEndian.Uint32(size)
					if n == 0 {
						break
					}
					chunk := make([]byte, n)
					if _, err := io.ReadFull(c, chunk); err != nil {
						return
					}
					data = append(data, chunk...)
				}
				if bytes.Contains(data, []byte("EICAR")) {
					_, _ = c.Write([]byte("stream: Eicar-Signature FOUND\x00"))
					return
				}
				_, _ = c.Write([]byte("stream: OK\x00"))
			}(conn)
		}
	}()
	return l.Addr().String()
}

func TestClamdSpeaksINSTREAM(t *testing.T) {
	c := Clamd{Address: fakeClamd(t), Timeout: 5 * time.Second}
	infected, sig, err := c.Scan(context.Background(), append(bytes.Repeat([]byte("x"), 200<<10), []byte("EICAR")...))
	if err != nil || !infected || sig != "Eicar-Signature" {
		t.Errorf("an infected stream across chunks: %v %q %v", infected, sig, err)
	}
	infected, _, err = c.Scan(context.Background(), []byte("hello"))
	if err != nil || infected {
		t.Errorf("a clean stream: %v %v", infected, err)
	}
	if _, _, err := (Clamd{Address: "127.0.0.1:1"}).Scan(context.Background(), []byte("x")); err == nil {
		t.Error("a clamd that is not there answered")
	}
}

func TestWebPSizeReadsTheCanvas(t *testing.T) {
	b := make([]byte, 30)
	copy(b, "RIFF\x00\x00\x00\x00WEBPVP8X")
	// canvas 640 x 480, stored minus one in 24 bits each
	b[24], b[25], b[26] = 0x7f, 0x02, 0
	b[27], b[28], b[29] = 0xdf, 0x01, 0
	w, h := webpSize(b)
	if w == nil || *w != 640 || *h != 480 {
		t.Errorf("the size %v %v", w, h)
	}
}
