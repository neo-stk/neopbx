//go:build calls

package calls_test

import (
	"regexp"
	"strconv"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
)

// Docker starts Asterisk with a limit of 1,024 open files, which 55 to 100 calls use
// up. Asterisk raises it to what the configuration says (#3495).
func TestAsteriskRaisesItsLimitOfOpenFiles(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: outsideUsers()})
	out, err := pbx.Asterisk.CLI(pbx.Context(), "core show settings")
	must(t, err)
	m := regexp.MustCompile(`Maximum open file handles: +(\d+)( \(is\))?`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no limit in\n%s", out)
	}
	if n, _ := strconv.Atoi(m[1]); n != pbx.Config.System.MaxFiles || m[2] != "" {
		t.Errorf("Asterisk may open %s files, the configuration says %d", m[1], pbx.Config.System.MaxFiles)
	}
}
