package sites

import (
	"context"
	"strconv"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/pbx"
)

// Part is the pbx.Part of remote sites. It runs after the media settings
// and changes each device of a site so Asterisk reaches it through the
// relay: UDP (the relay's sockets toward Asterisk are UDP), the NAT
// helpers on (the relay is a phone behind NAT to Asterisk), no SDES-SRTP
// (the phone speaks plain RTP on its LAN by design and the tunnel is
// encrypted), no ICE.
type Part struct {
	DB *store.DB
}

// Fill implements pbx.Part.
func (p Part) Fill(ctx context.Context, m *pbx.Model) error {
	a, err := Assignments(ctx, p.DB)
	if err != nil {
		return err
	}
	ApplyToDevices(m.Asterisk.Devices, a)
	return nil
}

// ApplyToDevices changes the devices of a site in place.
func ApplyToDevices(devices []astconf.Device, a Assignment) {
	for i := range devices {
		id, err := strconv.ParseInt(devices[i].ID, 10, 64)
		if err != nil {
			continue
		}
		if _, ok := a.Site[id]; !ok {
			continue
		}
		d := &devices[i]
		d.Transport = astconf.TransportUDP
		d.NATOff = false
		d.SRTP, d.SRTPOptional = false, false
		d.ICE = false
	}
}
