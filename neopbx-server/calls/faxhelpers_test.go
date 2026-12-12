//go:build calls

package calls_test

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// The fax page helpers of the harness (faxpages.go), by the names the
// tests use.
func testPage(t *testing.T) (*document.Page, []byte) { return calls.FaxTestPage(t) }
func samePage(t *testing.T, want *document.Page, got []byte) {
	t.Helper()
	calls.SameFaxPage(t, want, got)
}
func faxContext(t *testing.T) context.Context { return calls.FaxContext(t) }
func waitResult(t *testing.T, ctx context.Context, results chan engine.FaxResult) engine.FaxResult {
	t.Helper()
	return calls.WaitFaxResult(t, ctx, results)
}
