package livechat

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// The public routes are what the widget's script on a company's website
// calls. They face anyone and are written for it:
//
//   - each names its widget by its public key, and a call from a page
//     answers only an Origin the widget lists (403 otherwise; the answer
//     carries no CORS header, so the page cannot read it);
//   - requests are "simple" in the sense of CORS (POST with a text/plain
//     body, no custom header), so no preflight; the body is JSON of at
//     most MaxBody bytes, and unknown members are refused; a visitor's
//     file comes as multipart/form-data, also a simple request (files);
//   - they carry no cookie and set none; the visitor's token travels in
//     the body;
//   - every address may make PublicPerMinute requests a minute to all of
//     them together, and the widget's own limits count on top;
//   - the pipeline's server-wide address list runs before any of this
//     (docs/security.md), and department visitor blocks refuse requests
//     to that department's widgets before returning CORS headers.

// The public paths.
const (
	PublicPrefix = "/widget/v1/"
	ScriptPath   = PublicPrefix + "widget.js"
	CallPath     = PublicPrefix + "call.js"
)

// MaxBody is the largest body a public route reads.
const MaxBody = 16 << 10

// PublicPerMinute is how many public requests one address may make a
// minute.
const PublicPerMinute = 240

type public struct {
	d *kit.Deps
	s *widget.Service

	mu     sync.Mutex
	assets map[string]asset
}

// asset is a file of the widget; gz is it compressed, since a website's
// visitor loads it on every first page and no proxy may stand in between.
type asset struct {
	body  []byte
	gz    []byte
	etag  string
	ctype string
}

func registerPublic(d *kit.Deps, s *widget.Service) {
	p := &public{d: d, s: s, assets: map[string]asset{}}
	limit := limits.New(limits.Config{Name: "widget", WindowMs: 60_000, Max: PublicPerMinute,
		Key: func(r *http.Request) string { return limits.AddressKey(kit.ClientIP(r)) }})
	lim := limit.Middleware
	mark := kit.MachineCall
	d.Router.Get(ScriptPath, p.file("widget.js"), lim)
	d.Router.Get(CallPath, p.file("call.js"), lim)
	d.Router.Get(PublicPrefix+"font.css", p.file("font.css"), lim)
	d.Router.Get(PublicPrefix+"lang/{code}", p.lang, lim)
	d.Router.Get(PublicPrefix+"font/{part}", p.font, lim)
	d.Router.Get(PublicPrefix+"w/{key}/config", p.config, lim)
	d.Router.Get(PublicPrefix+"w/{key}/icon", p.icon, lim)
	d.Router.Post(PublicPrefix+"w/{key}/picture", p.picture, mark, lim)
	d.Router.Post(PublicPrefix+"w/{key}/challenge", p.challenge, mark, lim)
	d.Router.Post(PublicPrefix+"w/{key}/sessions", p.start, mark, lim)
	d.Router.Post(PublicPrefix+"w/{key}/poll", p.poll, mark, lim)
	d.Router.Post(PublicPrefix+"w/{key}/messages", p.send, mark, lim)
	d.Router.Post(PublicPrefix+"w/{key}/files", p.upload, mark, lim)
	d.Router.Post(PublicPrefix+"w/{key}/end", p.end, mark, lim)
	d.Router.Post(PublicPrefix+"w/{key}/rating", p.rate, mark, lim)
	d.Router.Post(PublicPrefix+"w/{key}/transcript", p.transcript, mark, lim)
	d.Router.Post(PublicPrefix+"w/{key}/offline", p.offline, mark, lim)
	d.Router.Post(PublicPrefix+"w/{key}/call", p.call, mark, lim)
}

// headers are the answer headers of every public route: no cache, other
// sites may load the answer, and no cookie.
func headers(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	h.Del("Set-Cookie")
}

// allowOrigin lets the page of an origin the widget lists read the answer.
func allowOrigin(w http.ResponseWriter, r *http.Request, x widget.Widget) {
	h := w.Header()
	h.Add("Vary", "Origin")
	if o := r.Header.Get("Origin"); x.AllowsOrigin(o) {
		h.Set("Access-Control-Allow-Origin", o)
	}
}

func (p *public) visitor(r *http.Request) widget.Visitor {
	return widget.Visitor{Address: kit.ClientIP(r), UserAgent: r.UserAgent()}
}

// widgetOf reads the widget of the path's key for the request's origin and
// refuses addresses blocked in the widget's department before setting CORS
// headers.
func (p *public) widgetOf(w http.ResponseWriter, r *http.Request) (widget.Widget, bool) {
	headers(w)
	x, err := p.s.Public(r.Context(), r.PathValue("key"), r.Header.Get("Origin"))
	if err != nil {
		fail(w, r, "widget", err)
		return x, false
	}
	dept, _ := widget.ParseID(x.DepartmentID)
	blocked, err := p.s.IsBlocked(r.Context(), dept, kit.ClientIP(r))
	if err != nil {
		routeutil.Internal(w, r, "check block", err)
		return x, false
	}
	if blocked {
		fail(w, r, "widget", widget.ErrBlocked)
		return x, false
	}
	allowOrigin(w, r, x)
	return x, true
}

// read decodes the body: JSON as text/plain or application/json, at most
// MaxBody bytes, no unknown members.
func read(w http.ResponseWriter, r *http.Request, v any) bool {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "text/plain" && mt != "application/json" {
		routeutil.Fail(w, r, http.StatusUnsupportedMediaType, "api_errors.widget_body_invalid", "widget_body_invalid")
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, MaxBody+1))
	if err != nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.widget_body_invalid", "widget_body_invalid")
		return false
	}
	if len(raw) > MaxBody {
		routeutil.Fail(w, r, http.StatusRequestEntityTooLarge, "api_errors.widget_body_too_large", "widget_body_too_large")
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil || dec.More() {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.widget_body_invalid", "widget_body_invalid")
		return false
	}
	return true
}

// session reads the session of a token for a widget.
func (p *public) session(w http.ResponseWriter, r *http.Request, x widget.Widget, token string) (widget.Session, bool) {
	sess, err := p.s.VisitorSession(r.Context(), x, token)
	if err != nil {
		fail(w, r, "session", err)
		return sess, false
	}
	return sess, true
}

func (p *public) config(w http.ResponseWriter, r *http.Request) {
	x, ok := p.widgetOf(w, r)
	if !ok {
		return
	}
	kit.OK(w, r, p.s.Config(r.Context(), x, kit.ClientIP(r), r.URL.Query().Get("lang")))
}

func (p *public) challenge(w http.ResponseWriter, r *http.Request) {
	x, ok := p.widgetOf(w, r)
	if !ok {
		return
	}
	c, err := p.s.Challenge(r.Context(), x)
	if err != nil {
		routeutil.Internal(w, r, "challenge", err)
		return
	}
	kit.OK(w, r, c)
}

// StartAnswer is the answer to a new session: the token for the next
// requests, which is all the widget keeps.
type StartAnswer struct {
	Token   string `json:"token"`
	Waiting bool   `json:"waiting"`
}

func (p *public) start(w http.ResponseWriter, r *http.Request) {
	x, ok := p.widgetOf(w, r)
	if !ok {
		return
	}
	var in widget.StartInput
	if !read(w, r, &in) {
		return
	}
	token, sess, err := p.s.StartSession(r.Context(), x, p.visitor(r), in)
	if err != nil {
		fail(w, r, "start session", err)
		return
	}
	kit.Created(w, r, StartAnswer{Token: token, Waiting: sess.ConversationID != ""})
}

type tokenInput struct {
	Token string `json:"token"`
}

type pollInput struct {
	Token     string `json:"token"`
	AfterID   string `json:"after_id"`
	PageURL   string `json:"page_url"`
	PageTitle string `json:"page_title"`
}

func (p *public) poll(w http.ResponseWriter, r *http.Request) {
	x, ok := p.widgetOf(w, r)
	if !ok {
		return
	}
	var in pollInput
	if !read(w, r, &in) {
		return
	}
	sess, ok := p.session(w, r, x, in.Token)
	if !ok {
		return
	}
	after := int64(0)
	if in.AfterID != "" {
		id, ok := widget.ParseID(in.AfterID)
		if !ok {
			fail(w, r, "", widget.ErrMessageInvalid)
			return
		}
		after = id
	}
	answer, err := p.s.Poll(r.Context(), x, sess, p.visitor(r), after, in.PageURL, in.PageTitle)
	if err != nil {
		fail(w, r, "poll", err)
		return
	}
	kit.OK(w, r, answer)
}

type sendInput struct {
	Token string `json:"token"`
	Text  string `json:"text"`
	// Files are ids of the session's uploads (files) the message takes.
	Files []string `json:"files"`
}

func (p *public) send(w http.ResponseWriter, r *http.Request) {
	x, ok := p.widgetOf(w, r)
	if !ok {
		return
	}
	var in sendInput
	if !read(w, r, &in) {
		return
	}
	sess, ok := p.session(w, r, x, in.Token)
	if !ok {
		return
	}
	m, err := p.s.Send(r.Context(), x, sess, in.Text, in.Files)
	if err != nil {
		fail(w, r, "send", err)
		return
	}
	kit.Created(w, r, m)
}

// uploadOverhead is what the form around a visitor's file may take: the
// token, the part headers and the boundaries.
const uploadOverhead = 16 << 10

// upload takes one file of a visitor for a message of the session: a
// multipart form with the field token first, then one file part named
// file. Until the token's session is accepted and an upload slot is held,
// the request may send only tokenBytes within TokenWait; then the file is
// read under the chat's file size, at least at uploadRate. The file
// passes the visitor checks of the chat (chat.UploadWeb) and the visitor
// limits (widget.Service.Upload).
func (p *public) upload(w http.ResponseWriter, r *http.Request) {
	x, ok := p.widgetOf(w, r)
	if !ok {
		return
	}
	mt, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "multipart/form-data" || params["boundary"] == "" {
		routeutil.Fail(w, r, http.StatusUnsupportedMediaType, "api_errors.widget_body_invalid", "widget_body_invalid")
		return
	}
	st, err := chat.ReadSettings(r.Context(), p.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "chat settings", err)
		return
	}
	limit := st.MaxFileBytes + uploadOverhead
	// A browser's form always says its length; the read may take as long
	// as that length needs at a slow line.
	if r.ContentLength <= 0 {
		fail(w, r, "", widget.ErrBodyInvalid)
		return
	}
	if r.ContentLength > limit {
		fail(w, r, "", widget.ErrBodyTooLarge)
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(TokenWait))
	body := newVisitorBody(http.MaxBytesReader(w, r.Body, limit), tokenBytes, time.Now)
	mr := multipart.NewReader(body, params["boundary"])
	// The token comes first, so a request without a session is refused
	// before its file is read.
	part, err := mr.NextPart()
	if err != nil {
		fail(w, r, "", readError(err))
		return
	}
	if part.FormName() != "token" || part.FileName() != "" {
		fail(w, r, "", widget.ErrBodyInvalid)
		return
	}
	token, err := io.ReadAll(io.LimitReader(part, 256))
	if err != nil {
		fail(w, r, "", readError(err))
		return
	}
	sess, ok := p.session(w, r, x, string(token))
	if !ok {
		return
	}
	f, err := p.s.Upload(r.Context(), x, sess, p.visitor(r), func() (string, []byte, error) {
		// The session is accepted and the slot held: the file may come,
		// in the time its announced length needs at uploadRate.
		_ = rc.SetReadDeadline(time.Now().Add(uploadTime(r.ContentLength)))
		body.open(limit)
		part, err := mr.NextPart()
		if err != nil {
			return "", nil, readError(err)
		}
		name := part.FileName()
		if part.FormName() != "file" || name == "" {
			return "", nil, widget.ErrBodyInvalid
		}
		data, err := io.ReadAll(io.LimitReader(part, st.MaxFileBytes+1))
		if err != nil {
			return "", nil, readError(err)
		}
		if int64(len(data)) > st.MaxFileBytes {
			return "", nil, widget.ErrBodyTooLarge
		}
		// One file a request: nothing may follow it.
		if _, err := mr.NextPart(); err != io.EOF {
			if err == nil {
				return "", nil, widget.ErrBodyInvalid
			}
			return "", nil, readError(err)
		}
		return name, data, nil
	})
	if err != nil {
		fail(w, r, "upload", err)
		return
	}
	kit.Created(w, r, f)
}

// Done is the answer of a route that only did something.
type Done struct {
	Done bool `json:"done"`
}

func (p *public) end(w http.ResponseWriter, r *http.Request) {
	x, ok := p.widgetOf(w, r)
	if !ok {
		return
	}
	var in tokenInput
	if !read(w, r, &in) {
		return
	}
	sess, ok := p.session(w, r, x, in.Token)
	if !ok {
		return
	}
	if err := p.s.End(r.Context(), sess); err != nil {
		fail(w, r, "end", err)
		return
	}
	kit.OK(w, r, Done{Done: true})
}

type rateInput struct {
	Token   string `json:"token"`
	Rating  string `json:"rating"`
	Comment string `json:"comment"`
}

func (p *public) rate(w http.ResponseWriter, r *http.Request) {
	x, ok := p.widgetOf(w, r)
	if !ok {
		return
	}
	var in rateInput
	if !read(w, r, &in) {
		return
	}
	sess, ok := p.session(w, r, x, in.Token)
	if !ok {
		return
	}
	if err := p.s.Rate(r.Context(), x, sess, in.Rating, in.Comment); err != nil {
		fail(w, r, "rate", err)
		return
	}
	kit.OK(w, r, Done{Done: true})
}

type transcriptInput struct {
	Token    string `json:"token"`
	Email    string `json:"email"`
	Language string `json:"language"`
}

func (p *public) transcript(w http.ResponseWriter, r *http.Request) {
	x, ok := p.widgetOf(w, r)
	if !ok {
		return
	}
	var in transcriptInput
	if !read(w, r, &in) {
		return
	}
	sess, ok := p.session(w, r, x, in.Token)
	if !ok {
		return
	}
	if err := p.s.Transcript(r.Context(), x, sess, p.visitor(r), in.Email, in.Language); err != nil {
		fail(w, r, "transcript", err)
		return
	}
	kit.OK(w, r, Done{Done: true})
}

func (p *public) offline(w http.ResponseWriter, r *http.Request) {
	x, ok := p.widgetOf(w, r)
	if !ok {
		return
	}
	var in widget.StartInput
	if !read(w, r, &in) {
		return
	}
	if err := p.s.Offline(r.Context(), x, p.visitor(r), in); err != nil {
		fail(w, r, "offline", err)
		return
	}
	kit.Created(w, r, Done{Done: true})
}

func (p *public) call(w http.ResponseWriter, r *http.Request) {
	x, ok := p.widgetOf(w, r)
	if !ok {
		return
	}
	var in struct {
		tokenInput
		// Back asks for the call the visitor is in: their page was
		// loaded again or their network changed.
		Back bool `json:"back"`
	}
	if !read(w, r, &in) {
		return
	}
	sess, ok := p.session(w, r, x, in.Token)
	if !ok {
		return
	}
	var g widget.Grant
	var err error
	if in.Back {
		g, err = p.s.CallBack(sess)
	} else {
		g, err = p.s.StartCall(r.Context(), x, sess, p.visitor(r))
	}
	if err != nil {
		fail(w, r, "call", err)
		return
	}
	kit.Created(w, r, g)
}

// file serves one of the widget's scripts. They are the same for every
// widget, so any page may load them; ETag lets browsers keep them.
func (p *public) file(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p.serve(w, r, name)
	}
}

func (p *public) serve(w http.ResponseWriter, r *http.Request, name string) {
	a, err := p.asset(name)
	if err != nil {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.not_found", "not_found")
		return
	}
	h := w.Header()
	h.Del("Set-Cookie")
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	// The texts are fetched by the widget on the company's page; nothing
	// in them depends on who asks, and the fetch carries no credentials.
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Cache-Control", "public, max-age=300")
	h.Add("Vary", "Accept-Encoding")
	body, etag := a.body, a.etag
	if httpx.AcceptsGzip(r.Header.Get("Accept-Encoding")) {
		body, etag = a.gz, strings.TrimSuffix(etag, `"`)+`-gz"`
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("ETag", etag)
	h.Set("Content-Type", a.ctype)
	h.Set("X-Content-Type-Options", "nosniff")
	if match := r.Header.Get("If-None-Match"); match != "" && match == etag {
		h.Del("Content-Encoding")
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if r.Method == http.MethodHead {
		return
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.Write(body)
}

func (p *public) asset(name string) (asset, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if a, ok := p.assets[name]; ok {
		return a, nil
	}
	body, err := widget.Asset(name)
	if err != nil {
		return asset{}, err
	}
	sum := sha256.Sum256(body)
	ctype := "text/javascript; charset=utf-8"
	switch path.Ext(name) {
	case ".json":
		ctype = "application/json; charset=utf-8"
	case ".css":
		ctype = "text/css; charset=utf-8"
	}
	var gz bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&gz, gzip.BestCompression)
	_, _ = zw.Write(body)
	_ = zw.Close()
	a := asset{body: body, gz: gz.Bytes(), etag: `"` + hex.EncodeToString(sum[:8]) + `"`, ctype: ctype}
	p.assets[name] = a
	return a, nil
}

// lang serves the widget's own texts in one language (lang/de.json).
func (p *public) lang(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSuffix(r.PathValue("code"), ".json")
	if !widget.IsLanguage(code) || !strings.HasSuffix(r.PathValue("code"), ".json") {
		headers(w)
		fail(w, r, "", errLanguage)
		return
	}
	p.serve(w, r, "lang/"+code+".json")
}

var errLanguage = &widget.Problem{Status: http.StatusNotFound, Code: "widget_language_invalid"}
