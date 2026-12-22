package pbx

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Opus needs a codec module (codec_opus_open_source.so). When it did not
// load, Asterisk still accepts Opus for a call and then has no way to turn
// it into the other side's codec, so the call is silent. So the service
// asks Asterisk whether it translates Opus before the first apply, after
// every connect and after every reload, and hands that to the parts' Fill
// through the context, as it does with the TLS transport (ServesTLS): the
// configuration and the phones' files then name no Opus (#2650).

type opusKey struct{}

// HasOpus says, inside a Part's Fill, whether the running Asterisk
// translates Opus. Outside an apply of the service it is true.
func HasOpus(ctx context.Context) bool {
	v, ok := ctx.Value(opusKey{}).(bool)
	return !ok || v
}

// WithOpus returns a context in which HasOpus says has: what the service
// hands its source's Fill, and what a test hands a part.
func WithOpus(ctx context.Context, has bool) context.Context {
	return context.WithValue(ctx, opusKey{}, has)
}

// OpusPaths is the command that lists what Asterisk turns Opus into.
const OpusPaths = "core show translation paths opus"

var opusToLinear = regexp.MustCompile(`(?m)^\s*opus:\d+\s+To slin:8000\s*:(.*)$`)

// ParseOpusPaths reads OpusPaths' answer: whether Asterisk turns Opus into
// linear audio, which every call to another codec needs. ok is false when
// the text is not that answer.
func ParseOpusPaths(text string) (has, ok bool) {
	m := opusToLinear.FindStringSubmatch(text)
	if m == nil {
		return false, false
	}
	return strings.Contains(m[1], "->"), true
}

// learnOpus reads whether the running Asterisk translates Opus and reports
// whether that changed, so the codecs have to be written again. While
// Asterisk does not answer, what was known stays.
func (s *Service) learnOpus(ctx context.Context) bool {
	if s.o.Control == nil {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// An Asterisk that still loads its modules has no Opus yet
	if _, err := s.o.Control.Command(cctx, "core waitfullybooted"); err != nil {
		return false
	}
	text, err := s.o.Control.Command(cctx, OpusPaths)
	if err != nil {
		return false
	}
	has, ok := ParseOpusPaths(text)
	if !ok {
		return false
	}
	s.mu.Lock()
	changed := has == s.st.noOpus
	s.st.noOpus = !has
	s.mu.Unlock()
	if changed && has {
		logging.Logf("pbx", "Asterisk has its Opus codec: calls may use Opus")
	} else if changed {
		logging.Logf("pbx", "WARN: Asterisk's Opus codec module did not load: no device or trunk is offered Opus until it has")
	}
	return changed
}

// OpusMissing says the connected Asterisk runs without its Opus module
// (Admin Home's notice).
func (s *Service) OpusMissing() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.connected && s.st.noOpus
}
