package livechat

import (
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// What a visitor's upload may send before its token's session is
// accepted: tokenBytes, part headers included, within TokenWait. The token
// part takes a few hundred bytes.
const tokenBytes = 8 << 10

// TokenWait is how long the token part of an upload may take. Tests
// shorten it.
var TokenWait = 5 * time.Second

// uploadRate is the slowest line an upload is read for: once the file may
// come, the bytes read must keep up with it after uploadGrace, and the
// whole read may take uploadTime.
const uploadRate = 128 << 10

// uploadGrace is how long a file may come slower than uploadRate at first.
const uploadGrace = 15 * time.Second

// uploadTime is how long reading an upload of n bytes may take: the grace
// and the time n needs at uploadRate, at most 5 minutes.
func uploadTime(n int64) time.Duration {
	d := uploadGrace + time.Duration(n/uploadRate)*time.Second
	return min(d, 5*time.Minute)
}

var (
	// errTokenTooLarge: the request sent more than tokenBytes before its
	// session was accepted.
	errTokenTooLarge = errors.New("livechat: the upload's form before the file is too large")
	// errBodyTooLarge: the body is longer than the chat's file and form.
	errBodyTooLarge = errors.New("livechat: the upload is too large")
	// errTooSlow: the file came slower than uploadRate.
	errTooSlow = errors.New("livechat: the upload is too slow")
)

// visitorBody reads a visitor's upload: at most a few bytes until open,
// then up to the whole limit, as fast as uploadRate after uploadGrace.
type visitorBody struct {
	r     io.Reader
	left  int64
	over  error
	now   func() time.Time
	paced bool
	start time.Time
	read  int64
	used  int64
}

func newVisitorBody(r io.Reader, before int64, now func() time.Time) *visitorBody {
	return &visitorBody{r: r, left: before, over: errTokenTooLarge, now: now}
}

// open lets the rest of the body come, up to limit bytes in all, at
// uploadRate from now.
func (b *visitorBody) open(limit int64) {
	b.left, b.over = max(limit-b.used, 0), errBodyTooLarge
	b.paced, b.start, b.read = true, b.now(), 0
}

func (b *visitorBody) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, b.over
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.r.Read(p)
	b.left -= int64(n)
	b.used += int64(n)
	if b.paced {
		b.read += int64(n)
		if late := b.now().Sub(b.start) - uploadGrace; late > 0 && float64(b.read) < late.Seconds()*uploadRate {
			return n, errTooSlow
		}
	}
	return n, err
}

// readError is the refusal of a body that could not be read: too large,
// too slow, else not a form the widget sends.
func readError(err error) error {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge), errors.Is(err, errBodyTooLarge), errors.Is(err, errTokenTooLarge):
		return widget.ErrBodyTooLarge
	case errors.Is(err, errTooSlow), errors.Is(err, os.ErrDeadlineExceeded):
		return widget.ErrFilesTooSlow
	}
	return widget.ErrBodyInvalid
}
