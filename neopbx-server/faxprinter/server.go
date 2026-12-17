package faxprinter

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Server is the printer's HTTP side on 127.0.0.1, and the app's channel:
//
//   - POST /ipp/print/<secret> or /ipp/print with the secret as the password of
//     HTTP Basic: IPP. Without the secret a request may only ask what the
//     printer is.
//   - /app/...: the app shell's channel, with the token handed to the app
//     at start (Authorization: Bearer). Events, the printouts, their pages
//     and TIFF, join and delete, and the printer's state in the system.
//
// The Host header must name the loopback address, so no web page reaches
// either through a name that points there.
type Server struct {
	Printer  *Printer
	Jobs     *Jobs
	Secret   string
	AppToken string
	User     string
	// MaxBody is the largest request body.
	MaxBody int64
	Icons   map[int][]byte
	// Control is the printer's place in the system, nil where the app may not change it.
	Control *Control
	// Log gets a line for every refused request, never with the secret.
	Log func(string)
	// Debug logs every request, for finding out what a system's IPP client sends.
	Debug bool
	// Background is the program running at sign-in (P94): while no app is
	// connected to the channel, it takes no printout. A job is answered
	// busy, so it waits in the system's print queue, and Wake opens the app.
	Background bool
	// Wake opens the app through its registered link, at most once in WakeEvery (0: a minute).
	Wake      func()
	WakeEvery time.Duration
	// Quit ends the program at sign-in (POST /app/agent/quit); nil where the app's end ends it.
	Quit func()
	// Preview turns the renderer that waits for the next print on or off (POST /app/preview); nil where
	// nothing waits.
	Preview func(ready bool)
	// Dir is the printer's folder: where the program at sign-in keeps its
	// AgentMode, and where jobs held in CUPS are noted (P145).
	Dir string

	port          int
	srv           *http.Server
	ln            net.Listener
	mu            sync.Mutex
	closed        bool
	secretMu      sync.RWMutex
	secretChanged bool
	printerMu     sync.Mutex
	appClients    atomic.Int32
	// Lost is the program at sign-in's count of printouts the program before it held when it ended
	// (#1566): it has no first line, so GET /app/printer says it until the app took it (POST /app/lost)
	Lost           atomic.Int64
	refusedMu      sync.Mutex
	refusedSince   time.Time
	refusedLogged  int
	refusedSkipped int
	lastWake       atomic.Int64
	lastConnect    atomic.Int64
	modeMu         sync.Mutex
	mode           *AgentMode
}

// Mode is what the program at sign-in does with a print while no app follows it.
func (s *Server) Mode() AgentMode {
	s.modeMu.Lock()
	defer s.modeMu.Unlock()
	if s.mode == nil {
		m := AgentMode{OpenApp: true}
		if s.Background && s.Dir != "" {
			m = LoadAgentMode(s.Dir)
		}
		s.mode = &m
	}
	return *s.mode
}

func (s *Server) setMode(change func(*AgentMode)) error {
	m := s.Mode()
	change(&m)
	s.modeMu.Lock()
	defer s.modeMu.Unlock()
	if *s.mode == m {
		return nil
	}
	s.mode = &m
	if !s.Background || s.Dir == "" {
		return nil
	}
	return SaveAgentMode(s.Dir, m)
}

// AppConnected reports whether an app follows the channel's events.
func (s *Server) AppConnected() bool { return s.appClients.Load() > 0 }

// wakeAgain is the least time between two openings of the app after one
// that worked (an app connected since).
const wakeAgain = 5 * time.Second

// Knock opens the app when none is connected, at most once in WakeEvery;
// true when it did. An app that connected since the last knock came and went:
// the next print opens it again at once, not up to a minute later, with
// wakeAgain between two openings, so an app that ends right after it connects
// is not opened again and again (#2401).
func (s *Server) Knock() bool {
	if m := s.Mode(); s.Wake == nil || s.AppConnected() || !m.OpenApp || m.SignedOut {
		return false
	}
	every := s.WakeEvery
	if every == 0 {
		every = time.Minute
	}
	now := time.Now().UnixNano()
	last := s.lastWake.Load()
	if s.lastConnect.Load() > last {
		every = min(every, wakeAgain)
	}
	if now-last < int64(every) || !s.lastWake.CompareAndSwap(last, now) {
		return false
	}
	go s.Wake()
	return true
}

// SetSecret changes the secret a job must carry while the printer runs; ""
// lets no job in (the printer is out of the system). The app hears of a
// new one in the answer of POST /app/printer, to keep it.
func (s *Server) SetSecret(v string) {
	s.secretMu.Lock()
	if s.Secret != v {
		s.secretChanged = true
	}
	s.Secret = v
	s.secretMu.Unlock()
}

// takeSecretChange reports a secret changed since it was last asked, with the secret.
func (s *Server) takeSecretChange() (string, bool) {
	s.secretMu.Lock()
	defer s.secretMu.Unlock()
	changed := s.secretChanged
	s.secretChanged = false
	return s.Secret, changed
}

func (s *Server) secret() string {
	s.secretMu.RLock()
	defer s.secretMu.RUnlock()
	return s.Secret
}

// SecretOK reports whether a secret has the form the printer uses.
func SecretOK(s string) bool { return regexp.MustCompile(`^[A-Za-z0-9_-]{32,128}$`).MatchString(s) }

// NewSecret makes 32 random bytes as 52 lowercase letters and digits:
// Windows lowercases the printer's address in what it sends, so the
// secret has no case to lose.
func NewSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return strings.ToLower(strings.TrimRight(base32.StdEncoding.EncodeToString(b), "="))
}

// redact takes the secret out of a line, in any case.
func redact(line, secret string) string {
	if secret == "" {
		return line
	}
	return regexp.MustCompile(`(?i)`+regexp.QuoteMeta(secret)).ReplaceAllString(line, "<secret>")
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// LoopbackHost reports whether a Host header names the loopback address,
// on the port or without one (some IPP clients leave it out).
func LoopbackHost(host string, port int) bool {
	p := strconv.Itoa(port)
	switch host {
	case "127.0.0.1:" + p, "localhost:" + p, "[::1]:" + p, "127.0.0.1", "localhost", "[::1]":
		return true
	}
	return false
}

// Where says what a path is: the printer with or without its secret, a wrong secret, or else.
func Where(path, secret string) string {
	if path == "/ipp/print" || path == "/ipp/print/" {
		return "printer"
	}
	rest, ok := strings.CutPrefix(path, "/ipp/print/")
	if !ok || strings.Contains(strings.TrimSuffix(rest, "/"), "/") {
		return "other"
	}
	if secret != "" && same(strings.TrimSuffix(rest, "/"), secret) {
		return "printer-secret"
	}
	return "wrong-secret"
}

// BasicAuthorized reports whether HTTP Basic carries the secret as its password.
func BasicAuthorized(header, secret string) bool {
	v, ok := strings.CutPrefix(header, "Basic ")
	if !ok {
		return false
	}
	plain, err := base64.StdEncoding.DecodeString(strings.TrimSpace(v))
	if err != nil {
		return false
	}
	_, pw, found := strings.Cut(string(plain), ":")
	return found && secret != "" && same(pw, secret)
}

// Listen starts on 127.0.0.1:port (0 for a free one) and serves until Close.
func (s *Server) Listen(port int) (int, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return 0, err
	}
	s.ln = ln
	s.port = ln.Addr().(*net.TCPAddr).Port
	s.srv = &http.Server{Handler: s, ReadHeaderTimeout: 20 * time.Second, ReadTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10}
	go func() { _ = s.srv.Serve(ln) }()
	go func() {
		for {
			time.Sleep(15 * time.Second)
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed {
				return
			}
			s.Printer.ExpireOpenJobs()
		}
	}()
	return s.port, nil
}

// Port is the port the server listens on.
func (s *Server) Port() int { return s.port }

// Close stops the server.
func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	if s.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.srv.Shutdown(ctx)
	}
}

func plain(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, text)
}

// refusedPerMinute is how many refused requests the log names a minute;
// the rest are counted.
const refusedPerMinute = 5

// refused logs a refused request with nothing a client chose but its kind:
// any program of the computer can send requests to the printer, and their
// text does not go into the account's log.
func (s *Server) refused(r *http.Request, why string) {
	if s.Log == nil {
		return
	}
	s.refusedMu.Lock()
	now := time.Now()
	if now.Sub(s.refusedSince) >= time.Minute {
		s.refusedSince, s.refusedLogged = now, 0
	}
	if s.refusedLogged >= refusedPerMinute {
		s.refusedSkipped++
		s.refusedMu.Unlock()
		return
	}
	s.refusedLogged++
	skipped := s.refusedSkipped
	s.refusedSkipped = 0
	s.refusedMu.Unlock()
	line := fmt.Sprintf("refused %s %s: %s", methodClass(r.Method), pathClass(r.URL.Path), why)
	if skipped > 0 {
		line += fmt.Sprintf(" (and %d more refused before)", skipped)
	}
	s.Log(redact(line, s.secret()))
}

func protoClass(p string) string {
	switch p {
	case "HTTP/1.0", "HTTP/1.1", "HTTP/2.0":
		return p
	}
	return "<other protocol>"
}

func methodClass(m string) string {
	switch m {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodHead, http.MethodOptions:
		return m
	}
	return "<other method>"
}

func pathClass(p string) string {
	switch {
	case p == "/" || p == "/ipp/print":
		return p
	case strings.HasPrefix(p, "/ipp/print/"):
		return "/ipp/print/<secret>"
	case strings.HasPrefix(p, "/app/"):
		return "/app/..."
	}
	return "<other path>"
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.Debug && s.Log != nil && !strings.HasPrefix(r.URL.Path, "/app/") {
		path := r.URL.Path
		if strings.HasPrefix(path, "/ipp/print/") {
			path = "/ipp/print/<secret>"
		}
		// The kind of request only: no text the client chose (its host header, its name) goes into the log
		s.Log(fmt.Sprintf("request %s %s %s (loopback host %t, length %d, auth %t)", protoClass(r.Proto), methodClass(r.Method), pathClass(path), LoopbackHost(r.Host, s.port), r.ContentLength, r.Header.Get("Authorization") != ""))
	}
	if !LoopbackHost(r.Host, s.port) {
		s.refused(r, "not the loopback address")
		plain(w, 400, "Use the loopback address.")
		return
	}
	if strings.HasPrefix(r.URL.Path, "/app/") {
		s.app(w, r)
		return
	}
	if r.Method == http.MethodGet {
		if m := regexp.MustCompile(`^/icon-(\d+)\.png$`).FindStringSubmatch(r.URL.Path); m != nil {
			size, _ := strconv.Atoi(m[1])
			if data := s.Icons[size]; data != nil {
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write(data)
				return
			}
		}
		if r.URL.Path == "/" {
			plain(w, 200, "NeoPBX Fax: print to send a fax from the NeoPBX app.")
			return
		}
		plain(w, 404, "Not found.")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		plain(w, 405, "Not allowed.")
		return
	}
	where := Where(r.URL.Path, s.secret())
	if where == "other" || where == "wrong-secret" {
		s.refused(r, where)
		plain(w, 404, "Not found.")
		return
	}
	if ct, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";"); strings.TrimSpace(strings.ToLower(ct)) != "application/ipp" {
		s.refused(r, "not an IPP content type")
		plain(w, 415, "IPP only.")
		return
	}
	if r.ContentLength > s.MaxBody {
		w.Header().Set("Connection", "close")
		plain(w, 413, "The document is larger than a fax may be.")
		return
	}
	authorized := where == "printer-secret" || BasicAuthorized(r.Header.Get("Authorization"), s.secret())
	body := http.MaxBytesReader(w, r.Body, s.MaxBody)
	// The operation is in the first four bytes: a job without the secret is
	// refused before its document arrives, so CUPS sends the password
	head := make([]byte, 4)
	if _, err := io.ReadFull(body, head); err != nil {
		plain(w, 400, "The request does not read.")
		return
	}
	operation := binary.BigEndian.Uint16(head[2:])
	delivery := operation == opPrintJob || operation == opCreateJob || operation == opSendDocument
	// Without an app nothing is taken: the print stays held in the queue (P149), whatever the setting
	detached := s.Background && !s.AppConnected()
	if delivery && !s.Control.accepting() && !detached {
		plain(w, http.StatusServiceUnavailable, "The printer is not ready.")
		return
	}
	// Without an app, CUPS's backend is held at Validate-Job: answered busy
	// it asks again every ten seconds and keeps the job, where busy on the
	// job itself makes it give up (macOS then stops the queue). Only a
	// request with the queue's secret is held, and only it opens the app.
	held := detached && operation == opValidateJob
	if !authorized && (!anonymousOp(operation) || held) {
		s.refused(r, fmt.Sprintf("operation 0x%04x without the secret", binary.BigEndian.Uint16(head[2:])))
		w.Header().Set("WWW-Authenticate", `Basic realm="NeoPBX Fax", charset="UTF-8"`)
		w.Header().Set("Connection", "close")
		plain(w, 401, "This printer needs its password.")
		return
	}
	var work *admission
	if delivery && !detached {
		work = s.Jobs.begin()
		if work == nil {
			plain(w, http.StatusServiceUnavailable, "The printer is not ready.")
			return
		}
		defer func() {
			if !work.queued {
				s.Jobs.finish(work, nil, "", "")
			}
		}()
	}
	rest, err := io.ReadAll(body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			plain(w, 413, "The document is larger than a fax may be.")
		} else {
			plain(w, 400, "The request does not read.")
		}
		return
	}
	uri := fmt.Sprintf("ipp://127.0.0.1:%d/ipp/print", s.port)
	if where == "printer-secret" {
		uri += "/" + s.secret()
	}
	if held || detached && delivery {
		s.Knock()
		w.Header().Set("Content-Type", "application/ipp")
		_, _ = w.Write(s.Printer.Busy(append(head, rest...)))
		return
	}
	ctx := RequestContext{PrinterURI: uri, User: s.User, Authorized: authorized, work: work}
	if operation == opPrintJob || operation == opSendDocument {
		ctx.Delivery = s.Control.delivery()
	}
	answer := s.Printer.Handle(append(head, rest...), ctx)
	if s.Debug && s.Log != nil {
		detail := ""
		if m, err := Decode(append(head, rest...)); err == nil {
			for _, n := range []string{"requested-attributes", "document-format", "printer-uri", "which-jobs"} {
				if a := m.Find(tagOperation, n); a != nil {
					var vs []string
					for _, v := range a.Values {
						vs = append(vs, fmt.Sprint(v))
					}
					detail += fmt.Sprintf(" %s=%s", n, redact(strings.Join(vs, ","), s.secret()))
				}
			}
		}
		s.Log(fmt.Sprintf("operation 0x%04x answered 0x%04x%s", binary.BigEndian.Uint16(head[2:]), binary.BigEndian.Uint16(answer[2:]), detail))
	}
	if len(answer) >= 4 && binary.BigEndian.Uint16(answer[2:]) >= 0x0400 {
		s.refused(r, fmt.Sprintf("operation 0x%04x answered 0x%04x", binary.BigEndian.Uint16(head[2:]), binary.BigEndian.Uint16(answer[2:])))
	}
	w.Header().Set("Content-Type", "application/ipp")
	w.Header().Set("Content-Length", strconv.Itoa(len(answer)))
	_, _ = w.Write(answer)
}

// ---- the app's channel

type printoutView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Pages    int    `json:"pages"`
	Bytes    int    `json:"bytes"`
	Received string `json:"received_at"`
	*Delivery
}

type jobView struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Name  string `json:"name,omitempty"`
	// Preview: its first page can be shown while the rest is still drawn
	Preview  bool   `json:"preview,omitempty"`
	Received string `json:"received_at"`
	*Delivery
}

func (j *Jobs) viewsLocked() []jobView {
	views := make([]jobView, 0, len(j.list)+len(j.pending))
	for _, page := range j.list {
		views = append(views, jobView{ID: page.ID, State: "listed", Received: viewOf(page).Received, Delivery: page.Delivery})
	}
	for _, work := range j.pending {
		state := "receiving"
		if work.queued {
			state = "pending"
		}
		views = append(views, jobView{ID: work.id, State: state, Name: work.name, Preview: work.first != nil, Received: work.received.UTC().Format(StampLayout), Delivery: work.marker()})
	}
	return views
}

func viewOf(p *Printout) printoutView {
	return printoutView{ID: p.ID, Name: p.Name, Pages: len(p.Pages), Bytes: len(p.tiff), Received: p.Received.UTC().Format(StampLayout), Delivery: p.Delivery}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// TokenProof is what the program answers to a nonce at /app/proof: proof
// that it knows the channel's token, without the token itself. The app and
// a second program send the token only to a program that answered it, never
// to whatever else listens on a port an old agent.json names.
func TokenProof(token, nonce string) string {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte("neopbx-fax-printer proof\n" + nonce))
	return hex.EncodeToString(mac.Sum(nil))
}

var nonceRE = regexp.MustCompile(`^[0-9a-f]{32,128}$`)

func (s *Server) app(w http.ResponseWriter, r *http.Request) {
	if strings.TrimPrefix(r.URL.Path, "/app") == "/proof" && r.Method == http.MethodGet {
		nonce := r.URL.Query().Get("nonce")
		if !nonceRE.MatchString(nonce) {
			plain(w, 400, "A nonce of 32 to 128 hex digits.")
			return
		}
		writeJSON(w, 200, map[string]string{"proof": TokenProof(s.AppToken, nonce)})
		return
	}
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !same(tok, s.AppToken) {
		plain(w, 401, "Not the app.")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/app")
	switch {
	case path == "/events" && r.Method == http.MethodGet:
		s.events(w, r)
	case path == "/jobs" && r.Method == http.MethodGet:
		s.Jobs.mu.Lock()
		views := s.Jobs.viewsLocked()
		s.Jobs.mu.Unlock()
		writeJSON(w, 200, views)
	case path == "/printouts" && r.Method == http.MethodGet:
		list, pending := s.Jobs.snapshot()
		w.Header().Set("X-NeoPBX-Pending", strconv.Itoa(pending))
		out := []printoutView{}
		for _, p := range list {
			out = append(out, viewOf(p))
		}
		writeJSON(w, 200, out)
	case path == "/printer" && r.Method == http.MethodGet:
		status := s.Control.Status()
		status.Waiting = s.Control.Waiting()
		_, status.Pending = s.Jobs.snapshot()
		status.Lost = int(s.Lost.Load())
		writeJSON(w, 200, status)
	case path == "/lost" && r.Method == http.MethodPost:
		// The app said how many were lost
		s.Lost.Store(0)
		w.WriteHeader(204)
	case path == "/quit" && r.Method == http.MethodPost:
		var in struct {
			Action string `json:"action"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in); err != nil {
			plain(w, 400, "Bad request.")
			return
		}
		listed, pending, ok := s.Jobs.quit(in.Action)
		if !ok {
			plain(w, 409, "Pause before discarding printouts.")
			return
		}
		writeJSON(w, 200, map[string]int{"listed": listed, "pending": pending})
	case path == "/agent/mode" && r.Method == http.MethodPost && s.Quit != nil:
		// The app's setting "Open NeoPBX when something is printed": open the app for a print, or take it
		var in struct {
			OpenApp *bool `json:"open_app"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in) != nil || in.OpenApp == nil {
			plain(w, 400, "Bad request.")
			return
		}
		if err := s.setMode(func(m *AgentMode) { m.OpenApp = *in.OpenApp }); err != nil {
			plain(w, 500, "The mode was not saved.")
			return
		}
		w.WriteHeader(204)
	case path == "/preview" && r.Method == http.MethodPost:
		// The app's setting "Keep the fax preview ready": a renderer waits loaded for the next print, or none
		var in struct {
			Ready *bool `json:"ready"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in) != nil || in.Ready == nil {
			plain(w, 400, "Bad request.")
			return
		}
		if err := s.setMode(func(m *AgentMode) { m.PreviewOff = !*in.Ready }); err != nil {
			plain(w, 500, "The setting was not saved.")
			return
		}
		if s.Preview != nil {
			s.Preview(*in.Ready)
		}
		w.WriteHeader(204)
	case path == "/agent/quit" && r.Method == http.MethodPost && s.Quit != nil:
		// ?discard=1: the person removes the app (the uninstaller), and the printouts go with it
		if r.URL.Query().Get("discard") == "1" {
			s.Jobs.quit("pause")
			s.Jobs.quit("discard")
			s.Jobs.stopIfIdle()
		} else if !s.Jobs.stopIfIdle() {
			w.WriteHeader(http.StatusConflict)
			return
		}
		w.WriteHeader(204)
		s.Quit()
	case path == "/printer" && r.Method == http.MethodPost:
		var in struct {
			Want  bool `json:"want"`
			Admin bool `json:"admin"`
			// Keep is a sign-out: a printer the account may not take out stays (Control.Leave)
			Keep bool `json:"keep"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in); err != nil {
			plain(w, 400, "Bad request.")
			return
		}
		s.printerMu.Lock()
		defer s.printerMu.Unlock()
		if !in.Want {
			s.Jobs.pause(true, true)
		}
		var st Status
		switch {
		case in.Want:
			st = s.Control.applyPrinter(true, in.Admin, s.Background && !s.AppConnected())
		case in.Keep:
			st = s.Control.Leave(in.Admin)
		default:
			st = s.Control.Apply(false, in.Admin)
		}
		// Signed out with prints that wait in the queue: they stay there, and nothing opens the app for them
		if err := s.setMode(func(m *AgentMode) { m.SignedOut = in.Keep && st.State == StateKept }); err != nil && s.Log != nil {
			s.Log("the printer's mode was not saved: " + err.Error())
		}
		if st.State != StateReady && st.State != StateOff {
			st.Waiting = s.Control.Waiting()
		}
		if in.Want {
			s.Jobs.pause(st.State != StateReady, false)
		}
		_, st.Pending = s.Jobs.snapshot()
		// A new secret (or none) goes to the app, which keeps it in the system's key store
		answer := struct {
			Status
			Secret        string `json:"secret,omitempty"`
			SecretChanged bool   `json:"secret_changed,omitempty"`
		}{Status: st}
		if secret, changed := s.takeSecretChange(); changed {
			answer.Secret, answer.SecretChanged = secret, true
		}
		writeJSON(w, 200, answer)
	default:
		s.printout(w, r, path)
	}
}

var printoutPath = regexp.MustCompile(`^/printouts/([a-f0-9]{16})(/pages/(\d+)\.png|/fax\.tif|/join)?$`)

func (s *Server) printout(w http.ResponseWriter, r *http.Request, path string) {
	m := printoutPath.FindStringSubmatch(path)
	if m == nil {
		plain(w, 404, "Not found.")
		return
	}
	p := s.Jobs.Get(m[1])
	if p == nil {
		// A printout on its way has its first page once it is drawn
		if first := s.Jobs.PendingPreview(m[1]); first != nil && m[3] == "1" && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(first)
			return
		}
		plain(w, 404, "No such printout.")
		return
	}
	switch {
	case m[2] == "" && r.Method == http.MethodDelete:
		s.Jobs.Delete(p.ID)
		w.WriteHeader(204)
	case m[2] == "" && r.Method == http.MethodGet:
		writeJSON(w, 200, viewOf(p))
	case m[3] != "" && r.Method == http.MethodGet:
		n, _ := strconv.Atoi(m[3])
		png := s.Jobs.PagePNG(p, n)
		if png == nil {
			plain(w, 404, "No such page.")
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(png)
	case m[2] == "/fax.tif" && r.Method == http.MethodGet:
		tif := p.TIFF()
		w.Header().Set("Content-Type", "image/tiff")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(tif)
	case m[2] == "/join" && r.Method == http.MethodPost:
		max, err := strconv.Atoi(r.URL.Query().Get("max_pages"))
		if err != nil || max < 1 {
			max = MaxPages
		}
		switch err := s.Jobs.JoinNext(p.ID, max); {
		case errors.Is(err, ErrJoinTooLarge):
			writeJSON(w, 409, map[string]any{"code": "too_many_pages", "max": max})
		case err != nil:
			writeJSON(w, 409, map[string]any{"code": "nothing_to_join"})
		default:
			writeJSON(w, 200, viewOf(s.Jobs.Get(p.ID)))
		}
	default:
		plain(w, 405, "Not allowed.")
	}
}

// events streams the app's events (server-sent events) until the app goes.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		plain(w, 500, "No streaming.")
		return
	}
	initial, wake, take, done := s.Jobs.subscribe()
	defer done()
	// An app follows the events: the printer takes printouts again
	s.lastConnect.Store(time.Now().UnixNano())
	s.appClients.Add(1)
	defer s.appClients.Add(-1)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	send := func(e Event) bool {
		b, _ := json.Marshal(e)
		_, err := fmt.Fprintf(w, "data: %s\n\n", b)
		fl.Flush()
		return err == nil
	}
	if !send(initial) {
		return
	}
	tick := time.NewTicker(25 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-wake:
			events, open := take()
			for _, e := range events {
				if !send(e) {
					return
				}
			}
			if !open {
				return
			}
		case <-tick.C:
			if _, err := io.WriteString(w, ": keep-alive\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}
