package target

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// S3 takes at most 5 GB in one request, and one that breaks off begins anew. So
// a file larger than single goes in parts (S3's multipart upload): each is read
// from the disk as it is sent, checked by its SHA-256 and tried again on its
// own, and the object appears once the last one is there.
const (
	s3Single = 512 << 20
	// s3Part is the size of a part. Storages take 5 MB to 5 GB, all but the
	// last of one size, and s3MaxParts of them.
	s3Part     = 64 << 20
	s3MaxParts = 10_000
	// s3Left is how long an upload may stand without a new part before it
	// counts as left behind by a server that stopped: a part that stands still
	// ends after maxSilence, and its tries within minutes.
	s3Left = 24 * time.Hour
	// s3Stopping is how long the parts of an upload take to go at most once the
	// server stops. An update waits for its end.
	s3Stopping = 5 * time.Second
)

// s3Tries are the waits before a request of an upload in parts is sent again.
var s3Tries = []time.Duration{time.Second, 5 * time.Second, 20 * time.Second, time.Minute, 2 * time.Minute}

// partSize is the size of the parts of a file: part, or larger for one that
// would need too many.
func partSize(size, part int64) int64 {
	for size > part*s3MaxParts {
		part *= 2
	}
	return part
}

// passes reports whether a request may work when it is sent again: the
// connection broke, or the storage is busy.
func passes(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	var e *S3Error
	if !errors.As(err, &e) {
		// A file here that does not read stays so, and an address too
		var p *os.PathError
		return !errors.As(err, &p) && !errors.Is(err, ssrfguard.ErrBlocked)
	}
	return e.Status >= 500 || e.Status == http.StatusTooManyRequests || e.Status == http.StatusRequestTimeout ||
		e.Code == "RequestTimeout" || e.Code == "SlowDown" || e.Code == "InternalError" || e.Code == "ServiceUnavailable"
}

// again runs f until it works, fails for good or was tried often enough.
func (t *s3Target) again(ctx context.Context, f func() error) error {
	for i := 0; ; i++ {
		err := f()
		if i == len(t.tries) || !passes(ctx, err) {
			return err
		}
		wait := time.NewTimer(t.tries[i])
		select {
		case <-ctx.Done():
			wait.Stop()
			return ctx.Err()
		case <-wait.C:
		}
	}
}

// ask sends a request with a small body and reads its answer into out, which
// may be nil. S3 answers some requests with 200 first and the error after it.
func (t *s3Target) ask(ctx context.Context, method string, u *url.URL, body []byte, out any) error {
	sum := sha256.Sum256(body)
	var r io.Reader
	if len(body) > 0 {
		r = bytes.NewReader(body)
	}
	resp, err := t.do(ctx, method, u, r, int64(len(body)), hex.EncodeToString(sum[:]))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	var e struct {
		XMLName xml.Name `xml:"Error"`
		Code    string   `xml:"Code"`
		Message string   `xml:"Message"`
	}
	if xml.Unmarshal(raw, &e) == nil && e.XMLName.Local == "Error" {
		return &S3Error{Status: resp.StatusCode, Code: e.Code, Message: e.Message}
	}
	if out == nil {
		return nil
	}
	if err := xml.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("read the storage's answer: %w", err)
	}
	return nil
}

type s3Sent struct {
	PartNumber int    `xml:"PartNumber"`
	ETag       string `xml:"ETag"`
}

// putParts sends a file in parts. When it does not work, the parts that are
// there go: the storage keeps them, and bills them, without showing them.
func (t *s3Target) putParts(ctx context.Context, name string, f *os.File, size int64) error {
	key := t.key(name)
	before, berr := t.object(ctx, key)
	var begun struct {
		UploadID string `xml:"UploadId"`
	}
	err := t.again(ctx, func() error {
		return t.ask(ctx, http.MethodPost, t.objectURL(key, url.Values{"uploads": {""}}), nil, &begun)
	})
	if err == nil && begun.UploadID == "" {
		err = errors.New("the storage gave the upload no id")
	}
	if err != nil {
		return fmt.Errorf("begin the upload in parts, which files over %d MB need: %w", t.single>>20, err)
	}
	upload := func(more url.Values) *url.URL {
		q := url.Values{"uploadId": {begun.UploadID}}
		for k, v := range more {
			q[k] = v
		}
		return t.objectURL(key, q)
	}
	err = t.sendParts(ctx, f, size, upload, func() bool {
		// By what the storage says of the object, as its clock may differ
		now, err := t.object(ctx, key)
		return berr == nil && err == nil && now.Key == key && now.Size == size && now != before
	})
	if err == nil {
		return nil
	}
	// Also when the server stops, whose end waits for this: a storage that does
	// not answer gets little time then, and the next upload in parts tries again
	gone, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(t.stopping, cancel) })()
	var e *S3Error
	aerr := t.ask(gone, http.MethodDelete, upload(nil), nil, nil)
	if aerr != nil && !(errors.As(aerr, &e) && e.Code == "NoSuchUpload") {
		return fmt.Errorf("%w. The parts that were sent stay on the storage: %w", err, aerr)
	}
	return err
}

// sendParts sends the parts and has the storage put them together. there says
// whether the object of this upload is there.
func (t *s3Target) sendParts(ctx context.Context, f *os.File, size int64, upload func(url.Values) *url.URL, there func() bool) error {
	part := partSize(size, t.part)
	count := int((size + part - 1) / part)
	done := struct {
		XMLName xml.Name `xml:"CompleteMultipartUpload"`
		Parts   []s3Sent `xml:"Part"`
	}{Parts: make([]s3Sent, 0, count)}
	for n := 1; n <= count; n++ {
		at := int64(n-1) * part
		length := min(part, size-at)
		h := sha256.New()
		if _, err := io.Copy(h, contextReader{ctx, io.NewSectionReader(f, at, length)}); err != nil {
			return err
		}
		sum, etag := hex.EncodeToString(h.Sum(nil)), ""
		err := t.again(ctx, func() error {
			resp, err := t.do(ctx, http.MethodPut, upload(url.Values{"partNumber": {strconv.Itoa(n)}}),
				contextReader{ctx, io.NewSectionReader(f, at, length)}, length, sum)
			if err != nil {
				return err
			}
			etag = resp.Header.Get("ETag")
			_, _ = io.Copy(io.Discard, resp.Body)
			return resp.Body.Close()
		})
		if err != nil {
			return fmt.Errorf("part %d of %d: %w", n, count, err)
		}
		done.Parts = append(done.Parts, s3Sent{n, etag})
	}
	body, err := xml.Marshal(done)
	if err != nil {
		return err
	}
	tries := 0
	err = t.again(ctx, func() error {
		tries++
		err := t.ask(ctx, http.MethodPost, upload(nil), body, nil)
		var e *S3Error
		if tries > 1 && errors.As(err, &e) && e.Code == "NoSuchUpload" {
			// The try before may have put it together, and its answer got lost
			if there() {
				return nil
			}
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("put the %d parts together: %w", count, err)
	}
	return nil
}

// dropLeftParts removes uploads of this target's files that a server which
// stopped left behind. Other servers may write here too: one that got a part
// within s3Left is theirs and goes on. A key that may not look, or not remove,
// holds nothing up.
func (t *s3Target) dropLeftParts(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	prefix := t.key("")
	var open struct {
		Uploads []struct {
			Key       string    `xml:"Key"`
			UploadID  string    `xml:"UploadId"`
			Initiated time.Time `xml:"Initiated"`
		} `xml:"Upload"`
	}
	if err := t.ask(ctx, http.MethodGet, t.objectURL("", url.Values{"uploads": {""}, "prefix": {prefix}}), nil, &open); err != nil {
		logging.Logf("backup", "WARN: look for parts of uploads that broke off: %v", err)
		return
	}
	old := t.now().Add(-t.left)
	for _, u := range open.Uploads {
		if name := strings.TrimPrefix(u.Key, prefix); strings.Contains(name, "/") || !validName(t.names, name) || u.Initiated.IsZero() || u.Initiated.After(old) {
			continue
		}
		q := url.Values{"uploadId": {u.UploadID}}
		if at, err := t.lastPart(ctx, u.Key, q); err != nil || at.After(old) {
			continue
		}
		if err := t.ask(ctx, http.MethodDelete, t.objectURL(u.Key, q), nil, nil); err != nil {
			logging.Logf("backup", "WARN: remove the parts of the upload of %s that broke off: %v", u.Key, err)
			continue
		}
		logging.Logf("backup", "Removed the parts of the upload of %s that broke off", u.Key)
	}
}

// lastPart is when the newest part of an upload came, zero without any. Parts
// without a time are an error: nobody can say whether the upload goes on.
func (t *s3Target) lastPart(ctx context.Context, key string, upload url.Values) (time.Time, error) {
	var last time.Time
	marker := ""
	for range s3MaxParts/1000 + 1 {
		q := url.Values{"uploadId": upload["uploadId"]}
		if marker != "" {
			q.Set("part-number-marker", marker)
		}
		var res struct {
			Parts []struct {
				LastModified time.Time `xml:"LastModified"`
			} `xml:"Part"`
			IsTruncated bool   `xml:"IsTruncated"`
			Next        string `xml:"NextPartNumberMarker"`
		}
		if err := t.ask(ctx, http.MethodGet, t.objectURL(key, q), nil, &res); err != nil {
			return last, err
		}
		for _, p := range res.Parts {
			if p.LastModified.IsZero() {
				return last, errors.New("the storage does not say when a part came")
			}
			if p.LastModified.After(last) {
				last = p.LastModified
			}
		}
		if !res.IsTruncated || res.Next == "" || res.Next == marker {
			break
		}
		marker = res.Next
	}
	return last, nil
}
