package gateway

import (
	"math/rand/v2"
	"net/netip"
	"testing"
	"time"
)

func addressOf(net, i int) netip.Addr {
	return netip.AddrFrom4([4]byte{10, byte(net), byte(i >> 8), byte(i)})
}

func TestNewAddressesOfALargeNetworkGetTheirAnswersInPortions(t *testing.T) {
	n := newcomers{large: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/16")}}
	now := time.Now()
	for i := range 5000 {
		if got := n.admit(addressOf(0, i), now); got != (i < maxNewcomers) {
			t.Fatalf("address %d of the large network: %t", i, got)
		}
		if !n.admit(addressOf(1, i), now) {
			t.Fatalf("address %d outside of it gets no answer", i)
		}
	}
	if !n.admit(addressOf(0, 3), now) {
		t.Fatal("an address that had one gets no second answer")
	}
	// All ask again: as many more get an answer, and no address beside them
	again := 0
	for i := maxNewcomers; i < 5000; i++ {
		if n.admit(addressOf(0, i), now) {
			again++
		}
	}
	if again != maxNewcomers {
		t.Fatalf("%d addresses that ask again get an answer, want %d", again, maxNewcomers)
	}
	if !n.admit(addressOf(0, 4999), now.Add(newcomerTime+time.Second)) {
		t.Fatal("a new address gets no answer later")
	}
}

// A new phone repeats its request, so it gets its answer soon beside many
// other new addresses.
func TestANewPhoneGetsItsAnswerWhenItAsksAgain(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	start := time.Now()
	for phone := range 50 {
		n := newcomers{large: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/16")}}
		asks := []time.Duration{10 * time.Second, 10500 * time.Millisecond, 11500 * time.Millisecond}
		answered := 0
		for i := 0; i < 300*12 && answered == 0; i++ {
			at := time.Duration(i) * time.Second / 300
			for len(asks) > 0 && asks[0] <= at {
				if n.admit(addressOf(0, 65000+phone), start.Add(at)) {
					answered++
				}
				asks = asks[1:]
			}
			n.admit(addressOf(0, r.IntN(65000)), start.Add(at))
		}
		if answered == 0 {
			t.Fatalf("phone %d asked three times without an answer", phone)
		}
	}
}
