//go:build calls

package calls_test

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// lockedAfter is a little more than the time in which Asterisk learns where
// a call's audio comes from (STRICT_RTP_LEARN_TIMEOUT).
const lockedAfter = 6 * time.Second

// A web phone's audio may come from another address in the middle of a call,
// as when it goes from Wi-Fi to mobile data, also when it was muted
// meanwhile and sent nothing. The server follows it there once a packet
// passed its signature check, and a packet counts once, as does a key. A
// phone without DTLS-SRTP is heard from the address it began with (#3314).
func TestAWebPhonesAudioFollowsItToAnotherAddress(t *testing.T) {
	t.Parallel()
	exts := []calls.Extension{
		{ID: "web", Number: "201", Name: "Web Example", Devices: []calls.Device{{ID: "w1", WebRTC: true, FarmPhone: true}}},
		{ID: "plain", Number: "202", Name: "Plain Example", Devices: []calls.Device{{ID: "p1"}}},
		{ID: "sdes", Number: "203", Name: "Secure Example", Devices: []calls.Device{{ID: "s1", SRTP: true}}},
	}
	const desks = 12
	for i := range desks {
		exts = append(exts, calls.Extension{ID: fmt.Sprintf("desk%d", i), Number: fmt.Sprint(210 + i), Name: fmt.Sprintf("Desk %d", i),
			Devices: []calls.Device{{ID: fmt.Sprintf("d%d", i)}}})
	}
	pbx := calls.Start(t, calls.Setup{Extensions: exts, PhoneTimeout: 100 * time.Second})
	ctx, cancel := context.WithTimeout(pbx.Context(), 100*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	next := 0
	check := func(name, from string, run func(out, in *phonefarm.Call, tone, desk float64) error) {
		phone, desk := pbx.Phone(from), pbx.Phone(fmt.Sprintf("d%d", next))
		out, err := phone.Dial(ctx, fmt.Sprint(210+next))
		must(t, err)
		next++
		in, err := desk.WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		must(t, out.HearsOnly(ctx, desk.Tone()))
		must(t, in.HearsOnly(ctx, phone.Tone()))
		wg.Go(func() {
			time.Sleep(lockedAfter)
			if err := run(out, in, phone.Tone(), desk.Tone()); err != nil {
				t.Errorf("%s: %v", name, err)
			}
			if err := in.Hangup(ctx); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		})
	}
	// both waits a short time for the sound in both directions, once what
	// was heard before the change is over.
	both := func(out, in *phonefarm.Call, tone, desk float64) error {
		time.Sleep(time.Second)
		soon, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		if err := in.HearsOnly(soon, tone); err != nil {
			return fmt.Errorf("from the phone: %w", err)
		}
		if err := out.HearsOnly(soon, desk); err != nil {
			return fmt.Errorf("to the phone: %w", err)
		}
		return nil
	}

	check("muted while it changes the network", "w1", func(out, in *phonefarm.Call, tone, desk float64) error {
		out.PauseRTP(true)
		if err := out.ChangeNetwork(ctx); err != nil {
			return err
		}
		if err := out.HearsOnly(ctx, desk); err != nil {
			return fmt.Errorf("to the phone while muted: %w", err)
		}
		time.Sleep(30 * time.Second)
		out.PauseRTP(false)
		return both(out, in, tone, desk)
	})
	check("speaking while it changes the network", "w1", func(out, in *phonefarm.Call, tone, desk float64) error {
		if err := out.ChangeNetwork(ctx); err != nil {
			return err
		}
		if err := both(out, in, tone, desk); err != nil {
			return err
		}
		time.Sleep(lockedAfter)
		return both(out, in, tone, desk)
	})
	check("another port without a word", "w1", func(out, in *phonefarm.Call, tone, _ float64) error {
		if err := out.MoveMedia(); err != nil {
			return err
		}
		time.Sleep(time.Second)
		soon, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		return in.HearsOnly(soon, tone)
	})
	// Packets that come from two addresses, or twice: the call stays as it
	// is, and nothing goes to the second address.
	type send func(pkt []byte, phone, other func(pkt []byte))
	unsigned := func(pkt []byte) []byte {
		pkt = slices.Clone(pkt)
		pkt[len(pkt)-1] ^= 0xFF
		return pkt
	}
	twice := func(pkt []byte, phone, _ func([]byte)) { phone(pkt); phone(pkt) }
	turn, first := 0, 0
	for _, c := range []struct {
		name, from string
		send       send
	}{
		{"packets without the call's signature from another address", "w1", func(pkt []byte, phone, other func([]byte)) { phone(pkt); other(unsigned(pkt)) }},
		{"each packet from both addresses", "w1", func(pkt []byte, phone, other func([]byte)) { phone(pkt); other(pkt) }},
		{"every second packet first from the other address", "w1", func(pkt []byte, phone, other func([]byte)) {
			if first++; first%2 == 0 {
				other(pkt)
				time.Sleep(2 * time.Millisecond)
			}
			phone(pkt)
		}},
		{"two addresses in turn", "w1", func(pkt []byte, phone, other func([]byte)) {
			if turn++; turn%2 == 0 {
				phone = other
			}
			phone(pkt)
		}},
		{"each packet twice", "w1", twice},
		{"a phone with SDES, each packet twice", "s1", twice},
	} {
		check(c.name, c.from, func(out, in *phonefarm.Call, tone, desk float64) error {
			other, err := net.ListenUDP("udp", nil)
			if err != nil {
				return err
			}
			defer other.Close()
			var got atomic.Int64
			go func() {
				buf := make([]byte, 2048)
				for {
					if _, _, err := other.ReadFromUDP(buf); err != nil {
						return
					}
					got.Add(1)
				}
			}()
			out.SendMediaWith(func(pkt []byte, from *net.UDPConn, to *net.UDPAddr) {
				c.send(pkt, func(pkt []byte) { _, _ = from.WriteToUDP(pkt, to) }, func(pkt []byte) { _, _ = other.WriteToUDP(pkt, to) })
			})
			sent, heard := out.Stats().PacketsSent, in.Stats().PacketsReceived
			time.Sleep(4 * time.Second)
			sent, heard = out.Stats().PacketsSent-sent, in.Stats().PacketsReceived-heard
			if sent < 50 || heard < sent*9/10 || heard > sent*11/10 {
				return fmt.Errorf("%d packets reached the other side of the %d the phone sent", heard, sent)
			}
			if err := both(out, in, tone, desk); err != nil {
				return err
			}
			const keys = "5539"
			if err := out.SendDTMF(ctx, keys); err != nil {
				return err
			}
			time.Sleep(time.Second)
			if got := in.DTMF(); got != keys {
				return fmt.Errorf("the other side got the keys %q, want %q", got, keys)
			}
			out.SendMediaWith(nil)
			if n := got.Load(); n > 0 {
				return fmt.Errorf("%d packets went to the other address", n)
			}
			return both(out, in, tone, desk)
		})
	}
	check("a key held while it changes the network", "w1", func(out, in *phonefarm.Call, tone, desk float64) error {
		held := make(chan error, 1)
		go func() { held <- out.HoldDTMF(ctx, "7", 2*time.Second) }()
		time.Sleep(500 * time.Millisecond)
		if err := out.ChangeNetwork(ctx); err != nil {
			return err
		}
		if err := <-held; err != nil {
			return err
		}
		time.Sleep(500 * time.Millisecond)
		if got := in.DTMF(); got != "7" {
			return fmt.Errorf("the other side got the keys %q, want \"7\"", got)
		}
		return both(out, in, tone, desk)
	})
	// All packets of a key have its time stamp, and its end goes out three
	// times. The very last packet arrives a moment later, from the other
	// address. The first key only shows how many there are.
	check("a key whose last packet comes from another address", "w1", func(out, in *phonefarm.Call, tone, desk float64) error {
		other, err := net.ListenUDP("udp", nil)
		if err != nil {
			return err
		}
		defer other.Close()
		var stamp uint32
		var late atomic.Int64
		n, all := 0, 0
		out.SendMediaWith(func(pkt []byte, from *net.UDPConn, to *net.UDPAddr) {
			if ts := binary.BigEndian.Uint32(pkt[4:]); ts == stamp {
				n++
			} else {
				if n > 1 && all == 0 {
					all = n
				}
				stamp, n = ts, 1
			}
			if n > 1 && n == all {
				pkt = slices.Clone(pkt)
				time.AfterFunc(150*time.Millisecond, func() { late.Add(1); _, _ = other.WriteToUDP(pkt, to) })
				return
			}
			_, _ = from.WriteToUDP(pkt, to)
		})
		const keys = "5539"
		for _, k := range keys {
			if err := out.SendDTMF(ctx, string(k)); err != nil {
				return err
			}
			time.Sleep(500 * time.Millisecond)
		}
		if n := late.Load(); n != int64(len(keys)-1) {
			return fmt.Errorf("%d late packets went out, want %d", n, len(keys)-1)
		}
		if got := in.DTMF(); got != keys {
			return fmt.Errorf("the other side got the keys %q, want %q", got, keys)
		}
		out.SendMediaWith(nil)
		return both(out, in, tone, desk)
	})
	check("a plain phone from another address", "p1", func(out, in *phonefarm.Call, _, _ float64) error {
		if err := out.MoveMedia(); err != nil {
			return err
		}
		time.Sleep(time.Second)
		before := in.Stats().PacketsReceived
		time.Sleep(lockedAfter + 2*time.Second)
		if n := in.Stats().PacketsReceived - before; n > 0 {
			return fmt.Errorf("%d packets from the other address were let through", n)
		}
		return nil
	})
	wg.Wait()
	pbx.AssertIdle(ctx)
}
