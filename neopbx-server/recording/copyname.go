package recording

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"regexp"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
)

// The copy of a recording counts only as the file the server archived (#2926).
// While the database has the recording it is compared with the size and the
// SHA-256 there. After a restore that does not know it the name of the copy
// says it: <id>-<code>.wav, where the code is made of the server's id, the
// recording's id, the size and the SHA-256 with a key from the server's
// secret. For copies from before the name had it, SharedCopiesFile has the
// size and the SHA-256.

// ErrCopyChanged: the copy in the archive is not the file that was archived.
var ErrCopyChanged = errors.New("recording: the copy in the archive is not the file that was archived")

// copyNames is what the copies on a target are called, with the code or from
// before it.
var copyNames = regexp.MustCompile(`^[0-9a-f]{16}(-[0-9a-f]{64})?\.wav(\.enc)?$`)

// proof is what a recording's file has to be. A size of 0 is nothing known.
type proof struct {
	size int64
	sum  string
}

func (p proof) is(size int64, sum string) bool {
	return p.size > 0 && p.size == size && len(p.sum) == 2*sha256.Size && p.sum == sum
}

// mac signs parts with a key of its own purpose from the server's secret.
func (s *Service) mac(purpose string, parts ...string) string {
	key := hmac.New(sha256.New, []byte(s.o.Secret))
	key.Write([]byte(purpose))
	mac := hmac.New(sha256.New, key.Sum(nil))
	mac.Write([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(mac.Sum(nil))
}

// copyName names the copy of the recording's file (<id>.wav or <id>.wav.enc)
// of the server with this size and SHA-256.
func (s *Service) copyName(server, file string, p proof) string {
	id, ext, _ := strings.Cut(file, ".")
	return id + "-" + s.mac("neopbx recording copy name v1", server, file, fmt.Sprint(p.size), p.sum) + "." + ext
}

// localName is the file a copy with this name was made of, code whether the
// name has the code.
func localName(name string) (file string, code bool) {
	base, ext, _ := strings.Cut(name, ".")
	id, _, code := strings.Cut(base, "-")
	return id + "." + ext, code
}

// named reports whether the copy's name says that it is a file of this size and
// SHA-256.
func (s *Service) named(server, name string, p proof) bool {
	file, code := localName(name)
	return code && p.size > 0 && hmac.Equal([]byte(name), []byte(s.copyName(server, file, p)))
}

// sumWriter passes on up to max bytes and sums them up.
type sumWriter struct {
	w   io.Writer
	h   hash.Hash
	n   int64
	max int64
}

func (s *sumWriter) Write(p []byte) (int, error) {
	if s.n+int64(len(p)) > s.max {
		return 0, ErrCopyChanged
	}
	n, err := s.w.Write(p)
	s.h.Write(p[:n])
	s.n += int64(n)
	return n, err
}

// getCopy reads the copy name from t into w and answers what it is. One with
// more than max bytes is ErrCopyChanged.
func getCopy(ctx context.Context, t target.Target, name string, max int64, w io.Writer) (proof, error) {
	sum := &sumWriter{w: w, h: sha256.New(), max: max}
	if err := t.Get(ctx, name, sum); err != nil {
		return proof{}, err
	}
	return proof{sum.n, hex.EncodeToString(sum.h.Sum(nil))}, nil
}
