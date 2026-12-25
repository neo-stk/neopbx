package engine

import (
	"context"
	"errors"
	"runtime"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// A request that ends while the loop still works on it shares no result with
// the loop: the race detector finds one that does (#2894).
func TestARequestThatEndsSharesNothingWithTheLoop(t *testing.T) {
	for name, ask := range map[string]func(ctx context.Context, e *Engine) error{
		"Conference":   func(ctx context.Context, e *Engine) error { _, err := e.Conference(ctx, "r1"); return err },
		"DeviceMoving": func(ctx context.Context, e *Engine) error { _, err := e.DeviceMoving(ctx, "x1"); return err },
		"DeviceInCall": func(ctx context.Context, e *Engine) error { _, err := e.DeviceInCall(ctx, "a1"); return err },
		"HangUpDevice": func(ctx context.Context, e *Engine) error { _, err := e.HangUpDevice(ctx, "a1", nil); return err },
		"EndOtherCalls": func(ctx context.Context, e *Engine) error {
			_, err := e.EndOtherCalls(ctx, "a1", nil)
			return err
		},
		"MoveCall": func(ctx context.Context, e *Engine) error {
			_, err := e.MoveCall(ctx, MoveRequest{CallID: "c1"})
			return err
		},
		"OwnCalls": func(ctx context.Context, e *Engine) error {
			_, err := e.OwnCalls(ctx, Person{{ExtensionID: "alice"}})
			return err
		},
		"AnswerPending": func(ctx context.Context, e *Engine) error {
			_, err := e.AnswerPending(ctx, AnswerPendingRequest{CallID: "c1"})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
			s.a1.Dial("202")
			s.settle()
			busy, free := make(chan struct{}), make(chan struct{})
			s.eng.post(func() { close(busy); <-free })
			<-busy
			ctx, cancel := context.WithCancel(t.Context())
			answer := make(chan error, 1)
			go func() { answer <- ask(ctx, s.eng) }()
			for len(s.eng.inbox) == 0 { // until the request waits for the loop
				runtime.Gosched()
			}
			cancel()
			close(free)
			// The loop may have been faster than the end of the request
			if err := <-answer; err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, ErrNotAnswered) && !errors.Is(err, ErrDeviceNotMine) {
				t.Fatal(err)
			}
			s.settle()
			s.a1.HangUp()
			s.settle()
		})
	}
}
