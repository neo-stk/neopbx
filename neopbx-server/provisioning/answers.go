package provisioning

import "slices"

// AnswersByHeader reports whether NeoPBX sets the model up to answer a page
// or an intercom call by itself. Its file switches on answering by the
// call's Alert-Info or Call-Info header (package ringgroups,
// autoanswer.json) and the maker's setting that refuses calls from anywhere
// but the SIP server: anybody could send the header otherwise. A model whose
// maker documents only one of the two rings.
//
//   - Yealink desk phones: features.intercom.allow and sip.trust_ctrl
//     (V80.14, V83.10 and V86.60). The DECT guides have the second alone, and
//     the guide of the T58A, T58W and CP965 (V86.11) was not read for them.
//   - Snom desk phones: answer_after_policy and filter_registrar.
//   - Mitel: sip allow auto answer and sip whitelist (6.4 SP3).
//
// Grandstream's Accept Incoming SIP from Proxy Only looks at the address in
// the request, which is the phone's own in a call from any phone system, so
// it would refuse every call: those phones ring.
func AnswersByHeader(m *Model) bool {
	switch m.VendorID {
	case "yealink":
		return slices.Contains([]string{"83", "84", "86", "86-noopus", "83-android"}, m.Firmware)
	case "snom":
		return !snomDECT(m) && !snomVtech(m)
	case "mitel":
		return true
	}
	return false
}
