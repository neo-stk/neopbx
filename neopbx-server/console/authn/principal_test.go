package authn

import (
	"context"
	"testing"
)

// Outside a test binary WithPrincipal panics: in the server only the
// middleware says who a request is from, since a person's own proof rests
// on it (decision P151e).
func TestWithPrincipalPanicsOutsideATestBinary(t *testing.T) {
	was := inTestBinary
	inTestBinary = func() bool { return false }
	t.Cleanup(func() { inTestBinary = was })
	defer func() {
		if recover() == nil {
			t.Error("WithPrincipal put a principal into a request outside a test binary")
		}
	}()
	WithPrincipal(context.Background(), &Principal{})
}
