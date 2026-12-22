package phonefarm_test

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

func openFiles(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skip("needs /proc/self/fd to count open sockets")
	}
	return len(entries)
}

// TestNoLeaks runs a farm through calls, hold, DTMF, a transfer, TCP,
// WebSocket, DTLS-SRTP and a registration, lets it clean up, and checks that every goroutine and
// socket it started is gone. It does not run in parallel, so nothing else
// starts goroutines meanwhile.
func TestNoLeaks(t *testing.T) {
	baseG := runtime.NumGoroutine()
	baseF := openFiles(t)

	t.Run("farm", func(t *testing.T) {
		reg := phonefarm.NewTestRegistrar(t, map[string]string{"rita": "pw"})
		f := phonefarm.New(t)
		ctx := f.Context()
		rita := f.Phone("rita", phonefarm.Password("pw"), phonefarm.Configure(func(c *phonefarm.Config) { c.Registrar = reg.Addr() }))
		must(t, rita.Register(ctx))
		sub, err := rita.SubscribeMWI(ctx)
		must(t, err)
		_, err = sub.Wait(ctx, nil)
		must(t, err)
		alice, bob, carol := f.Phone("alice"), f.Phone("bob"), f.Phone("carol")
		out, in := connect(t, ctx, alice, bob)
		must(t, out.HearsOnly(ctx, bob.Tone()))
		must(t, out.Hold(ctx))
		must(t, out.Resume(ctx))
		must(t, out.SendDTMF(ctx, "12"))
		must(t, in.WaitDTMF(ctx, "12"))
		must(t, in.Transfer(ctx, carol.URI()))
		ca, err := carol.WaitCall(ctx)
		must(t, err)
		must(t, ca.Answer(ctx))
		must(t, in.WaitEnded(ctx))
		// One call is left up for Close to end, and one rings unanswered.
		dave := f.Phone("dave")
		_, err = dave.Dial(ctx, bob.URI())
		must(t, err)
		_, err = bob.WaitCall(ctx)
		must(t, err)

		ft := phonefarm.New(t, phonefarm.WithTransport(phonefarm.TCP))
		x, y := ft.Phone("xavier"), ft.Phone("yvonne")
		xo, _ := connect(t, ctx, x, y)
		must(t, xo.HearsOnly(ctx, y.Tone()))

		fw := phonefarm.New(t, phonefarm.WithTransport(phonefarm.WS))
		w1, w2 := fw.Phone("walter"), fw.Phone("wanda")
		wo, _ := connect(t, ctx, w1, w2)
		must(t, wo.HearsOnly(ctx, w2.Tone()))

		d1, d2 := fw.Phone("dora", webRTC(t)), fw.Phone("dirk", webRTC(t))
		do, _ := connect(t, ctx, d1, d2)
		must(t, do.HearsOnly(ctx, d2.Tone()))
	})

	deadline := time.Now().Add(10 * time.Second)
	for {
		g, f := runtime.NumGoroutine(), openFiles(t)
		if g <= baseG && f <= baseF {
			return
		}
		if time.Now().After(deadline) {
			buf := make([]byte, 1<<20)
			n := runtime.Stack(buf, true)
			var ours []string
			for _, s := range strings.Split(string(buf[:n]), "\n\n") {
				if strings.Contains(s, "phonefarm") || strings.Contains(s, "sipgo") {
					ours = append(ours, s)
				}
			}
			t.Fatalf("after cleanup %d goroutines (before %d) and %d open files (before %d); farm goroutines:\n%s",
				g, baseG, f, baseF, strings.Join(ours, "\n\n"))
		}
		time.Sleep(10 * time.Millisecond)
	}
}
