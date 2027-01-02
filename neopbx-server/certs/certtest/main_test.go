//go:build asterisk

package certtest

import (
	"os"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/calls/sandbox"
)

func TestMain(m *testing.M) { os.Exit(sandbox.Main(m)) }
