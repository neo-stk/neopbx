package provisioning

// The GDS3710 and GDS3712 video door stations (1.0.13.15) and the GDS3702
// and GDS3705 audio ones (1.0.3.18) share one numbered layout, the GDS37xx
// family: four accounts (grandstreamGDSAccounts), one auto answer switch
// for the whole station, and the number the bell button calls.
const (
	// gdsNoAutoAnswer is Disable Auto Answer (0 no, 1 yes)
	gdsNoAutoAnswer = 14580
	// gdsBellNumber is Number Called When Doorbell Pressed (number 1)
	gdsBellNumber = 10462
	// gdsCallMode is Call Mode (0 virtual number, 1 SIP number), on the
	// models with a keypad; the GDS3712 has none
	gdsCallMode = 14856
	// gdsRingTimeout is Ring Timeout: after so many seconds without an
	// answer the station ends its call, 0 to 90, 30 by default (GDS3705
	// and GDS3710 User Manuals). It gets the longest, so the server ends
	// the call wherever it can.
	gdsRingTimeout        = 14847
	gdsLongestRingTimeout = 90
)

// gdsDoor writes the accounts, the station's auto answer and the bell.
// Auto answer is one setting here: the first line's choice is the
// station's. The bell calls what key 1 dials, a speed dial to an
// extension or a ring group; a station whose key 1 is not set keeps the
// number set on it by hand. Opening the door from a call (#1197) and the
// camera picture (#1198) are not provisioned.
func (c *grandstreamConfig) gdsDoor(m *Model, p *Profile, codecs []string, warn func(string, ...any)) error {
	lines := make([]Line, len(p.Lines))
	copy(lines, p.Lines)
	for i := range lines {
		if i > 0 && lines[i].AutoAnswer != lines[0].AutoAnswer {
			warn("the %s answers by itself on every account or on none; line 1 decides", m.Name)
		}
		lines[i].AutoAnswer = false
	}
	q := *p
	q.Lines = lines
	c.numberedAccounts(m, &q, codecs, grandstreamGDSAccounts[:m.Lines], warn)
	if len(p.Lines) > 0 {
		c.integer(gdsNoAutoAnswer, gsBit(!p.Lines[0].AutoAnswer))
	}
	c.integer(gdsRingTimeout, gdsLongestRingTimeout)
	slots, err := placeKeys(p, m)
	if err != nil {
		return err
	}
	for _, key := range slots {
		if !key.Set {
			continue
		}
		switch key.Kind {
		case KeySpeedDial:
			if !digitsOnly(key.Value) {
				return invalid("keys", "the %s bell calls digits only, not %q", m.Name, key.Value)
			}
			c.number(gdsBellNumber, key.Value)
			if m.Vars["call_mode"] == "yes" {
				c.integer(gdsCallMode, 1)
			}
		case KeyNone:
			c.number(gdsBellNumber, "")
		default:
			return invalid("keys", "the %s bell button can only call a number (speed dial)", m.Name)
		}
	}
	return nil
}

func digitsOnly(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
