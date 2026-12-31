package target

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
)

// checkEndpoint reads an S3 endpoint: https, or http when the admin
// allowed private networks for the target (a storage server in the
// office). No path, no user, no query.
func checkEndpoint(raw string, allowHTTP bool) (*url.URL, error) {
	u, err := ssrfguard.CheckURL(raw, allowHTTP)
	if err != nil {
		if strings.HasPrefix(strings.TrimSpace(raw), "http://") && !allowHTTP {
			return nil, errors.New("http only with allowed networks; use https")
		}
		return nil, errors.New("an https address is needed")
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
		return nil, errors.New("only scheme, host and port")
	}
	u.Path = ""
	return u, nil
}

// s3Target is a bucket of S3-compatible storage, signed with AWS
// Signature Version 4.
type s3Target struct {
	s      Settings
	base   *url.URL
	client *http.Client
	now    func() time.Time
	names  *regexp.Regexp
	// silence is how long a request may stand still (watch)
	silence time.Duration
	// single, part, tries, left and stopping are s3Single, s3Part, s3Tries,
	// s3Left and s3Stopping
	single, part   int64
	tries          []time.Duration
	left, stopping time.Duration
}

func openS3(s Settings, o Options) (Target, error) {
	u, err := checkEndpoint(s.Endpoint, len(s.AllowedNetworks) > 0 || o.AllowLoopback)
	if err != nil {
		return nil, bad("endpoint", err.Error())
	}
	pol, err := policy(s, o)
	if err != nil {
		return nil, err
	}
	dialer := pol.Dialer(o.Timeout)
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   o.Timeout,
		ResponseHeaderTimeout: maxSilence,
		MaxIdleConns:          2,
		IdleConnTimeout:       30 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("target: S3 answered with a redirect; check the region and the endpoint")
		},
	}
	return &s3Target{s: s, base: u, client: client, now: time.Now, silence: maxSilence,
		single: s3Single, part: s3Part, tries: s3Tries, left: s3Left, stopping: s3Stopping}, nil
}

// objectURL is the address of a key, path style or virtual-host style.
func (t *s3Target) objectURL(key string, query url.Values) *url.URL {
	u := *t.base
	escaped := escapePath(key)
	if t.s.PathStyle {
		u.Path = "/" + t.s.Bucket + "/" + key
		u.RawPath = "/" + t.s.Bucket + "/" + escaped
	} else {
		u.Host = t.s.Bucket + "." + u.Host
		u.Path = "/" + key
		u.RawPath = "/" + escaped
	}
	if key == "" {
		u.Path = strings.TrimSuffix(u.Path, "/") + "/"
		u.RawPath = strings.TrimSuffix(u.RawPath, "/") + "/"
		if !t.s.PathStyle {
			u.Path, u.RawPath = "/", "/"
		}
	}
	if query != nil {
		u.RawQuery = canonicalQuery(query)
	}
	return &u
}

func (t *s3Target) key(name string) string {
	if t.s.Prefix == "" {
		return name
	}
	return t.s.Prefix + "/" + name
}

// do signs and sends a request. body may be nil; payloadHash is its
// SHA-256 in hex.
func (t *s3Target) do(ctx context.Context, method string, u *url.URL, body io.Reader, size int64, payloadHash string) (*http.Response, error) {
	ctx, w := t.watch(ctx)
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		w.end()
		return nil, err
	}
	if body != nil {
		req.ContentLength = size
		req.Body = sentBody{req.Body, w}
	}
	sign(req, t.s.Region, t.s.AccessKeyID, t.s.SecretAccessKey, payloadHash, t.now())
	resp, err := t.client.Do(req)
	if err != nil {
		w.end()
		return nil, w.why(err)
	}
	resp.Body = answerBody{resp.Body, w}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		var e struct {
			Code    string `xml:"Code"`
			Message string `xml:"Message"`
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		_ = xml.Unmarshal(raw, &e)
		if e.Code == "" {
			e.Code = resp.Status
		}
		return nil, &S3Error{Status: resp.StatusCode, Code: e.Code, Message: e.Message}
	}
	return resp, nil
}

var errS3Silent = errors.New("the storage stopped answering")

// watch ends a request that stands still for t.silence: neither the client
// nor the callers of the archive limit how long a body takes.
func (t *s3Target) watch(ctx context.Context) (context.Context, *s3Watch) {
	ctx, cancel := context.WithCancelCause(ctx)
	w := &s3Watch{ctx: ctx, cancel: cancel, silence: t.silence}
	w.timer = time.AfterFunc(t.silence, func() { cancel(errS3Silent) })
	return ctx, w
}

type s3Watch struct {
	ctx     context.Context
	cancel  context.CancelCauseFunc
	timer   *time.Timer
	silence time.Duration
}

func (w *s3Watch) end() {
	w.timer.Stop()
	w.cancel(nil)
}

// why is errS3Silent when that ended the request, else err.
func (w *s3Watch) why(err error) error {
	if err != nil && err != io.EOF && context.Cause(w.ctx) == errS3Silent {
		return errS3Silent
	}
	return err
}

// sentBody is a request's body: each block the storage takes counts.
type sentBody struct {
	io.ReadCloser
	w *s3Watch
}

func (b sentBody) Read(p []byte) (int, error) {
	b.w.timer.Reset(b.w.silence)
	return b.ReadCloser.Read(p)
}

// answerBody is an answer's body. Only the time a Read waits counts, not the
// time the caller takes with what it read.
type answerBody struct {
	io.ReadCloser
	w *s3Watch
}

func (b answerBody) Read(p []byte) (int, error) {
	b.w.timer.Reset(b.w.silence)
	n, err := b.ReadCloser.Read(p)
	b.w.timer.Stop()
	return n, b.w.why(err)
}

func (b answerBody) Close() error {
	defer b.w.end()
	return b.ReadCloser.Close()
}

// S3Error is an error answer of the storage.
type S3Error struct {
	Status  int
	Code    string
	Message string
}

func (e *S3Error) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("S3 answered %d %s: %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("S3 answered %d %s", e.Status, e.Code)
}

// Is lets a missing object be os.ErrNotExist, as on the other targets.
func (e *S3Error) Is(err error) bool { return err == os.ErrNotExist && e.Code == "NoSuchKey" }

const emptyHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func (t *s3Target) Put(ctx context.Context, name, local string) error {
	if !validName(t.names, name) {
		return fmt.Errorf("target: %q is not a name this target takes", name)
	}
	f, err := os.Open(local)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() > t.single {
		t.dropLeftParts(ctx)
		return t.putParts(ctx, name, f, info.Size())
	}
	// The payload's hash goes into the signature, so the storage refuses
	// a body that changed on the way.
	h := sha256.New()
	if _, err := io.Copy(h, contextReader{ctx, f}); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	resp, err := t.do(ctx, http.MethodPut, t.objectURL(t.key(name), nil), contextReader{ctx, f}, info.Size(), hex.EncodeToString(h.Sum(nil)))
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.Body.Close()
}

// s3Object is an object in a list.
type s3Object struct {
	Key          string `xml:"Key"`
	Size         int64  `xml:"Size"`
	LastModified string `xml:"LastModified"`
	ETag         string `xml:"ETag"`
}

func (t *s3Target) List(ctx context.Context) ([]Object, error) {
	out := []Object{}
	prefix := ""
	if t.s.Prefix != "" {
		prefix = t.s.Prefix + "/"
	}
	token := ""
	for page := 0; page < 1000; page++ {
		q := url.Values{"list-type": {"2"}, "prefix": {prefix}}
		if token != "" {
			q.Set("continuation-token", token)
		}
		resp, err := t.do(ctx, http.MethodGet, t.objectURL("", q), nil, 0, emptyHash)
		if err != nil {
			return nil, err
		}
		var res struct {
			Contents              []s3Object `xml:"Contents"`
			IsTruncated           bool       `xml:"IsTruncated"`
			NextContinuationToken string     `xml:"NextContinuationToken"`
		}
		err = xml.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&res)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("read the list: %w", err)
		}
		for _, c := range res.Contents {
			name := strings.TrimPrefix(c.Key, prefix)
			if strings.Contains(name, "/") || !validName(t.names, name) {
				continue
			}
			at, _ := time.Parse(time.RFC3339, c.LastModified)
			out = append(out, Object{Name: name, SizeBytes: c.Size, ModifiedAt: at.UTC()})
		}
		if !res.IsTruncated || res.NextContinuationToken == "" {
			break
		}
		token = res.NextContinuationToken
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

func (t *s3Target) Get(ctx context.Context, name string, w io.Writer) error {
	if !validName(t.names, name) {
		return fmt.Errorf("target: %q is not a name this target takes", name)
	}
	resp, err := t.do(ctx, http.MethodGet, t.objectURL(t.key(name), nil), nil, 0, emptyHash)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, err = io.Copy(w, resp.Body)
	return err
}

func (t *s3Target) Delete(ctx context.Context, name string) error {
	if !validName(t.names, name) {
		return fmt.Errorf("target: %q is not a name this target takes", name)
	}
	resp, err := t.do(ctx, http.MethodDelete, t.objectURL(t.key(name), nil), nil, 0, emptyHash)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// Has asks for the list, which a missing bucket fails; the answer to a
// question for the one object does not tell a missing one from a right the
// key lacks.
func (t *s3Target) Has(ctx context.Context, name string) (int64, bool, error) {
	o, err := t.object(ctx, t.key(name))
	return o.Size, o.Key != "", err
}

// object is what the storage says of a key, zero when it is not there.
func (t *s3Target) object(ctx context.Context, key string) (s3Object, error) {
	c, err := t.first(ctx, key, 1)
	if err != nil || len(c) == 0 || c[0].Key != key {
		return s3Object{}, err
	}
	return c[0], nil
}

// Holds does not count the object of the folder itself, which the consoles of
// storages make with an empty folder.
func (t *s3Target) Holds(ctx context.Context) (bool, error) {
	prefix := t.key("")
	c, err := t.first(ctx, prefix, 2)
	return slices.ContainsFunc(c, func(o s3Object) bool { return o.Key != prefix }), err
}

// first is the first n objects whose key begins with prefix. The list is
// sorted, so a key that is there comes before those it begins.
func (t *s3Target) first(ctx context.Context, prefix string, n int) ([]s3Object, error) {
	resp, err := t.do(ctx, http.MethodGet, t.objectURL("", url.Values{"list-type": {"2"}, "prefix": {prefix}, "max-keys": {strconv.Itoa(n)}}), nil, 0, emptyHash)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var res struct {
		Contents []s3Object `xml:"Contents"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&res); err != nil {
		return nil, fmt.Errorf("read the list: %w", err)
	}
	return res.Contents, nil
}

func (t *s3Target) Mark(ctx context.Context) error {
	sum := sha256.Sum256([]byte(markerText))
	resp, err := t.do(ctx, http.MethodPut, t.objectURL(t.key(Marker), nil), strings.NewReader(markerText), int64(len(markerText)), hex.EncodeToString(sum[:]))
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func (t *s3Target) Close() error {
	t.client.CloseIdleConnections()
	return nil
}

// sign adds AWS Signature Version 4 headers to req for the service s3:
// x-amz-date, x-amz-content-sha256 and Authorization. Every header the
// request has at this point is signed.
func sign(req *http.Request, region, accessKey, secretKey, payloadHash string, now time.Time) {
	now = now.UTC()
	amzDate := now.Format("20060102T150405Z")
	day := now.Format("20060102")
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	host := req.URL.Host
	if req.Host != "" {
		host = req.Host
	}

	names := []string{"host"}
	values := map[string]string{"host": host}
	for k, v := range req.Header {
		lk := strings.ToLower(k)
		if lk == "authorization" || lk == "user-agent" || lk == "content-length" {
			continue
		}
		names = append(names, lk)
		trimmed := make([]string, len(v))
		for i, s := range v {
			trimmed[i] = strings.Join(strings.Fields(s), " ")
		}
		values[lk] = strings.Join(trimmed, ",")
	}
	sort.Strings(names)
	var canonHeaders strings.Builder
	for _, n := range names {
		canonHeaders.WriteString(n + ":" + values[n] + "\n")
	}
	signed := strings.Join(names, ";")
	canonPath := req.URL.EscapedPath()
	if canonPath == "" {
		canonPath = "/"
	}
	canonical := strings.Join([]string{
		req.Method, canonPath, canonicalQuery(req.URL.Query()), canonHeaders.String(), signed, payloadHash,
	}, "\n")
	scope := day + "/" + region + "/s3/aws4_request"
	sum := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(sum[:])
	key := hmacSHA256([]byte("AWS4"+secretKey), day)
	key = hmacSHA256(key, region)
	key = hmacSHA256(key, "s3")
	key = hmacSHA256(key, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(key, toSign))
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+accessKey+"/"+scope+
		", SignedHeaders="+signed+", Signature="+signature)
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// canonicalQuery is the query in SigV4's form: keys sorted, every key and
// value escaped the URI way (space as %20).
func canonicalQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vals := append([]string{}, q[k]...)
		sort.Strings(vals)
		for _, v := range vals {
			parts = append(parts, uriEscape(k, true)+"="+uriEscape(v, true))
		}
	}
	return strings.Join(parts, "&")
}

// escapePath escapes an object key for the path, keeping the slashes.
func escapePath(key string) string { return uriEscape(key, false) }

// uriEscape escapes everything but A-Z a-z 0-9 - . _ ~ (and / when
// slash is false), as SigV4 asks.
func uriEscape(s string, slash bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '.', c == '_', c == '~':
			b.WriteByte(c)
		case c == '/' && !slash:
			b.WriteByte(c)
		default:
			b.WriteString("%" + strings.ToUpper(strconv.FormatInt(int64(c)|0x100, 16)[1:]))
		}
	}
	return b.String()
}
