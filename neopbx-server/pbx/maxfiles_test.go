package pbx

import (
	"math"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// Asterisk asks for as many open files as the system lets it have, and no more: with too
// many it stays at the default, which 55 to 100 calls use up (#3495).
func TestAsteriskGetsTheOpenFilesItMayHave(t *testing.T) {
	for limit, want := range map[uint64]int{0: 65536, 4096: 4096, 65536: 65536, 524288: 65536, math.MaxUint64: 65536} {
		if got := maxFiles(65536, limit); got != want {
			t.Errorf("with a limit of %d: %d, want %d", limit, got, want)
		}
	}
	cfg, err := config.Load(func(k string) string { return map[string]string{"NEOPBX_DATA_DIR": "/srv/neopbx"}[k] }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := SystemConfig(cfg, "test-only-ari-password-0123456789", Modules()).System.MaxFiles, maxFiles(astconf.Defaults().System.MaxFiles, fileLimit()); got != want || got < 1024 {
		t.Errorf("maxfiles %d, want %d", got, want)
	}
}
