package pbx

import (
	"context"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// A line that signs in for a whole block of numbers (RFC 6140, #211) needs
// an option only NeoPBX's Asterisk from level LevelBulkRegistration knows.
// Any other Asterisk refuses the whole registration over it, and the line
// would be down. So the service reads the build before the first apply and
// after every connect, and hands what it can do to the parts' Fill through
// the context, as it does with the TLS transport (ServesTLS).

type bulkRegistrationKey struct{}

// BulkRegistration says, inside a Part's Fill, whether the running Asterisk
// can sign a line in for a block of numbers. Outside an apply of the
// service it is true, and the configuration alone decides.
func BulkRegistration(ctx context.Context) bool {
	v, ok := ctx.Value(bulkRegistrationKey{}).(bool)
	return !ok || v
}

// WithBulkRegistration returns a context in which BulkRegistration says
// can: what the service hands its source's Fill, and what a test hands a
// part.
func WithBulkRegistration(ctx context.Context, can bool) context.Context {
	return context.WithValue(ctx, bulkRegistrationKey{}, can)
}

// learnBulkRegistration reads whether the running Asterisk can sign a line
// in for a block of numbers, and reports whether that changed, so the lines
// have to be written again. An Asterisk that does not run or does not answer
// counts as the one this server expects: it reads the files when it starts,
// and the next connect asks again.
func (s *Service) learnBulkRegistration(ctx context.Context) bool {
	b, err := s.AsteriskBuild(ctx)
	can := err != nil || b.Level >= LevelBulkRegistration
	s.mu.Lock()
	changed := can == s.st.noBulkRegistration
	s.st.noBulkRegistration = !can
	s.mu.Unlock()
	if changed && can {
		logging.Logf("pbx", "Asterisk can sign a line in for a block of numbers")
	} else if changed {
		logging.Logf("pbx", "WARN: this Asterisk cannot sign a line in for a block of numbers (level %d, it needs %d)", b.Level, LevelBulkRegistration)
	}
	return changed
}
