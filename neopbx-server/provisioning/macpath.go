package provisioning

import (
	"context"
	"strings"
	"time"
)

// macPathUse says whether a phone may still get its own URL on the MAC path
// from an address it is known at, without a window a person opened.
type macPathUse int

const (
	// macPathWindow: only in a window a person opened, or with its maker's
	// certificate.
	macPathWindow macPathUse = iota
	// macPathUntilOwnFile: as macPathWindow once the phone has its own file
	// from a server that knows this rule (keepsToItsFolder). Before that a
	// phone in use still comes here at a start and could lose its settings,
	// or get no new ones, when it is refused.
	macPathUntilOwnFile
	// macPathKnown: from a known address too, because the maker's documents
	// do not say that the phone keeps its settings when it is refused.
	macPathKnown
)

// macPathUseOf is the rule of a model, after its maker's documents.
//
// A phone that got its settings must never lose them because it comes back
// here and is refused. macPathWindow is for the makers where that is known:
//
//   - Grandstream, Panasonic and Auerswald: the phone's file switches DHCP
//     and the other sources off, so a phone with settings does not come back.
//   - Mediatrix runs the script DHCP names. One that is not found is not run
//     and not asked for again (DGW 50.4 Reference Guide, Conf).
//   - Fanvil, Cisco and Alcatel-Lucent Enterprise have no file on this path.
//
// macPathUntilOwnFile is for those whose file tells them to keep to their own
// folder (FileSpec.Keeps):
//
//   - Yealink asks PnP and DHCP before its own URL ("Obtaining the Provisioning
//     Server Address", Auto Provisioning Guide 1.3). It keeps its settings when
//     it is refused, as a value a file leaves out stays: overwrite_mode works in
//     a boot file only, and NeoPBX serves none. That it goes on to its own URL
//     then is not documented, so its file switches the two off.
//   - Avaya clears what it had when it gets J100Supgrade.txt (Open SIP guide
//     4.0.11, "Contents of the settings file"). Its file names its folder as
//     TLSSRVR, which goes before DHCP.
//   - Mitel replaces what it had with what it got last (Administrator Guide
//     6.4 SP3, "Configuration file precedence"). Its file switches the DHCP
//     options off and makes <MAC>.cfg mandatory.
//   - Algo resets what the first file it finds leaves out ("Central
//     Provisioning"). Its file sets a static server.
//   - Snom's desk phones ask setting_server first, the C520 and C620 only
//     after PnP and DHCP, which their file switches off. What an empty common
//     file changes is not documented.
//
// macPathKnown is for Snom's DECT bases, whose guide does not say which source
// comes first, and for AudioCodes, whose manual does not confirm the value
// that keeps the phone away from DHCP.
func macPathUseOf(m *Model) macPathUse {
	switch m.VendorID {
	case "yealink", "avaya", "mitel", "algo":
		return macPathUntilOwnFile
	case "snom":
		if snomDECT(m) {
			return macPathKnown
		}
		return macPathUntilOwnFile
	case "audiocodes":
		return macPathKnown
	}
	return macPathWindow
}

// keepsToItsFolder is LastFetch.Config of a phone that got its own file since
// that file tells it to keep to its own folder (macPathUntilOwnFile). A DECT
// base has the mark of its configuration behind it (configMark).
const keepsToItsFolder = "own-folder"

// knownOnMACPath reports whether an address the phone is known at is enough
// for it on the MAC path.
func knownOnMACPath(m *Model, ph *Phone) bool {
	switch macPathUseOf(m) {
	case macPathKnown:
		return true
	case macPathUntilOwnFile:
		return ph.LastFetch != nil && !strings.HasPrefix(ph.LastFetch.Config, keepsToItsFolder)
	}
	return false
}

// SameStart is how long after a served fetch a refusal with
// ReasonWindowClosed belongs to the same start of the phone: a Mediatrix unit
// asks its own folder and the server DHCP names, one after the other.
const SameStart = 2 * time.Minute

// WaitsForWindow reports whether the phone asked for its own URL since it last
// got a file, and got none because its window is closed.
func (s *Service) WaitsForWindow(ctx context.Context, ph Phone) (bool, error) {
	if ph.WindowAddress == "" && s.now().Before(ph.WindowUntil) {
		return false, nil
	}
	f := FetchFilter{PhoneID: ph.ID, AllDepartments: true}
	if ph.LastFetch != nil {
		f.Since = ph.LastFetch.At.Add(SameStart)
	}
	lines, _, err := s.Store.Fetches(ctx, f, 100, 0)
	if err != nil {
		return false, err
	}
	for _, l := range lines {
		if l.Reason == ReasonWindowClosed {
			return true, nil
		}
	}
	return false, nil
}
