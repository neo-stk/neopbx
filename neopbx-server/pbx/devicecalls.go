package pbx

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// DeviceCall is a call Asterisk has with a device ("dev-5").
type DeviceCall struct {
	Device string
	// CallID is the SIP Call-ID.
	CallID string
	// Inbound is a call the device started, to Dialled; Up one that is answered.
	Inbound, Up bool
	Dialled     string
	// Audio and Video are Asterisk's own port and the one it sends to, not valid
	// while there is none.
	Audio, Video [2]netip.AddrPort
}

// ErrNotConnected says that Asterisk cannot be asked yet.
var ErrNotConnected = errors.New("pbx: not connected to Asterisk")

const (
	// readsAtOnce is how many channels are read side by side, over all looks.
	readsAtOnce = 8
	// readFor is how long the answer about one channel may take.
	readFor = 3 * time.Second
)

var channelReads = make(chan struct{}, readsAtOnce)

// DeviceCalls lists the calls of the devices of says yes to. It asks Asterisk once for all
// channels and then once about each of those devices' own, some of them side by side. With an error the list has the calls that could be read.
func (s *Service) DeviceCalls(ctx context.Context, of func(device string) bool) ([]DeviceCall, error) {
	if s == nil {
		return nil, nil
	}
	s.mu.Lock()
	connected := s.st.connected
	s.mu.Unlock()
	port := s.Port()
	if port == nil || !connected {
		return nil, ErrNotConnected
	}
	return deviceCalls(ctx, port, of)
}

func deviceCalls(ctx context.Context, port asterisk.Port, of func(device string) bool) ([]DeviceCall, error) {
	channels, err := port.Channels(ctx)
	if err != nil {
		return nil, err
	}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		out  []DeviceCall
		errs error
	)
	for _, ch := range channels {
		device, ok := strings.CutPrefix(ch.Endpoint(), "PJSIP/")
		if !ok || !of(device) {
			continue
		}
		wg.Go(func() {
			select {
			case channelReads <- struct{}{}:
				defer func() { <-channelReads }()
			case <-ctx.Done():
			}
			c, err := deviceCall(ctx, port, ch)
			c.Device = device
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = errors.Join(errs, err)
			} else if c.CallID != "" {
				out = append(out, c)
			}
		})
	}
	wg.Wait()
	return out, errs
}

// channelFacts is one question for what a channel's own state does not say: the Call-ID,
// Asterisk's port and the one it sends to, and the formats of its video.
const channelFacts = "EVAL(${CHANNEL(pjsip,call-id)} ${CHANNEL(rtp,src,audio)} ${CHANNEL(rtp,dest,audio)} ${CHANNEL(videonativeformat)})"

func deviceCall(ctx context.Context, port asterisk.Port, ch asterisk.Channel) (DeviceCall, error) {
	ctx, cancel := context.WithTimeout(ctx, readFor)
	defer cancel()
	c := DeviceCall{Inbound: ch.State == asterisk.StateRing, Up: ch.State == asterisk.StateUp, Dialled: ch.Dialplan.Extension}
	// Asterisk refuses what the call does not have, as when it just ended
	facts, _ := port.Variable(ctx, ch.ID, channelFacts)
	f := strings.Split(facts, " ")
	if len(f) != 4 {
		return c, ctx.Err()
	}
	c.CallID = f[0]
	for i := range c.Audio {
		c.Audio[i], _ = netip.ParseAddrPort(f[1+i])
	}
	if f[3] != "" && f[3] != "(nothing)" { // in a call without video each question about it logs a warning
		for i, end := range []string{"src", "dest"} {
			at, _ := port.Variable(ctx, ch.ID, "CHANNEL(rtp,"+end+",video)")
			c.Video[i], _ = netip.ParseAddrPort(at)
		}
	}
	return c, ctx.Err()
}
