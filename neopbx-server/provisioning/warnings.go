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
)

// warningText is a warning's English sentence, for the drivers' warn, and
// the names of its values in the sentence's order.
type warningText struct {
	format string
	vars   []string
}

var warningTexts = map[string]warningText{
	// Luxembourg's tones are Germany's (ITU E.180)
	WarnNoTones: {"%s has no tones for the country %s, so the phone keeps its own. To change that, set the tone country to a neighbour with the same tones, for example Germany for Luxembourg",
		[]string{"vendor", "country"}},
	WarnCodecMissing: {"the %s has no codec %s", []string{"model", "codec"}},
	WarnNoCodec: {"the %s has none of the codecs its device takes, so its calls fail; give the device one of %s in the media settings",
		[]string{"model", "codecs"}},
	WarnFirmwareAddress: {"the firmware address %s is on no host phones may load firmware from, so the file leaves it out", []string{"url"}},
	WarnDoorCode:        {"set the door's code on the %s itself too: NeoPBX does not write it into its file", []string{"model"}},
	WarnIPUIMissing:     {"handset %d has no IPUI yet, so the base does not take it in", []string{"slot"}},
	WarnHistoryStays: {"the %s keeps its list of calls when the next person logs in, so they see the calls of the one before; clear it on the phone",
		[]string{"model"}},
	WarnSyslogOutside: {"the log server %s is outside the server's networks or its name is unknown, so the file leaves it out", []string{"host"}},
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
