package pbxcli

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/humanize"
)

// TokenPrefix starts every NeoPBX API token.
const TokenPrefix = "npt_"

// conn is where the commands go and with what token.
type conn struct {
	url, token string
	// tokenSource says where the token came from, for messages.
	tokenSource string
	client      *http.Client
	verbose     io.Writer
	userAgent   string
}

// connError is a problem with the address, the token or the config file,
// with its exit status.
type connError struct {
	code int
	msg  string
}

func (e *connError) Error() string { return e.msg }

// connect works out the address and the token: flags first, then the
// environment (NEOPBX_URL, NEOPBX_TOKEN), then the config file. A token
// from the config file is used only with the address it was saved for, so
// another address (a flag, the environment) never gets it; and a token
// from a flag or the environment only with an address from a flag or the
// environment, so a config file (--config, NEOPBX_CONFIG) never sends it
// elsewhere. The config file is read only when the address or the token
// has to come from it: with both given, a config folder that can't be
// found or read is no reason to stop. needToken false lets a command for
// a public route run without a token; one that is at hand is still sent.
func connect(o *options, env *Env, needToken bool) (*conn, error) {
	rawURL, urlFromConfig := o.url, false
	if rawURL == "" {
		rawURL = env.Getenv(EnvURL)
	}
	token, source := o.token, "--token"
	if token == "" && o.tokenFile != "" {
		data, err := os.ReadFile(o.tokenFile)
		if err != nil {
			return nil, &connError{ExitConfig, fmt.Sprintf("read the token file: %v", err)}
		}
		token, source = strings.TrimSpace(string(data)), "--token-file"
	}
	if token == "" {
		token, source = strings.TrimSpace(env.Getenv(EnvToken)), EnvToken
	}
	cfg := &Config{}
	if rawURL == "" || token == "" {
		path, err := env.configPath(o.config)
		if err != nil {
			if needToken || rawURL == "" {
				return nil, &connError{ExitConfig, err.Error()}
			}
		} else if cfg, err = loadConfig(path); err != nil {
			return nil, &connError{ExitConfig, err.Error()}
		}
	}
	if rawURL == "" {
		rawURL, urlFromConfig = cfg.URL, true
	}
	address, err := normalizeURL(rawURL)
	if err != nil {
		return nil, &connError{ExitUsage, err.Error()}
	}
	if token == "" && cfg.Token != "" {
		saved, _ := normalizeURL(cfg.URL)
		switch {
		case urlFromConfig || saved == address:
			token, source = cfg.Token, "the config file"
		case needToken:
			return nil, &connError{ExitAuth, fmt.Sprintf("the saved token belongs to %s, not %s. Pass a token for %s with %s or --token-file, or run neopbx login --url %s", saved, address, address, EnvToken, address)}
		}
	}
	if token != "" && source != "the config file" && urlFromConfig {
		return nil, &connError{ExitUsage, fmt.Sprintf("the token comes from %s but the address from the config file: give the address too, with --url or %s", source, EnvURL)}
	}
	if needToken && token == "" {
		return nil, &connError{ExitAuth, fmt.Sprintf("no API token: run neopbx login, or set %s. Make a token in the console under your account menu, API tokens", EnvToken)}
	}
	if token != "" && !strings.HasPrefix(token, TokenPrefix) {
		return nil, &connError{ExitAuth, "that is no NeoPBX API token (they start with " + TokenPrefix + ")"}
	}
	insecure := o.insecure
	caCert := o.caCert
	if caCert == "" {
		caCert = env.Getenv(EnvCACert)
	}
	if caCert == "" && urlFromConfig {
		caCert = cfg.CACert
	}
	allowHTTP := o.allowHTTP || env.Getenv(EnvAllowHTTP) == "1" || (urlFromConfig && cfg.AllowHTTP)
	if strings.HasPrefix(address, "http://") && token != "" && !allowHTTP && !loopback(address) {
		return nil, &connError{ExitUsage, fmt.Sprintf("%s is plain HTTP: the token would cross the network unencrypted. Use https, or pass --allow-http if this network is yours", address)}
	}
	// A proxy would see the token when the connection is not checked
	direct := insecure || strings.HasPrefix(address, "http://")
	client, err := httpClient(env, insecure, direct, caCert, o.timeout)
	if err != nil {
		return nil, &connError{ExitConfig, err.Error()}
	}
	c := &conn{url: address, token: token, tokenSource: source, client: client, userAgent: "neopbx-cli/" + env.Version}
	if o.verbose {
		c.verbose = env.Stderr
	}
	if insecure {
		fmt.Fprintln(env.Stderr, "neopbx: warning: the server's certificate is not checked (--insecure)")
	}
	return c, nil
}

// httpClient makes the client for the server. direct leaves out any
// proxy from the environment (HTTPS_PROXY, HTTP_PROXY).
func httpClient(env *Env, insecure, direct bool, caCert string, timeout time.Duration) (*http.Client, error) {
	transport := env.Transport
	if transport == nil {
		base := http.DefaultTransport.(*http.Transport).Clone()
		base.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		if caCert != "" {
			pem, err := os.ReadFile(caCert)
			if err != nil {
				return nil, fmt.Errorf("read the CA certificate: %v", err)
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pem) {
				return nil, fmt.Errorf("%s holds no PEM certificate", caCert)
			}
			base.TLSClientConfig.RootCAs = pool
		}
		if insecure {
			base.TLSClientConfig.InsecureSkipVerify = true
		}
		// A proxy from the environment sees only an encrypted, checked
		// connection; plain HTTP and --insecure go direct
		if direct {
			base.Proxy = nil
		}
		transport = base
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		// A redirect could send the token elsewhere: none is followed
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

// request is one call of the API.
type request struct {
	method, path string
	query        url.Values
	body         any
	upload       *upload
	// save is the file of --output. A successful answer that is no JSON goes
	// there as it comes, however large it is.
	save string
}

type upload struct {
	field string
	// paths are the files in order; a raw upload has one, a multipart
	// upload sends each as a part named field
	paths  []string
	fields map[string]string
}

// response is an answer of the API.
type response struct {
	status      int
	contentType string
	body        []byte
	header      http.Header
	// saved: the answer is in request.save, size bytes, and body is empty.
	saved bool
	size  int64
}

// isJSON reports whether the answer is JSON.
func (r *response) isJSON() bool {
	return strings.Contains(r.contentType, "json")
}

// maxAnswerBytes is the largest answer the command line reads into memory;
// tests make it smaller.
var maxAnswerBytes int64 = 512 << 20

// do sends a request and reads the whole answer, or saves it (request.save).
func (c *conn) do(ctx context.Context, req request) (*response, error) {
	target := c.url + req.path
	if len(req.query) > 0 {
		target += "?" + req.query.Encode()
	}
	var body io.Reader
	contentType := ""
	switch {
	case req.upload != nil && req.upload.field == "":
		f, err := os.Open(req.upload.paths[0])
		if err != nil {
			return nil, &connError{ExitUsage, fmt.Sprintf("open %s: %v", req.upload.paths[0], err)}
		}
		defer f.Close()
		body, contentType = f, "application/octet-stream"
	case req.upload != nil:
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for k, v := range req.upload.fields {
			if err := w.WriteField(k, v); err != nil {
				return nil, err
			}
		}
		for _, path := range req.upload.paths {
			f, err := os.Open(path)
			if err != nil {
				return nil, &connError{ExitUsage, fmt.Sprintf("open %s: %v", path, err)}
			}
			part, err := w.CreateFormFile(req.upload.field, filepath.Base(path))
			if err == nil {
				_, err = io.Copy(part, f)
			}
			f.Close()
			if err != nil {
				return nil, err
			}
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
		body, contentType = &buf, w.FormDataContentType()
	case req.body != nil:
		data, err := json.Marshal(req.body)
		if err != nil {
			return nil, err
		}
		body, contentType = bytes.NewReader(data), "application/json"
	}
	client := c.client
	var wait *patience
	if req.save != "" {
		// --timeout is for the server's silence, not for a whole download
		wait, ctx = newPatience(ctx, client.Timeout)
		defer wait.end()
		client = &http.Client{Transport: client.Transport, CheckRedirect: client.CheckRedirect}
	}
	httpReq, err := http.NewRequestWithContext(ctx, req.method, target, body)
	if err != nil {
		return nil, &connError{ExitUsage, err.Error()}
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", c.userAgent)
	if contentType != "" {
		httpReq.Header.Set("Content-Type", contentType)
	}
	if c.token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.token)
	}
	start := time.Now()
	res, err := client.Do(httpReq)
	if err != nil {
		err = wait.why(err)
		return nil, &connError{ExitNetwork, fmt.Sprintf("cannot reach %s: %v", c.url, cleanNetError(err))}
	}
	defer res.Body.Close()
	out := &response{status: res.StatusCode, contentType: res.Header.Get("Content-Type"), header: res.Header}
	if req.save != "" && res.StatusCode >= 200 && res.StatusCode < 300 && !out.isJSON() {
		out.saved = true
		if out.size, err = saveAnswer(req.save, res.Body, wait); err != nil {
			return nil, err
		}
	} else {
		out.body, err = io.ReadAll(io.LimitReader(res.Body, maxAnswerBytes+1))
		if err != nil {
			return nil, &connError{ExitNetwork, fmt.Sprintf("reading the answer: %v", wait.why(err))}
		}
		if out.size = int64(len(out.body)); out.size > maxAnswerBytes {
			return nil, &connError{ExitFailed, fmt.Sprintf("the answer has more than %s; save it with --output FILE", humanize.System(time.UTC).Bytes(maxAnswerBytes))}
		}
	}
	if c.verbose != nil {
		system := humanize.System(time.UTC)
		fmt.Fprintf(c.verbose, "> %s %s\n< %d %s (%s, %s ms)\n", req.method, redactQuery(target), res.StatusCode, out.contentType,
			system.Bytes(out.size), system.Int(time.Since(start).Milliseconds()))
	}
	return out, nil
}

// patience ends a request whose answer is saved once the server has sent
// nothing for the time of --timeout, or when the command is interrupted.
type patience struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
	limit  time.Duration
	timer  *time.Timer
}

func newPatience(ctx context.Context, limit time.Duration) (*patience, context.Context) {
	ctx, cancel := context.WithCancelCause(ctx)
	p := &patience{ctx: ctx, cancel: cancel, limit: limit}
	p.timer = time.AfterFunc(limit, func() {
		cancel(fmt.Errorf("the server sent nothing for %s; --timeout waits longer", limit))
	})
	return p, ctx
}

func (p *patience) end() {
	p.timer.Stop()
	p.cancel(nil)
}

// why is what ended the request, else err.
func (p *patience) why(err error) error {
	if p != nil && context.Cause(p.ctx) != nil {
		return context.Cause(p.ctx)
	}
	return err
}

// untilInterrupted ends the request at Ctrl-C and the like, instead of the
// command, until the function it answers is called. A signal the command was
// started without, as nohup does, stays ignored.
func (p *patience) untilInterrupted() func() {
	var sigs []os.Signal
	for _, s := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(s) {
			sigs = append(sigs, s)
		}
	}
	if len(sigs) == 0 {
		// Notify without a signal is for all of them
		return func() {}
	}
	told, done := make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(told, sigs...)
	go func() {
		select {
		case <-told:
			p.cancel(errors.New("interrupted"))
		case <-done:
		}
	}()
	return func() {
		signal.Stop(told)
		close(done)
	}
}

// patientReader reads an answer. Only the time a Read waits counts.
type patientReader struct {
	io.Reader
	p *patience
}

func (r patientReader) Read(b []byte) (int, error) {
	r.p.timer.Reset(r.p.limit)
	n, err := r.Reader.Read(b)
	r.p.timer.Stop()
	if err != nil && err != io.EOF {
		err = r.p.why(err)
	}
	return n, err
}

// saveAnswer writes an answer to path and says how long it is. A file gets
// its name when it is whole, so an answer that breaks off leaves what was
// there. Anything else, such as a pipe or a link, is written as it comes.
func saveAnswer(path string, body io.Reader, wait *patience) (int64, error) {
	failed := func(err error) error { return &connError{ExitFailed, err.Error()} }
	mode := os.FileMode(0o600)
	st, err := os.Lstat(path)
	whole := err != nil || st.Mode().IsRegular()
	if err == nil {
		mode = st.Mode().Perm()
	}
	var f *os.File
	if whole {
		defer wait.untilInterrupted()()
		f, err = os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".partial-*")
	}
	if !whole || err != nil && st != nil {
		// Also a file in a folder that takes no new one
		whole = false
		f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	}
	if err != nil {
		return 0, failed(err)
	}
	n, err := io.Copy(f, patientReader{body, wait})
	if err != nil {
		var disk *os.PathError
		if !errors.As(err, &disk) {
			err = &connError{ExitNetwork, fmt.Sprintf("reading the answer: %v", err)}
		} else {
			err = failed(err)
		}
	}
	if cErr := f.Close(); err == nil && cErr != nil {
		err = failed(cErr)
	}
	if !whole {
		return n, err
	}
	if err == nil {
		if err = errors.Join(os.Chmod(f.Name(), mode), os.Rename(f.Name(), path)); err != nil {
			err = failed(err)
		}
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return n, err
}

// cleanNetError keeps the cause of a network error without the request
// line, which Go puts in front.
func cleanNetError(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err.Error()
	}
	return err.Error()
}

// redactQuery hides values of query keys that look secret in a logged
// address.
func redactQuery(target string) string {
	u, err := url.Parse(target)
	if err != nil {
		return target
	}
	q := u.Query()
	for k := range q {
		lk := strings.ToLower(k)
		if strings.Contains(lk, "token") || strings.Contains(lk, "password") || strings.Contains(lk, "secret") || strings.Contains(lk, "key") {
			q.Set(k, "…")
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// apiError is a refusal of the server, with its exit status.
type apiError struct {
	status int
	msg    string
	code   string
}

func (e *apiError) Error() string { return e.msg }

// exitFor is the exit status for an HTTP status.
func exitFor(status int) int {
	switch {
	case status == 401:
		return ExitAuth
	case status == 403:
		return ExitForbidden
	case status == 404:
		return ExitNotFound
	case status == 400 || status == 409 || status == 413 || status == 422:
		return ExitRejected
	case status == 429:
		return ExitRateLimited
	case status >= 500:
		return ExitServer
	}
	return ExitFailed
}

// failure reads the error of an answer: the envelope's error sentence
// and code, or the start of a text answer.
func (r *response) failure() *apiError {
	e := &apiError{status: r.status}
	if r.isJSON() {
		var body struct {
			Error any    `json:"error"`
			Code  string `json:"code"`
		}
		if json.Unmarshal(r.body, &body) == nil {
			e.msg, _ = body.Error.(string)
			e.code = body.Code
		}
	}
	if e.msg == "" {
		text := strings.TrimSpace(string(r.body))
		if len(text) > 200 || strings.HasPrefix(text, "<") || strings.HasPrefix(text, "{") {
			text = ""
		}
		e.msg = text
	}
	if e.msg == "" {
		e.msg = http.StatusText(r.status)
	}
	if r.status >= 300 && r.status < 400 {
		e.msg = "the server answered with a redirect to " + r.header.Get("Location") + "; check the address (--url)"
	}
	return e
}

// ok reports whether the answer is a success: a 2xx status, and for JSON
// without "success": false.
func (r *response) ok() bool {
	if r.status < 200 || r.status > 299 {
		return false
	}
	if r.isJSON() {
		var body struct {
			Success *bool `json:"success"`
		}
		if json.Unmarshal(r.body, &body) == nil && body.Success != nil && !*body.Success {
			return false
		}
	}
	return true
}
