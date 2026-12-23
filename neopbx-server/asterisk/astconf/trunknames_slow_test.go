package astconf

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"
)

// A name whose lookup hangs takes no time from the others: a line whose name
// leads to this server is found behind it (#2798).
func TestASlowNameHidesNoOther(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	cfg := Config{Trunks: []Trunk{{ID: "2", Host: "loop.example"}}}
	for i := range 20 {
		cfg.Trunks = append(cfg.Trunks, Trunk{ID: "1", Host: fmt.Sprintf("slow%d.example", i)})
	}
	got := TrunkNameProblems(ctx, cfg, Remember(func(ctx context.Context, name string) ([]netip.Addr, error) {
		if strings.HasPrefix(name, "slow") {
			<-ctx.Done()
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}))
	if len(got) != 1 || got[0].TrunkID != "2" {
		t.Errorf("found %+v, want line 2", got)
	}
}
