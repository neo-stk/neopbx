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
//     (V80.14, V83.10, V86.60, and V86.11 for the T58A, T58W and CP965). The
//     DECT guides have the second alone.
//   - Snom desk phones: answer_after_policy and filter_registrar.
//   - Mitel: sip allow auto answer and sip whitelist (6.4 SP3).
//   - Panasonic KX-HDV: SIGNALING_AUTO_ANS_ENABLE_n, on from the factory, for
//     an INVITE with answer-after=0, and SIP_DETECT_SSAF_n (2019-02).
//
// The others ring:
//
//   - Grandstream's Accept Incoming SIP from Proxy Only looks at the address in
//     the request, which is the phone's own in a call from any phone system,
//     so it would refuse every call. Authenticate Incoming INVITE would make
//     the server sign in at the phone, which NeoPBX does not do.
//   - The Snom C620 has the limit (trusted_servers) and no switch for
//     answering, the C520 the switch and no limit.
//   - AudioCodes and Avaya document the switch and no limit.
func AnswersByHeader(m *Model) bool {
	switch m.VendorID {
	case "yealink":
		return slices.Contains([]string{"83", "84", "86", "86-noopus", "83-android", "86-android"}, m.Firmware)
	case "snom":
		return !snomDECT(m) && !snomVtech(m)
	case "mitel", "panasonic":
		return true
	}
	return false
}
