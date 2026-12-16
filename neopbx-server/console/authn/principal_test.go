package authn

import (
	"context"
	"reflect"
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

// Whether this is a test binary is Go's own word (testing.Testing, set by
// the link step of go test), so no server build takes a principal from
// anywhere but the middleware.
func TestOnlyGoTestMakesATestBinary(t *testing.T) {
	if reflect.ValueOf(inTestBinary).Pointer() != reflect.ValueOf(testing.Testing).Pointer() {
		t.Fatal("inTestBinary is not testing.Testing")
	}
}
