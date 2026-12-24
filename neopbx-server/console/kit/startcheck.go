package kit

import (
	"crypto/rand"
	"net/http"
	"sync/atomic"
)

// StartCheckHeader carries the token of the server's own look at its health.
const StartCheckHeader = "X-NeoPBX-Start-Check"

// StartCheck keeps GET /api/health from answering 200 while an update is
// not through (package dbupdate): who waits for the new version must not see
// it before its database is in place. The server's own check sends the token.
type StartCheck struct {
	token string
	done  atomic.Bool
}

// NewStartCheck makes a check that holds until Done.
func NewStartCheck() *StartCheck { return &StartCheck{token: rand.Text()} }

// Token is what the server's own check sends in StartCheckHeader.
func (c *StartCheck) Token() string { return c.token }

// Done lets everyone see the health.
func (c *StartCheck) Done() { c.done.Store(true) }

// Holds reports whether r has to wait. Nil never holds.
func (c *StartCheck) Holds(r *http.Request) bool {
	return c != nil && !c.done.Load() && r.Header.Get(StartCheckHeader) != c.token
}
