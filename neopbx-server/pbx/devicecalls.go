package pbx

import (
	"context"
	"errors"
	"net/netip"
	"strings"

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

// errNotConnected says that Asterisk cannot be asked yet.
var errNotConnected = errors.New("pbx: not connected to Asterisk")

// DeviceCalls lists the calls of the devices of says yes to. It asks Asterisk, once for
// each channel there is and a few times more for those of such a device.
func (s *Service) DeviceCalls(ctx context.Context, of func(device string) bool) ([]DeviceCall, error) {
	if s == nil {
		return nil, nil
	}
	s.mu.Lock()
	connected := s.st.connected
	s.mu.Unlock()
	port := s.Port()
	if port == nil || !connected {
		return nil, errNotConnected
	}
	app, err := port.Application(ctx)
	if err != nil {
		return nil, err
	}
	var out []DeviceCall
	for _, id := range app.Channels {
		ch, err := port.Channel(ctx, id)
		switch {
		case errors.Is(err, asterisk.ErrNotFound):
			continue
		case err != nil:
			return nil, err
		}
		device := strings.TrimPrefix(ch.Endpoint(), "PJSIP/")
		if !of(device) {
			continue
		}
		read := func(name string) string {
			// Asterisk refuses what the call does not have, such as video
			v, _ := port.Variable(ctx, id, name)
			return v
		}
		ports := func(kind string) (p [2]netip.AddrPort) {
			for i, end := range []string{"src", "dest"} {
				p[i], _ = netip.ParseAddrPort(read("CHANNEL(rtp," + end + "," + kind + ")"))
			}
			return p
		}
		c := DeviceCall{Device: device, CallID: read("CHANNEL(pjsip,call-id)"), Inbound: ch.State == asterisk.StateRing,
			Up: ch.State == asterisk.StateUp, Dialled: ch.Dialplan.Extension, Audio: ports("audio"), Video: ports("video")}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if c.CallID != "" {
			out = append(out, c)
		}
	}
	return out, nil
}
