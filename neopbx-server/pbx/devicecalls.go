package pbx

import (
	"context"
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// DeviceCall is a call Asterisk has with a device ("dev-5").
type DeviceCall struct {
	Device  string
	Channel asterisk.ChannelID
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
	port, err := s.connectedPort()
	if port == nil {
		return nil, err
	}
	calls, _, err := deviceCalls(ctx, port, of)
	return calls, err
}

// connectedPort is the connection to Asterisk, nil without a service, and ErrNotConnected
// while there is none.
func (s *Service) connectedPort() (asterisk.Port, error) {
	if s == nil {
		return nil, nil
	}
	s.mu.Lock()
	connected := s.st.connected
	s.mu.Unlock()
	if port := s.Port(); port != nil && connected {
		return port, nil
	}
	return nil, ErrNotConnected
}

// errUnread says that Asterisk did not tell what a call is. It may be the one that is to
// end, so it is asked again, and nothing ends on a guess.
var errUnread = errors.New("pbx: Asterisk does not say which call a channel has")

// HangUpDeviceCall ends the call a device began with the INVITE of a SIP Call-ID and CSeq.
// One that is not there is no error, one that could not be read is.
func (s *Service) HangUpDeviceCall(ctx context.Context, device, callID string, seq uint64) error {
	port, err := s.connectedPort()
	if port == nil {
		return err
	}
	return HangUpDeviceCall(ctx, port, device, callID, seq)
}

// HangUpDeviceCall is Service.HangUpDeviceCall over a connection to Asterisk.
func HangUpDeviceCall(ctx context.Context, port asterisk.Port, device, callID string, seq uint64) error {
	calls, unread, err := deviceCalls(ctx, port, func(d string) bool { return d == device })
	for _, c := range calls {
		if c.CallID != callID {
			continue
		}
		// A phone may use the Call-ID for its next call as well
		of, err := port.Variable(ctx, c.Channel, channelInvite)
		n, _, _ := strings.Cut(strings.TrimSpace(of), " ")
		if err != nil || n == "" {
			unread = true
			continue
		}
		if n != strconv.FormatUint(seq, 10) {
			continue
		}
		if err := port.Hangup(ctx, c.Channel, asterisk.CauseNormal); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			return err
		}
		return nil
	}
	if unread {
		return errors.Join(errUnread, err)
	}
	return err
}

// channelInvite is the CSeq of the INVITE a phone began a call with, "2 INVITE". The later
// ones of the same call come after it in Asterisk's list.
const channelInvite = "PJSIP_HEADER(read,CSeq)"

// deviceCalls says besides whether a channel did not tell its call. It may just have ended:
// Asterisk's answer is the same.
func deviceCalls(ctx context.Context, port asterisk.Port, of func(device string) bool) (out []DeviceCall, unread bool, errs error) {
	channels, err := port.Channels(ctx)
	if err != nil {
		return nil, false, err
	}
	var (
		wg sync.WaitGroup
		mu sync.Mutex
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
			} else {
				unread = true
			}
		})
	}
	wg.Wait()
	return out, unread, errs
}

// channelFacts is one question for what a channel's own state does not say: the Call-ID,
// Asterisk's port and the one it sends to, and the formats of its video.
const channelFacts = "EVAL(${CHANNEL(pjsip,call-id)} ${CHANNEL(rtp,src,audio)} ${CHANNEL(rtp,dest,audio)} ${CHANNEL(videonativeformat)})"

func deviceCall(ctx context.Context, port asterisk.Port, ch asterisk.Channel) (DeviceCall, error) {
	ctx, cancel := context.WithTimeout(ctx, readFor)
	defer cancel()
	c := DeviceCall{Channel: ch.ID, Inbound: ch.State == asterisk.StateRing, Up: ch.State == asterisk.StateUp, Dialled: ch.Dialplan.Extension}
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
