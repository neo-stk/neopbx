package provisioning

import (
	"fmt"
	"strings"
)

// Warning is something of a phone's profile its model or driver cannot
// carry, by a code and its values, so the console says it in the reader's
// language (server.provisioning.warning.<code>, #1285).
type Warning struct {
	Code string
	Vars map[string]string
}

// The codes. The drivers' other warnings are still English sentences only.
const (
	// WarnNoTones: the vendor has no tones for the phone's country, so the
	// phone keeps its own.
	WarnNoTones = "no_tones"
	// WarnCodecMissing: the model lacks one of the device's codecs, which
	// the file leaves out.
	WarnCodecMissing = "codec_missing"
	// WarnNoCodec: the model has none of the device's codecs.
	WarnNoCodec = "no_codec"
	// WarnFirmwareAddress: the firmware address is on no host phones may
	// load firmware from (Settings.CheckFirmware), so the file leaves it out.
	WarnFirmwareAddress = "firmware_address"
	// WarnSyslogOutside: the log server is outside the server's networks,
	// which the provisioning settings do not allow, or its name is unknown.
	WarnSyslogOutside = "syslog_outside"
	// WarnDoorCode: the model's file has no setting for the code its door
	// opens on, so it is set on the station too.
	WarnDoorCode = "door_code"
	// WarnIPUIMissing: a handset of a multi-cell system has no IPUI, so its
	// manager does not register it.
	WarnIPUIMissing = "ipui_missing"
	// WarnHistoryStays: a shared phone keeps its list of calls from one
	// person to the next, because the model's file has no setting for it.
	WarnHistoryStays = "history_stays"
	// WarnServerUnchecked: the server's certificate is not from a public
	// authority and the model cannot be given the authority, so its file
	// turns the check of the server off.
	WarnServerUnchecked = "server_unchecked"
	// WarnAuthorityByHand: the same, for a model whose maker documents no
	// setting: the authority is loaded on the phone.
	WarnAuthorityByHand = "authority_by_hand"
	// WarnAuthorityMissing: the server does not have the authority of its
	// certificate, so it cannot hand it to phones.
	WarnAuthorityMissing = "authority_missing"
	// WarnAuthorityOnePlace: the server's certificate is about to change, and
	// the model cannot hold the next one's authority next to the one in use.
	WarnAuthorityOnePlace = "authority_one_place"
	// WarnCertificateName: the server's certificate does not name the host
	// the phone reaches it by, so the phone refuses it.
	WarnCertificateName = "certificate_name"
)

// sameTones is the country whose dial, busy, congestion and ringing tones a
// country has, for a maker that lacks the country's own: only where the ITU's
// list gives all four the same frequency and cadence (Various tones used in
// national networks, E.180, 1 May 2010). Poland's are not the Netherlands' or
// Norway's: its congestion tone is slower.
var sameTones = map[string]string{"LU": "DE"}

// warningText is a warning's English sentence, for the drivers' warn, and
// the names of its values in the sentence's order.
type warningText struct {
	format string
	vars   []string
}

var warningTexts = map[string]warningText{
	WarnNoTones: {"%s has no tones for the country %s, so the phone keeps its own. To change that, set the tone country to one with similar tones",
		[]string{"vendor", "country"}},
	WarnCodecMissing: {"the %s has no codec %s", []string{"model", "codec"}},
	WarnNoCodec: {"the %s has none of the codecs its device takes, so its calls fail; give the device one of %s in the media settings",
		[]string{"model", "codecs"}},
	WarnFirmwareAddress: {"the firmware address %s is on no host phones may load firmware from, so the file leaves it out", []string{"url"}},
	WarnDoorCode:        {"set the door's code on the %s itself too: NeoPBX does not write it into its file", []string{"model"}},
	WarnIPUIMissing:     {"handset %d has no IPUI yet, so the base does not take it in", []string{"slot"}},
	WarnHistoryStays: {"the %s keeps its list of calls when the next person logs in, so they see the calls of the one before; clear it on the phone",
		[]string{"model"}},
	WarnServerUnchecked: {"the %s does not check the server's certificate: it is not from a public authority, and nothing hands this model the server's own. Use a certificate from a public authority, for example Let's Encrypt, to turn the check on",
		[]string{"model"}},
	WarnAuthorityByHand: {"load the server's certificate authority on the %s itself, or use a certificate from a public authority, for example Let's Encrypt: its maker names no setting for the file",
		[]string{"model"}},
	WarnAuthorityMissing: {"the %s cannot check the server's certificate: the server does not have the authority that signed it. Add the authority's certificate to the end of the certificate file",
		[]string{"model"}},
	WarnAuthorityOnePlace: {"the %s holds one certificate authority by its maker's documents, and the server's certificate is about to change to one of another. Load the next authority on the phone right after the change",
		[]string{"model"}},
	WarnCertificateName: {"the server's certificate does not name %s, the address the phone uses, so the phone refuses the server", []string{"host"}},
	WarnSyslogOutside:   {"the log server %s is outside the server's networks or its name is unknown, so the file leaves it out", []string{"host"}},
}

// warnCode warns with a code: the sentence and values go through a
// driver's warn, which codedWarning reads back.
func warnCode(warn func(string, ...any), code string, args ...any) {
	warn(warningTexts[code].format, args...)
}

// codedWarning is the warning of a sentence and its values, when it has a
// code.
func codedWarning(format string, args []any) (Warning, bool) {
	for code, t := range warningTexts {
		if t.format != format || len(t.vars) != len(args) {
			continue
		}
		w := Warning{Code: code, Vars: map[string]string{}}
		for i, name := range t.vars {
			w.Vars[name] = strings.TrimSpace(fmt.Sprint(args[i]))
		}
		return w, true
	}
	return Warning{}, false
}
