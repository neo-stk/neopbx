package astconf

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// anyNumber matches every dialled string that starts with a digit, "*", "#",
// "+" or an opening bracket ("(0049) 112", as a contact or a tel: link may
// carry a number). It does not match the special extensions (h, i, s, t),
// which a pattern such as "_." would.
const anyNumber = "_[0-9*#+(]!"

// deviceNumber matches every string a device dials that starts with a
// digit, "*", "#", "+" or a separator the engine drops when it reads a
// number: "(", ")", and the range from "." to "9", which holds "." and
// the digits and covers "/" without writing it (in an extension name it
// starts the caller ID part). A "-" needs no place in it: Asterisk skips
// a dash in the dialled string while it matches. A "," is left out (it
// lies between "+" and "-"): a string that starts with one is no number
// to the engine, and it gets 404 at the entry, as before. The failsafe's
// reading runs under the same pattern, so a string with a separator in
// front is read there without a jump (#1972).
const deviceNumber = "_[()*+#.-9]!"

// separatorFirst are the patterns of a dialled string that starts with a
// separator deviceNumber does not take: a space, and the no-break space
// and the dashes and spaces text carries (numbering.TypographicSeparators).
// What either would read as an emergency number reaches them, also pasted
// as " 112" (P158a (1), #1957). The last set holds every byte of those
// characters, so a string that starts with one of their bytes alone (0x80,
// 0x90 or 0xA0) enters too; the engine and the failsafe read it as they
// read any byte. None matches a letter, so none matches a special
// extension (h, i, s, t). Tabs, line breaks and the other control
// characters cannot be written into the dialplan (confWriter refuses
// them), so a string that starts with one still matches nothing.
func separatorFirst() []string {
	set := "\u00a0"
	seen := map[byte]bool{set[0]: true}
	for _, t := range numbering.TypographicSeparators {
		if !seen[t[0]] {
			seen[t[0]] = true
			set += t
		}
	}
	return []string{"_[ ]!", "_[" + set + "]!"}
}

// dialledVar holds a dialled string without the characters people write
// numbers with, in the failsafe.
const dialledVar = "NPBX_DIALLED"

// safeExten is the dialled string for a Goto's argument: GotoIf and Goto
// split their arguments at commas and colons. Both become an x, as does
// an X. Each of these ends the number for the engine
// (numbering.NumberEnds), and the failsafe ends it at the first x.
const safeExten = `${REPLACE(EXTEN,\,:X,x)}`

// utf8Classes sort the bytes of a string for the entry's check of valid
// UTF-8 (#1933): each range of bytes becomes one ASCII letter (REPLACE,
// which reads \xNN escapes), and utf8Sequence then reads the letters. A
// string that is not valid UTF-8 is refused at the entry. The check needs
// no locale: Asterisk's REGEX reads bytes as the process's locale says.
var utf8Classes = []struct {
	letter byte
	lo, hi byte
}{
	{'z', 0x01, 0x7f},                                       // ASCII first, so the letters below stay as they are
	{'a', 0x80, 0x8f}, {'b', 0x90, 0x9f}, {'c', 0xa0, 0xbf}, // continuation bytes
	{'x', 0xc0, 0xc1}, {'d', 0xc2, 0xdf}, // a two-byte lead, overlong ones never
	{'e', 0xe0, 0xe0}, {'f', 0xe1, 0xec}, {'g', 0xed, 0xed}, {'f', 0xee, 0xef},
	{'h', 0xf0, 0xf0}, {'i', 0xf1, 0xf3}, {'j', 0xf4, 0xf4}, {'x', 0xf5, 0xff},
}

// utf8Sequence holds for the letters of valid UTF-8: no lone or overlong
// sequence, no surrogate, nothing above U+10FFFF.
const utf8Sequence = "^(z|d[abc]|ec[abc]|f[abc][abc]|g[ab][abc]|h[bc][abc][abc]|i[abc][abc][abc]|ja[abc][abc])*$"

// utf8Var holds the letters of a string while the check classifies it.
const utf8Var = "NPBX_UTF8"

// utf8StringVar carries the string to check into the check context (a
// Gosub's own EXTEN is "s"); utf8BadVar is the check's verdict: "1" when
// the string is not valid UTF-8.
const (
	utf8StringVar = "NPBX_UTF8_STRING"
	utf8BadVar    = "NPBX_UTF8_BAD"
)

// UTF8CheckContext holds the one copy of the letter check that every entry
// calls with Gosub, so the check is written once, not per extension.
const UTF8CheckContext = "neopbx-utf8-check"

// utf8CheckSteps are the dialplan steps that leave the letters of value in
// utf8Var; value is a dialplan expression such as "${EXTEN}". Each Set
// turns one byte range into its letter.
func utf8CheckSteps(value string) []string {
	steps := []string{fmt.Sprintf("Set(%s=%s)", utf8Var, value)}
	for _, c := range utf8Classes {
		var find strings.Builder
		for b := int(c.lo); b <= int(c.hi); b++ {
			fmt.Fprintf(&find, `\\x%02x`, b)
		}
		steps = append(steps, fmt.Sprintf("Set(%s=${REPLACE(%s,%s,%c)})", utf8Var, utf8Var, find.String(), c.letter))
	}
	return steps
}

// utf8ASCII holds when value has no byte above 0x7F: the dialled string
// and the Call-ID of every ordinary call. Such a string is valid UTF-8 and
// needs no other step; nothing is set, so nothing is logged. A Call-ID
// with any other byte is refused: SIP allows only ASCII in it.
func utf8ASCII(value string) string {
	return fmt.Sprintf(`$[${LEN(${FILTER(\x80-\xff,%s)})} = 0]`, value)
}

// utf8Quick is the check that needs no variable: REGEX("^.*$") on the raw
// string. Where Asterisk reads strings as UTF-8, "." takes no invalid
// byte, so a bad string gives 0 and is refused at once, before it is set
// into any variable. Where it reads bytes (a C locale) the quick check
// passes everything, and the letter check (utf8Classes) decides; it is
// the one that holds in every locale.
func utf8Quick(value string) string {
	return fmt.Sprintf(`${REGEX("^.*$" %s)}`, value)
}

// refusalLog is the one line the server writes for a call the entry
// refuses; it names the channel and nothing that came from the wire.
const refusalLog = "Refused a call whose number is not valid UTF-8 or whose Call-ID is not ASCII on ${CHANNEL}"

// pjsipNext is the label after the dialled string's check: the Call-ID's
// check on a PJSIP channel, Stasis on any other (a Local channel of a
// transfer has no Call-ID, and reading one there logs an error).
const pjsipNext = `${IF($["${CHANNEL(channeltype)}" = "PJSIP"]?callid:enter)}`

// utf8Entry writes the steps of an entry that check the dialled string
// value. The first step decides the common cases: an ASCII value goes on
// to the Call-ID's check (pjsipNext), one the quick check finds bad goes
// to bad. Every step a channel with a bad string runs makes Asterisk log,
// so a bad string reaches bad after this one step. Any other value (valid
// UTF-8 in a UTF-8 locale, or any value in a C locale) is set into
// utf8StringVar for the letter check, which goes to bad when it is not
// valid UTF-8.
func utf8Entry(line func(string), value string) {
	line(fmt.Sprintf("GotoIf(%s?%s:${IF($[%s]?letters:bad)})", utf8ASCII(value), pjsipNext, utf8Quick(value)))
	line(fmt.Sprintf("(letters),Set(%s=%s)", utf8StringVar, value))
	line(fmt.Sprintf("Gosub(%s,s,1)", UTF8CheckContext))
	line(fmt.Sprintf(`GotoIf($["${%s}" = "1"]?bad:%s)`, utf8BadVar, pjsipNext))
}

// CallerNumberContext cuts an inbound caller number at its first byte that
// is not ASCII (#1944). Asterisk hands the engine no caller number at all
// for one with such bytes, so a blocked number with a byte added would
// reach the engine as an anonymous caller. Cut, it reaches the engine as
// the number, which reads it and checks it against the block list.
const CallerNumberContext = "neopbx-caller-number"

// callerAtVar is the position the cut has reached.
const callerAtVar = "NPBX_CALLER_AT"

// callerMax is the longest caller number the cut reads; a longer one is
// cut there.
const callerMax = 79

// callerEntry writes the trunk entry's step for the caller number: an
// ASCII number goes on to Stasis at once, any other is cut first. Neither
// step holds a byte of the number in its arguments once they are read, so
// neither logs anything.
func callerEntry(w *confWriter) {
	w.dialplan(fmt.Sprintf(" same => n(enter),GotoIf(%s?stasis)", utf8ASCII("${CALLERID(num)}")))
	w.dialplan(fmt.Sprintf(" same => n,Gosub(%s,s,1)", CallerNumberContext))
}

// hiddenCaller writes the steps of the trunk entry that hide a caller who
// withholds their number, for every call and before the engine or the
// failsafe has it (#2886, #2909): from here on Asterisk shows nobody the
// number or the name, not on a phone that rings, not when a bridge tells
// two people who the other is. Asterisk hides a caller itself when
// Privacy: id comes with P-Asserted-Identity; here are the other ways the
// engine reads too (engine.hidesNumber): any Privacy that is not about
// something else, an anonymous From, Remote-Party-ID and a caller Asterisk
// itself knows as "anonymous", from whichever header. The number stays
// with the channel for the blocks alone. What a caller sends goes into the
// expressions through FILTER; \x3b, \x3e and \x2d are ";", ">" and "-".
//
// CallerHiddenVar keeps them hidden until the call ends (#2933): Asterisk
// then leaves the channel's caller alone, whatever the provider sends
// about them later. It is set before the call rings or is answered, so
// before the provider may send a change. A call over a bridge gets no mark:
// the server with the line keeps the caller hidden, and the other people
// the call reaches there go on showing here.
//
// The steps stand behind the entry's others and jump back, so Stasis keeps
// its place: a call in the engine goes on with the step after it, also when
// an update wrote these steps meanwhile.
func hiddenCaller(w *confWriter) {
	header := func(name, keep string) string {
		return fmt.Sprintf("${FILTER(%s,${TOLOWER(${PJSIP_HEADER(read,%s)})})}", keep, name)
	}
	w.dialplan(fmt.Sprintf(` same => n(caller),GotoIf($[${REGEX("^(none|session|history|critical)*$" %s)}]?:hidden)`, header("Privacy", "a-z0-9")))
	w.dialplan(fmt.Sprintf(` same => n,GotoIf($[${REGEX("%s" %s)}]?hidden)`,
		`sips?:anonymous([^a-z0-9.<>:@-][^<>@]*)?@|sips?:([^<>@]*@)?[a-z0-9.-]*[.]invalid[.]?([^a-z0-9.@<-]|$)|^anonymous<`,
		header("From", `a-z0-9.@:<\x3b\x3e\x2d`)))
	w.dialplan(fmt.Sprintf(` same => n,GotoIf($[${REGEX("^anonymous=|privacy=full|privacy=uri" %s=%s)}]?hidden:enter)`,
		"${FILTER(a-z0-9,${TOLOWER(${CALLERID(num)})})}", header("Remote-Party-ID", "a-z=")))
	w.dialplan(" same => n(hidden),Set(CALLERID(pres)=prohib)")
	w.dialplan(fmt.Sprintf(` same => n,GotoIf($["${%s}" = "1"]?enter)`, BridgeVar))
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=1)", CallerHiddenVar))
	w.dialplan(" same => n,Goto(enter)")
}

// renderCallerNumber writes the shared context that cuts the caller
// number at its first byte that is not ASCII, one byte a step.
func renderCallerNumber(w *confWriter) {
	w.section(CallerNumberContext, "Cuts an inbound caller number at its first byte that is not ASCII, so the",
		"engine reads the number in front of it.")
	// LOCAL: the count ends with the Gosub, it is no variable of the channel
	w.dialplan(fmt.Sprintf("exten => s,1,Set(LOCAL(%s)=0)", callerAtVar))
	w.dialplan(fmt.Sprintf(" same => n(next),GotoIf($[${%s} >= ${LEN(${CALLERID(num)})} | ${%s} >= %d]?cut)", callerAtVar, callerAtVar, callerMax))
	w.dialplan(fmt.Sprintf(` same => n,GotoIf($[${LEN(${FILTER(\x80-\xff,${CALLERID(num):${%s}:1})})} > 0]?cut)`, callerAtVar))
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=$[${%s} + 1])", callerAtVar, callerAtVar))
	w.dialplan(" same => n,Goto(next)")
	w.dialplan(fmt.Sprintf(" same => n(cut),Set(CALLERID(num)=${CALLERID(num):0:${%s}})", callerAtVar))
	w.dialplan(" same => n,Return()")
}

// renderUTF8Check writes the shared letter check the entries Gosub into
// for a string that is not ASCII. It sets utf8BadVar to "1" when the string
// in utf8StringVar is not valid UTF-8 (#1933).
func renderUTF8Check(w *confWriter) {
	w.section(UTF8CheckContext, "The letter check of a dialled string or Call-ID that is not ASCII:",
		utf8BadVar+" says whether it is valid UTF-8.")
	for i, step := range utf8CheckSteps("${" + utf8StringVar + "}") {
		if i == 0 {
			w.dialplan("exten => s,1," + step)
		} else {
			w.dialplan(" same => n," + step)
		}
	}
	w.dialplan(fmt.Sprintf(` same => n,Set(%s=${IF($[${REGEX("%s" ${%s})}]?0:1)})`, utf8BadVar, utf8Sequence, utf8Var))
	w.dialplan(" same => n,Return()")
}

// failsafeVar holds the dialled string in the failsafe, with safeExten's
// replacements, so no comma splits a function's arguments.
// dialOptions go on every Dial the dialplan writes: i ignores a call
// forward the far end asks for (a 302): Asterisk never follows a redirect
// on its own, past the outbound rules, the caller ID rules and the call
// records. The engine's calls do not follow one either (ARI channels).
const dialOptions = "i"

const failsafeVar = "NPBX_FAILSAFE_EXTEN"

// serverExtenVar is the dialled string a call entered the engine with
// when Stasis failed, and serverTriesVar how often it went back to the
// engine since (ServerWaitContext).
const (
	serverExtenVar = "NPBX_SERVER_EXTEN"
	serverTriesVar = "NPBX_SERVER_TRIES"
	// serverBackVar carries the string back to the entry once the wait
	// has cleared serverExtenVar
	serverBackVar = "NPBX_SERVER_BACK"
)

// waitable are the characters of a dialled string the failsafe hands back
// to the engine (serverWait): Goto takes them as they are. A string with
// any other one (a comma, a bracket, a space) is refused at once, as
// before.
const waitable = "0123456789*#+-."

// lineRestVar is the clean dialled string the failsafe's outside lines
// read, lineNextVar the step of FailsafeLinesContext to go on with when a
// rest is no form.
const (
	lineRestVar = "NPBX_LINE_REST"
	lineNextVar = "NPBX_LINE_NEXT"
	// passVar is the failsafe's pass with more than one country in use
	// (P156a): "own" reads the device's own country first, "all" every
	// country; origVar keeps the clean dialled string for the pass over
	// every country.
	passVar = "NPBX_EMERGENCY_PASS"
	origVar = "NPBX_EMERGENCY_DIALLED"
)

// linesPattern matches the clean strings the outside lines read: digits,
// "*", "#" and "+" (numbering.EmergencyDigits).
const linesPattern = "_[0-9*#+]!"

// filterChars writes bytes for FILTER's list of allowed characters, each
// as \xHH, so none reads as a range ("-"), a separator (",") or a bracket.
func filterChars(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		fmt.Fprintf(&b, `\x%02X`, s[i])
	}
	return b.String()
}

// renderExtensions writes the dialplan. It is small on purpose: the call
// engine decides what happens to every call. The dialplan only hands calls
// to the engine, holds the hints, and keeps the failsafe for when the engine
// is not connected.
func renderExtensions(cfg Config) *confWriter {
	w := newConfWriter(FileExtensions)
	w.section("general")
	w.setBool("static", true)
	w.setBool("writeprotect", true)
	w.setBool("autofallthrough", true)
	// A reload keeps the global variables: the engine keeps the calls'
	// adoption snapshots there (#2016). The [globals] section is empty.
	w.setBool("clearglobalvars", false)

	w.section("globals")

	// Entry into the call engine. When the engine has not registered the
	// Stasis application, Stasis sets STASISSTATUS to FAILED right away and
	// the call goes on to the failsafe. When the engine is done with a call
	// and hands it back without a new place in the dialplan, it ends.
	//
	// Before Stasis the entry checks that the dialled string is valid UTF-8
	// and the SIP Call-ID ASCII, as SIP has it (#1933, a fault in Asterisk,
	// details with the lead); a call that fails is refused here: the device
	// side reads it through its failsafe, so an emergency number in it is
	// still one; the trunk side hangs up, since an inbound call needs no
	// emergency reading. Both are ASCII in an ordinary call, which then
	// takes two steps to Stasis and sets nothing. A bad one reaches the
	// refusal in the fewest steps the dialplan allows, since every step of
	// such a channel makes Asterisk log: the first for the dialled string,
	// the second for the Call-ID. The Call-ID is read on PJSIP channels
	// only; a Local channel of a transfer has none. The trunk entry takes
	// one step more for the caller number (callerEntry, #1944) and three
	// that read whether the caller hides it (hiddenCaller, #2909), so an
	// ordinary inbound call takes six.
	entry := func(context, kind, failsafe, failsafeExten, onBad string, extens ...string) {
		w.section(context, fmt.Sprintf("Calls from %ss enter the call engine. The failsafe takes them when", kind),
			"the engine is not connected; a dialled string that is not valid UTF-8 or a Call-ID that is not ASCII is refused.")
		for _, e := range extens {
			first := true
			line := func(step string) {
				switch {
				case first:
					w.dialplan(fmt.Sprintf("exten => %s,1,%s", e, step))
					first = false
				case strings.HasPrefix(step, "("):
					w.dialplan(" same => n" + step)
				default:
					w.dialplan(" same => n," + step)
				}
			}
			utf8Entry(line, "${EXTEN}")
			next, stasis := "enter", "enter"
			if kind == "trunk" {
				next, stasis = "caller", "stasis"
			}
			w.dialplan(fmt.Sprintf(" same => n(callid),GotoIf(%s?%s:bad)", utf8ASCII("${CHANNEL(pjsip,call-id)}"), next))
			if kind == "trunk" {
				callerEntry(w)
			}
			args := kind
			if kind == "device" && cfg.Blocked != nil {
				// From a blocked address the engine takes emergency calls
				// only (engine.Config.FromBlocked)
				args += ",${CHANNEL(pjsip,remote_addr)}"
			}
			w.dialplan(fmt.Sprintf(" same => n(%s),Stasis(%s,%s)", stasis, ARIApplication, args))
			if kind != "device" {
				w.dialplan(` same => n,GotoIf($["${STASISSTATUS}" = "FAILED"]?failed)`)
				w.dialplan(" same => n,Hangup()")
				w.dialplan(" same => n(bad),Log(NOTICE," + refusalLog + ")")
				w.dialplan(" same => n," + onBad)
				w.dialplan(fmt.Sprintf(" same => n(failed),Goto(%s,%s,1)", failsafe, failsafeExten))
				hiddenCaller(w)
				continue
			}
			w.dialplan(` same => n,GotoIf($["${STASISSTATUS}" = "FAILED"]?failed)`)
			w.dialplan(" same => n,Hangup()")
			w.dialplan(" same => n(bad),Log(NOTICE," + refusalLog + ")")
			w.dialplan(" same => n," + onBad)
			// The engine is not there: the failsafe takes the call and
			// may hand it back here later (serverWait), at the step
			// Stasis is on. Only here: a string the checks above refused
			// never goes back to the engine
			w.dialplan(fmt.Sprintf(" same => n(failed),Set(%s=${EXTEN})", serverExtenVar))
			w.dialplan(fmt.Sprintf(" same => n,Goto(%s,%s,1)", failsafe, failsafeExten))
		}
	}
	// A bad dialled string or Call-ID: the device reads the string through its
	// failsafe (an emergency number in it is still one, and the rest is
	// refused); the trunk hangs up at once (an inbound call needs no
	// emergency reading, and the inbound failsafe would ring the fallback).
	entry(DeviceContext, "device", FailsafeDeviceContext, safeExten,
		fmt.Sprintf("Goto(%s,%s,1)", FailsafeDeviceContext, safeExten), append([]string{deviceNumber}, separatorFirst()...)...)
	entry(TrunkContext, "trunk", FailsafeInboundContext, "s", "Hangup(1)",
		append([]string{anyNumber, "s"}, contactExtensions(cfg)...)...)
	faxDetectEntry(w, cfg)
	renderUTF8Check(w)
	renderCallerNumber(w)

	// SIP MESSAGE requests of every endpoint land here. The context has no
	// extensions, so Asterisk answers them with 404.
	w.section(MessageContext, "SIP MESSAGE from devices and trunks. No extensions: every MESSAGE is",
		"refused with 404 and never reaches the call dialplan.")

	renderGuestContext(w, cfg)
	renderHints(w, cfg)
	renderServerWait(w)
	renderFailsafe(w, cfg)
	renderFax(w, cfg)

	w.blank()
	w.comment("Contexts in these files add to the dialplan. The call engine can send calls there.")
	w.directive("tryinclude", CustomDir+"/extensions*.conf")
	return w
}

// contactExtensions lists the contact users of registration trunks that
// the trunks' number pattern does not match. A provider sends calls to the
// registered contact, so its user is the extension they arrive with;
// sipgate's trunking, for one, registers "inbound-calls". Asterisk ignores
// dashes when it compares extension names, so names that differ only in
// dashes get one entry.
func contactExtensions(cfg Config) []string {
	var users []string
	for _, t := range cfg.Trunks {
		u := t.ContactUser
		if t.Mode != TrunkRegister || u == "" || u == "s" || strings.ContainsAny(u[:1], "0123456789*#+") {
			continue
		}
		users = append(users, u)
	}
	sort.Strings(users)
	seen := map[string]bool{}
	var out []string
	for _, u := range users {
		key := strings.ReplaceAll(u, "-", "")
		if !seen[key] {
			seen[key] = true
			out = append(out, u)
		}
	}
	return out
}

// maxInternalDigits is how long an internal number may be.
const maxInternalDigits = 8

func renderHints(w *confWriter, cfg Config) {
	hints := append([]Hint(nil), cfg.Hints...)
	sort.Slice(hints, func(i, j int) bool { return hints[i].Extension < hints[j].Extension })
	line := func(h Hint) string {
		devs := sortedEndpoints(h.DeviceIDs)
		if h.CustomState {
			devs = append(devs, "Stasis:"+CustomStateName(h.Extension))
		}
		if h.State != "" {
			devs = append(devs, "Stasis:"+h.State)
		}
		l := fmt.Sprintf("exten => %s,hint,%s", h.Extension, strings.Join(devs, "&"))
		if h.Presence {
			l += ",CustomPresence:" + h.Extension
		}
		return l
	}
	w.section(HintContext, "Hints for BLF keys and presence. Devices without a subscribe scope",
		"subscribe here (the endpoints' subscribe_context).")
	// The phone that subscribes writes EXTEN, which becomes part of the
	// hint, so the patterns take digits and nothing else.
	bridgeLines := func(b BridgeHint) {
		for digits := 1; digits <= maxInternalDigits; digits++ {
			w.dialplan(fmt.Sprintf("exten => _%s%s,hint,Stasis:%s&Stasis:%s", b.Prefix, strings.Repeat("X", digits), BridgeNoState,
				BridgeStateName(b.TrunkID, b.Prepend+fmt.Sprintf("${EXTEN:%d}", len(b.Prefix)))))
		}
	}
	bridgeHints := append([]BridgeHint(nil), cfg.BridgeHints...)
	sort.Slice(bridgeHints, func(i, j int) bool { return bridgeHints[i].Prefix < bridgeHints[j].Prefix })
	open := slices.ContainsFunc(bridgeHints, func(b BridgeHint) bool { return b.Department == "" })
	if open {
		w.obj("include", BridgeHintContext)
	}
	departments := map[string]bool{}
	for _, b := range bridgeHints {
		if b.Department != "" {
			departments[b.Department] = true
		}
	}
	for _, h := range hints {
		if h.Department == "" {
			w.dialplan(line(h))
		} else {
			departments[h.Department] = true
		}
	}
	for _, s := range cfg.SubscribeScopes {
		for _, d := range s.Departments {
			departments[d] = true
		}
	}
	depIDs := make([]string, 0, len(departments))
	for d := range departments {
		depIDs = append(depIDs, d)
	}
	sort.Strings(depIDs)
	for _, d := range depIDs {
		w.section(DepartmentHintContext(d), "Hints of the extensions of department "+d+".")
		for _, h := range hints {
			if h.Department == d {
				w.dialplan(line(h))
			}
		}
		for _, b := range bridgeHints {
			if b.Department == d {
				bridgeLines(b)
			}
		}
	}
	if open {
		w.section(BridgeHintContext, "Numbers of the bridges' other sides, for the keys of every phone.")
		for _, b := range bridgeHints {
			if b.Department == "" {
				bridgeLines(b)
			}
		}
	}
	scopes := append([]SubscribeScope(nil), cfg.SubscribeScopes...)
	sort.Slice(scopes, func(i, j int) bool { return scopes[i].ID < scopes[j].ID })
	for _, s := range scopes {
		w.section(SubscribeScopeContext(s.ID), "Devices whose people may see these departments subscribe here.")
		deps := append([]string(nil), s.Departments...)
		sort.Strings(deps)
		for _, d := range deps {
			w.obj("include", DepartmentHintContext(d))
		}
		if open {
			w.obj("include", BridgeHintContext)
		}
	}
}

// renderFailsafeDevices writes the failsafe's device context, and its
// outside lines when it has any.
func renderFailsafeDevices(w *confWriter, e Emergency, numbers []string, emergency bool) {
	// The outside lines are read without an emergency route too: an
	// emergency number after one reaches its own extension, refused at
	// once, not the refusal that waits for the server
	lines := len(numbers) > 0 && len(e.OutsideLines) > 0
	// The emergency mode prompt says emergency calls are possible: without
	// an emergency route that is not true, and a call is refused at once
	refused := e.Sounds.Refused
	if !emergency {
		refused = nil
	}

	w.section(FailsafeDeviceContext,
		"Failsafe for calls from devices: emergency numbers go out through the",
		"emergency route, everything else is refused with cause 34 (no circuit).",
	)
	// With more than one country in use (P156a) a form that only some of
	// them have is taken on the first pass only from a device of one of
	// those (EmergencyCountryVar); from a device of another country it is
	// no form yet and goes to FailsafeOtherContext, which reads on. A
	// device without the variable, or with a country the failsafe does
	// not know, matches no condition and reads every country.
	multi := emergency && len(e.Countries) > 1
	others := map[string][]string{}
	if multi {
		others = formOthers(e)
	}
	form := func(f, target string) {
		not := others[f]
		if len(not) == 0 {
			w.dialplan(fmt.Sprintf("exten => %s,1,Goto(%s,%s,1)", f, FailsafeEmergencyContext, target))
			return
		}
		conds := make([]string, len(not))
		for i, c := range not {
			conds[i] = fmt.Sprintf(`"${%s}" = "%s"`, EmergencyCountryVar, c)
		}
		w.dialplan(fmt.Sprintf(`exten => %s,1,GotoIf($["${%s}" != "all" & (%s)]?other)`, f, passVar, strings.Join(conds, " | ")))
		w.dialplan(fmt.Sprintf(" same => n,Goto(%s,%s,1)", FailsafeEmergencyContext, target))
		w.dialplan(fmt.Sprintf(" same => n(other),Goto(%s,${EXTEN},1)", FailsafeOtherContext))
	}
	if emergency {
		for _, n := range numbers {
			// The number itself, never ${EXTEN}: Asterisk skips a hyphen
			// while it matches ("11-2" is this extension), and EXTEN keeps
			// it (P158a)
			form(n, n)
		}
		// The other forms people dial (an outside-line 0 before 112) go
		// out as the number itself.
		aliases := emergencyAliases(e)
		for _, a := range sortedAliases(aliases, numbers) {
			form(a, aliases[a])
		}
	} else {
		// No emergency route: an emergency number, and every form of it,
		// hears that no line took the call (when that prompt is there)
		// and is refused at once, never after the wait for the server
		// (serverWait)
		forms := slices.Clone(numbers)
		aliases := emergencyAliases(e)
		forms = append(forms, sortedAliases(aliases, numbers)...)
		for _, f := range forms {
			w.dialplan(fmt.Sprintf("exten => %s,1,NoOp(no emergency route)", f))
			failsafePrompt(w, "", e.Sounds.NoRoute, false)
		}
	}
	// A number written with spaces, brackets or dots ("+49 (0) 112"),
	// with tones after it ("112,1") or a phone's send key ("112#") matches
	// nothing above: it is tried once more as the engine reads it
	// (numbering.EmergencyKey). The number ends at the first x, which
	// stands for a comma, colon, x, p, w or "ext"; Asterisk has dropped URI parameters
	// after a semicolon (ignore_uri_user_options). What is left must be
	// digits and separators, or the call is refused, as the engine refuses
	// it ("11a2"). The separators are dropped, then the # after the last
	// digit, also a run of them. SHIFT returns the part before the first x (and leaves the
	// rest in the variable it reads, which Set then overwrites). The
	// lengths are compared, so the dialled string never goes into an
	// expression; the REGEX only reads digits, *, # and +.
	digits := filterChars(numbering.EmergencyDigits)
	// A string that starts with a separator (separatorFirst) is read the
	// same way: it sets the variable the reading reads and goes on at the
	// reading's next step, under "(", which deviceNumber takes. The string
	// itself never goes into a Goto, which would cut it at 79 bytes, so
	// the failsafe reads every byte the engine reads. The reading drops
	// the separator, so the clean string is always shorter and goes on as
	// that.
	for _, p := range separatorFirst() {
		w.dialplan(fmt.Sprintf("exten => %s,1,Set(%s=%s)", p, failsafeVar, safeExten))
		w.dialplan(fmt.Sprintf(" same => n,Goto(%s,(,read)", FailsafeDeviceContext))
	}
	w.dialplan(fmt.Sprintf("exten => %s,1,Set(%s=%s)", deviceNumber, failsafeVar, safeExten))
	w.dialplan(fmt.Sprintf(" same => n(read),Set(%s=${%s})", dialledVar, failsafeVar))
	// A p or w (a phone's pause and wait) and the word "ext" end the
	// number too (P158): in small letters, "ext" and both become an x.
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=${TOLOWER(${%s})})", dialledVar, dialledVar))
	// The dashes and spaces text carries between the digits go, each as
	// the whole character it is, as the engine drops them
	// (numbering.TypographicSeparators, #1916)
	for _, t := range numbering.TypographicSeparators {
		w.dialplan(fmt.Sprintf(" same => n,Set(%s=${STRREPLACE(%s,%s,)})", dialledVar, dialledVar, t))
	}
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=${STRREPLACE(%s,ext,x)})", dialledVar, dialledVar))
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=${REPLACE(%s,pw,x)})", dialledVar, dialledVar))
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=${SHIFT(%s,x)})", dialledVar, dialledVar))
	w.dialplan(fmt.Sprintf(" same => n,GotoIf($[${LEN(${FILTER(%s,${%s})})} != ${LEN(${%s})}]?refuse)",
		digits+filterChars(numbering.EmergencySeparators), dialledVar, dialledVar))
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=${FILTER(%s,${%s})})", dialledVar, digits, dialledVar))
	// One # after the last digit per pass, until none is left: a run of
	// them is the send key too ("112##"), as the engine reads it.
	w.dialplan(fmt.Sprintf(` same => n(send),Set(%s=${%s:0:$[${LEN(${%s})} - ${REGEX("[0-9]#+$" ${%s})}]})`, dialledVar, dialledVar, dialledVar, dialledVar))
	w.dialplan(fmt.Sprintf(` same => n,GotoIf($[${REGEX("[0-9]#+$" ${%s})}]?send)`, dialledVar))
	w.dialplan(fmt.Sprintf(" same => n,GotoIf($[${LEN(${%s})} = 0]?refuse)", dialledVar))
	w.dialplan(fmt.Sprintf(" same => n,GotoIf($[${LEN(${%s})} != ${LEN(${%s})}]?%s,${%s},1)", dialledVar, failsafeVar, FailsafeDeviceContext, dialledVar))
	// Any number of codes that hide or show the number may come before an
	// emergency number (P158): one is taken off and the rest read again.
	// With outside lines the lines are read first (P158a) and only inside
	// a line's rest are codes taken off here; the lines' last step takes
	// them off the whole string.
	codeSteps := func() {
		for _, c := range presentationCodes(e.Countries) {
			w.dialplan(fmt.Sprintf(` same => n,GotoIf($["${%s:0:%d}" = "%s" & ${LEN(${%s})} > %d]?%s,${%s:%d},1)`,
				dialledVar, len(c), c, dialledVar, len(c), FailsafeDeviceContext, dialledVar, len(c)))
		}
	}
	if !lines {
		codeSteps()
		failsafeRefusal(w, "refuse", refused)
		if multi {
			renderOtherCountries(w, false)
		}
		return
	}
	// With outside lines (P152, P153a) a clean string that is no form
	// goes on to them: from the first line, or from the one after the line
	// whose rest was no form either.
	w.dialplan(fmt.Sprintf(` same => n,GotoIf($["${%s}" = ""]?lines)`, lineNextVar))
	codeSteps()
	w.dialplan(fmt.Sprintf(" same => n,Goto(%s,${%s},${%s})", FailsafeLinesContext, lineRestVar, lineNextVar))
	w.dialplan(" same => n(lines),NoOp(the outside lines)")
	if multi {
		// The first pass reads the device's own country (P156a); the
		// string is kept for the pass over every country.
		w.dialplan(fmt.Sprintf(` same => n,GotoIf($["${%s}" != ""]?start)`, origVar))
		w.dialplan(fmt.Sprintf(" same => n,Set(%s=${EXTEN})", origVar))
		w.dialplan(fmt.Sprintf(" same => n,Set(%s=own)", passVar))
		w.dialplan(fmt.Sprintf(" same => n(start),Set(%s=${EXTEN})", lineRestVar))
	} else {
		w.dialplan(fmt.Sprintf(" same => n,Set(%s=${EXTEN})", lineRestVar))
	}
	w.dialplan(fmt.Sprintf(" same => n,Goto(%s,${EXTEN},1)", FailsafeLinesContext))
	failsafeRefusal(w, "refuse", refused)
	renderOutsideLines(w, e, multi, refused)
	if multi {
		renderOtherCountries(w, true)
	}
}

// renderOtherCountries writes FailsafeOtherContext (P156a): a form of
// another country than the device's is no form on the first pass, so the
// string reads on through the outside lines; once they are all read the
// string is read again from the start, now over every country.
func renderOtherCountries(w *confWriter, lines bool) {
	w.section(FailsafeOtherContext,
		"Failsafe: a form of another country than the device's on the first pass.",
		"It reads on as no form; the pass over every country follows.",
	)
	w.dialplan(fmt.Sprintf(`exten => %s,1,GotoIf($["${%s}" != ""]?go)`, linesPattern, origVar))
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=${EXTEN})", origVar))
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=own)", passVar))
	if lines {
		w.dialplan(fmt.Sprintf(` same => n(go),GotoIf($["${%s}" != ""]?%s,${%s},${%s})`, lineNextVar, FailsafeLinesContext, lineRestVar, lineNextVar))
		w.dialplan(fmt.Sprintf(" same => n,Set(%s=${EXTEN})", lineRestVar))
		w.dialplan(fmt.Sprintf(" same => n,Goto(%s,${EXTEN},1)", FailsafeLinesContext))
	} else {
		w.dialplan(fmt.Sprintf(" same => n(go),Goto(%s,s,1)", FailsafeOtherContext))
	}
	w.dialplan(fmt.Sprintf("exten => s,1,Set(%s=all)", passVar))
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=)", lineNextVar))
	w.dialplan(fmt.Sprintf(" same => n,Goto(%s,${%s},1)", FailsafeDeviceContext, origVar))
}

// formOthers maps each form of an emergency number that only some of the
// countries in use have to the countries that do not have it (P156a). A
// form of every country, and the config's own numbers and aliases, are
// left out.
func formOthers(e Emergency) map[string][]string {
	has := map[string]map[string]bool{}
	for _, c := range e.Countries {
		p := emergencyPlan(c)
		if p == nil {
			continue
		}
		mark := func(f string) {
			if has[f] == nil {
				has[f] = map[string]bool{}
			}
			has[f][c] = true
		}
		for _, n := range p.EmergencyPlan.Numbers {
			mark(n)
		}
		for f := range p.EmergencyForms() {
			mark(f)
		}
	}
	extra := map[string]bool{}
	for _, n := range e.Numbers {
		extra[n] = true
	}
	for a := range e.Aliases {
		extra[a] = true
	}
	out := map[string][]string{}
	for f, in := range has {
		if extra[f] {
			continue
		}
		for _, c := range e.Countries {
			if !in[c] {
				out[f] = append(out[f], c)
			}
		}
	}
	return out
}

// renderOutsideLines writes the failsafe's outside lines (P152, P153a):
// one context with one step per different line, in the rules' order,
// that takes the line's digits off and tries the rest, then the rest
// after the line's prepend, as a form of the device context. A rest that
// is no form comes back through the device context's last step and goes
// on with the next step. After the last line one code that hides or
// shows the caller's number is taken off and the lines tried again. Its
// size is the number of lines, never the forms.
func renderOutsideLines(w *confWriter, e Emergency, multi bool, refused []string) {
	w.section(FailsafeLinesContext,
		"Failsafe: an emergency number after the outside line of an outbound rule, of",
		"any company, goes out as the number (the rest after the line is a form of the",
		FailsafeDeviceContext+"). Each step names where to go on when the rest is no form.",
	)
	type step struct{ cond, rest string }
	var steps []step
	for _, l := range e.OutsideLines {
		var conds []string
		if l.Prefix != "" {
			conds = append(conds, fmt.Sprintf(`"${EXTEN:0:%d}" = "%s"`, len(l.Prefix), l.Prefix))
		}
		if l.Digits > 0 {
			conds = append(conds, fmt.Sprintf("${LEN(${FILTER(0123456789,${EXTEN:%d:%d})})} = %d", len(l.Prefix), l.Digits, l.Digits))
		}
		n := len(l.Prefix) + l.Digits
		conds = append(conds, fmt.Sprintf("${LEN(${EXTEN})} > %d", n))
		cond := strings.Join(conds, " & ")
		steps = append(steps, step{cond, fmt.Sprintf("${EXTEN:%d}", n)})
		if l.Prepend != "" {
			steps = append(steps, step{cond, l.Prepend + fmt.Sprintf("${EXTEN:%d}", n)})
		}
	}
	w.dialplan(fmt.Sprintf("exten => %s,1,NoOp(outside lines)", linesPattern))
	for i, s := range steps {
		next := fmt.Sprintf("s%d", i+2)
		if i == len(steps)-1 {
			next = "codes"
		}
		w.dialplan(fmt.Sprintf(" same => n(s%d),Set(%s=%s)", i+1, lineNextVar, next))
		w.dialplan(fmt.Sprintf(" same => n,GotoIf($[%s]?%s,%s,1)", s.cond, FailsafeDeviceContext, s.rest))
	}
	// No line took it: a code that hides or shows the number comes off
	// and the rest is read again from the start, lines and all, any
	// number of times (P158a).
	w.dialplan(" same => n(codes),NoOp(no line took it)")
	codes := presentationCodes(e.Countries)
	for i, c := range codes {
		w.dialplan(fmt.Sprintf(` same => n,GotoIf($["${EXTEN:0:%d}" = "%s" & ${LEN(${EXTEN})} > %d]?code%d)`, len(c), c, len(c), i+1))
	}
	if multi {
		// The first pass read the device's own country: read again over
		// every country (P156a).
		w.dialplan(fmt.Sprintf(` same => n(none),GotoIf($["${%s}" = "own"]?%s,s,1)`, passVar, FailsafeOtherContext))
		failsafeRefusal(w, "", refused)
	} else {
		failsafeRefusal(w, "none", refused)
	}
	for i, c := range codes {
		w.dialplan(fmt.Sprintf(" same => n(code%d),Set(%s=)", i+1, lineNextVar))
		w.dialplan(fmt.Sprintf(" same => n,Goto(%s,${EXTEN:%d},1)", FailsafeDeviceContext, len(c)))
	}
}

// failsafeRefusal ends a call the failsafe refuses, at label when it is
// not "": with sounds, as early media (the call is never answered), then
// with cause 34 (no circuit), as without them (#232). The prompt says the
// phone system is in emergency mode, so a device that may only make
// emergency calls (EmergencyOnlyVar) is refused without it: its calls come
// here while the server runs too.
func failsafeRefusal(w *confWriter, label string, sounds []string) {
	serverWait(w, label)
	failsafePrompt(w, "", sounds, true)
}

// serverWait writes the first step of a refusal, at label when it is not
// "": a device's call that entered the engine when Stasis failed goes
// back to it through ServerWaitContext, ServerWaitTries times a second
// apart, before it is refused (#2357). The engine may only be on its way
// back (an update, the seconds after Asterisk came back). A call without
// serverExtenVar is refused at once: one that never entered the engine
// (an emergency only device, a dialled string the entry refused), and one
// the engine took on a try and sent here itself (the wait clears the
// variable on its way back). So is one whose string has a character Goto
// does not take as it is (waitable). Emergency numbers never come here:
// they go out, or are refused on their own extension, before any refusal.
func serverWait(w *confWriter, label string) {
	step := " same => n"
	if label != "" {
		step += "(" + label + ")"
	}
	w.dialplan(fmt.Sprintf(`%s,GotoIf($[${LEN(${%s})} > 0 & ${LEN(${FILTER(%s,${%s})})} = ${LEN(${%s})} & 0${%s} < %d]?%s,s,1)`,
		step, serverExtenVar, filterChars(waitable), serverExtenVar, serverExtenVar, serverTriesVar, ServerWaitTries, ServerWaitContext))
}

// renderServerWait writes ServerWaitContext: it rings the caller (nothing
// is played, the call is not answered), waits a second and goes back to
// the device entry's Stasis with the dialled string, which it takes out
// of serverExtenVar. There Stasis either takes the call, which then goes
// on as any call and ends with the engine, or fails at once (STASISSTATUS
// FAILED), sets the variable again and the call comes back through the
// failsafe, which counts the tries.
func renderServerWait(w *confWriter) {
	w.section(ServerWaitContext, "A device's call the failsafe would refuse waits here a second at a time, ringing,",
		"and goes back to the call engine, which may only be on its way back.")
	w.dialplan(fmt.Sprintf("exten => s,1,Set(%s=$[0${%s} + 1])", serverTriesVar, serverTriesVar))
	w.dialplan(" same => n,Ringing()")
	w.dialplan(" same => n,Wait(1)")
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=${%s})", serverBackVar, serverExtenVar))
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=)", serverExtenVar))
	w.dialplan(fmt.Sprintf(" same => n,Goto(%s,${%s},enter)", DeviceContext, serverBackVar))
}

// failsafePrompt is failsafeRefusal; quiet says whether an emergency only
// device is refused without the sounds. How long the sounds play is
// bounded where they are chosen (Emergency.Sounds).
func failsafePrompt(w *confWriter, label string, sounds []string, quiet bool) {
	step := " same => n"
	if label != "" {
		step += "(" + label + ")"
	}
	if len(sounds) == 0 {
		w.dialplan(step + ",Hangup(34)")
		return
	}
	end := " same => n,Hangup(34)"
	if quiet {
		w.dialplan(fmt.Sprintf(`%s,GotoIf($["${%s}" != ""]?quiet)`, step, EmergencyOnlyVar))
		step = " same => n"
		end = " same => n(quiet),Hangup(34)"
	}
	w.dialplan(step + ",Progress()")
	w.dialplan(" same => n,Playback(" + strings.Join(sounds, "&") + ",noanswer)")
	w.dialplan(end)
}

func renderFailsafe(w *confWriter, cfg Config) {
	e := cfg.Emergency
	numbers := emergencyNumberSet(e)
	routes := len(e.Route) > 0
	for _, d := range cfg.Devices {
		routes = routes || len(d.EmergencyRoute) > 0
	}
	emergency := routes && len(numbers) > 0
	doors := slices.ContainsFunc(cfg.Devices, func(d Device) bool { return d.DoorStation })
	renderFailsafeDevices(w, e, numbers, emergency)

	if emergency {
		w.section(FailsafeEmergencyContext,
			"Emergency calls try the trunks of the device's emergency route (set_var on",
			"its endpoint) or else of the server's, in turn, the next one after any",
			"failure or after the ring time, then back to the trunks left at the ring",
			"time ("+FailsafeEmergencyNextContext+"). Each trunk carries its own",
			"caller ID, and they are never anonymous.",
		)
		ring := e.RingSeconds
		if ring == 0 {
			ring = DefaultEmergencyRingSeconds
		}
		var ppiTrunks []Trunk
		for _, t := range cfg.Trunks {
			if t.SendPPI || t.LineInFrom {
				ppiTrunks = append(ppiTrunks, t)
			}
		}
		ppi := len(ppiTrunks) > 0
		trunk := func(i int) string { return fmt.Sprintf("%s%d", EmergencyTrunkVar, i) }
		cid := func(i int) string { return fmt.Sprintf("%s%d", EmergencyCallerIDVar, i) }
		for _, n := range numbers {
			w.dialplan(fmt.Sprintf(`exten => %s,1,GotoIf($["${%s}" != ""]?route)`, n, trunk(1)))
			for i, hop := range e.Route {
				w.dialplan(fmt.Sprintf(" same => n,Set(%s=%s)", trunk(i+1), hop.Endpoint()))
				if hop.CallerID != "" {
					w.dialplan(fmt.Sprintf(" same => n,Set(%s=%s)", cid(i+1), hop.CallerID))
				}
			}
			w.dialplan(" same => n(route),Set(NPBX_HOP=1)")
			// The line's channel gets it too: silence never ends the call
			w.dialplan(fmt.Sprintf(" same => n,Set(_%s=1)", LineStaysVar))
			// A call that comes in from now on may be the call back. The
			// call waits for no disk: the database gets the time at its end
			w.dialplan(fmt.Sprintf(" same => n,Set(GLOBAL(%s)=${EPOCH})", failsafeEmergencyVar))
			w.dialplan(fmt.Sprintf(" same => n,Set(CHANNEL(hangup_handler_push)=%s,s,1)", FailsafeEmergencyEndContext))
			first := "n"
			if doors {
				// The far end's keys stay away from a door station
				// (#2783). Not in a subroutine: neither step can end the call
				w.dialplan(fmt.Sprintf(` same => n,GotoIf($["${%s}" = ""]?line)`, DoorStationVar))
				w.dialplan(" same => n," + noTones)
				first = "n(line)"
			}
			w.dialplan(fmt.Sprintf(" same => %s,Set(NPBX_TRUNK=${%s${NPBX_HOP}})", first, EmergencyTrunkVar))
			w.dialplan(` same => n,GotoIf($["${NPBX_TRUNK}" = ""]?none)`)
			w.dialplan(fmt.Sprintf(` same => n,Set(NPBX_RING=${IF($["${%s2}" = ""]?:%d)})`, EmergencyTrunkVar, ring))
			w.dialplan(fmt.Sprintf(` same => n(hop),GotoIf($["${%s${NPBX_HOP}}" = ""]?dial)`, EmergencyCallerIDVar))
			w.dialplan(fmt.Sprintf(" same => n,Set(CALLERID(num)=${%s${NPBX_HOP}})", EmergencyCallerIDVar))
			w.dialplan(" same => n(dial),Set(CALLERID(num-pres)=allowed)")
			// When the Dial starts, for FailsafeEmergencyNextContext to
			// tell a line that rang out its ring time from one that
			// refused (DIALEDTIME is empty after an unanswered Dial)
			w.dialplan(" same => n,Set(NPBX_START=${EPOCH})")
			if ppi {
				// The emergency caller ID where the trunk's provider
				// reads it beside From, as the engine sends it (P42a):
				// the trunk's own extension of FailsafePPIContext sets
				// it on the new channel
				w.dialplan(fmt.Sprintf(" same => n,Set(_%s=${%s${NPBX_HOP}})", ppiVar, EmergencyCallerIDVar))
				w.dialplan(fmt.Sprintf(" same => n,Dial(PJSIP/${EXTEN}@${NPBX_TRUNK},${NPBX_RING},%sb(%s^${NPBX_TRUNK}^1))", dialOptions, FailsafePPIContext))
			} else {
				w.dialplan(" same => n,Dial(PJSIP/${EXTEN}@${NPBX_TRUNK},${NPBX_RING}," + dialOptions + ")")
			}
			w.dialplan(` same => n,GotoIf($["${DIALSTATUS}" = "ANSWER"]?done)`)
			// The next hop, with its ring time (FailsafeEmergencyNextContext)
			w.dialplan(" same => n,Gosub(" + FailsafeEmergencyNextContext + ",s,1)")
			w.dialplan(` same => n,GotoIf($["${NPBX_TRUNK}" = ""]?none:hop)`)
			// No line took the call: what the engine plays then, also to
			// a device that may only make emergency calls
			failsafePrompt(w, "none", e.Sounds.NoRoute, false)
			w.dialplan(" same => n(done),Hangup()")
		}
		w.section(FailsafeEmergencyEndContext,
			"An emergency call of the failsafe is over: when, for the inbound failsafe. The",
			"database keeps it when Asterisk restarts.",
		)
		w.dialplan(fmt.Sprintf("exten => s,1,Set(GLOBAL(%s)=${EPOCH})", failsafeEmergencyVar))
		w.dialplan(fmt.Sprintf(" same => n,Set(DB(%s)=${EPOCH})", failsafeEmergencyKey))
		w.dialplan(" same => n,Return()")
		w.section(FailsafeEmergencyNextContext,
			"The next trunk of an emergency call after one that did not answer, in",
			"NPBX_TRUNK with its ring time in NPBX_RING; NPBX_TRUNK is empty when none",
			"is left. Only a trunk that rang until its ring time ran out is left",
			"(NPBX_LEFT): NOANSWER, and at least the ring time less a second of rounding",
			"since the Dial began (NPBX_START). One that refused or failed, also with",
			"NOANSWER (a 480, a hang-up before the answer), is not tried again. Once",
			"the route is through the call goes back to the trunks left, in their",
			"order, the last one without a ring time; a round over them leaves the",
			"ones that rang again for the next round.",
		)
		// Each empty variable reads as 0 or "", so the expression stays
		// valid; should it still fail, GotoIf falls through to next and
		// the trunk is not dialled again.
		w.dialplan(`exten => s,1,GotoIf($[("${DIALSTATUS}" = "NOANSWER") & ("${NPBX_RING}" != "") & ("${NPBX_START}" != "") & (0${EPOCH} - 0${NPBX_START} >= 0${NPBX_RING} - 1)]?left)`)
		w.dialplan(` same => n(next),GotoIf($["${NPBX_PASS}" != ""]?again)`)
		w.dialplan(" same => n,Set(NPBX_HOP=$[${NPBX_HOP} + 1])")
		w.dialplan(fmt.Sprintf(" same => n,Set(NPBX_TRUNK=${%s${NPBX_HOP}})", EmergencyTrunkVar))
		w.dialplan(` same => n,GotoIf($["${NPBX_TRUNK}" = ""]?again)`)
		w.dialplan(fmt.Sprintf(` same => n,Set(NPBX_RING=${IF($["${%s$[${NPBX_HOP} + 1]}${NPBX_LEFT}" = ""]?:%d)})`, EmergencyTrunkVar, ring))
		w.dialplan(" same => n,Return()")
		w.dialplan(` same => n(again),GotoIf($["${NPBX_AGAIN}" != ""]?shift)`)
		w.dialplan(` same => n,GotoIf($["${NPBX_LEFT}" = ""]?end)`)
		w.dialplan(" same => n,Set(NPBX_AGAIN=${NPBX_LEFT})")
		w.dialplan(" same => n,Set(NPBX_LEFT=)")
		w.dialplan(" same => n,Set(NPBX_PASS=1)")
		w.dialplan(" same => n(shift),Set(NPBX_HOP=${SHIFT(NPBX_AGAIN)})")
		w.dialplan(fmt.Sprintf(" same => n,Set(NPBX_TRUNK=${%s${NPBX_HOP}})", EmergencyTrunkVar))
		w.dialplan(fmt.Sprintf(` same => n,Set(NPBX_RING=${IF($["${NPBX_AGAIN}" = ""]?:%d)})`, ring))
		w.dialplan(" same => n,Return()")
		w.dialplan(" same => n(end),Set(NPBX_TRUNK=)")
		w.dialplan(" same => n,Return()")
		w.dialplan(" same => n(left),Set(PUSH(NPBX_LEFT)=${NPBX_HOP})")
		w.dialplan(" same => n,Goto(next)")
		if ppi {
			w.section(FailsafePPIContext, "Before an emergency call goes out on a trunk whose provider reads the caller ID",
				"beside From, the headers with the emergency caller ID.")
			w.dialplan("exten => _[a-z]!,1,Return()")
			for _, t := range ppiTrunks {
				endpoints := []string{TrunkEndpoint(t.ID)}
				if t.Second != nil && t.Mode != TrunkPeer {
					// The line's second server sends the header too (#213)
					endpoints = append(endpoints, SecondEndpoint(t.ID))
				}
				for _, ep := range endpoints {
					if t.LineInFrom {
						// The line in From, also without a number to show
						w.dialplan(fmt.Sprintf("exten => %s,1,Set(CONNECTEDLINE(pres,i)=allowed)", ep))
						w.dialplan(fmt.Sprintf(" same => n,Set(CONNECTEDLINE(num,i)=%s)", t.LineUser()))
						w.dialplan(fmt.Sprintf(" same => n,Set(CONNECTEDLINE(name,i)=${%s})", ppiVar))
						w.dialplan(fmt.Sprintf(` same => n,GotoIf($["${%s}" = ""]?done)`, ppiVar))
						w.dialplan(fmt.Sprintf(" same => n,Set(PJSIP_HEADER(add,P-Asserted-Identity)=<sip:${%s}@%s>)", ppiVar, t.ppiDomain()))
						w.dialplan(fmt.Sprintf(" same => n,Set(PJSIP_HEADER(add,P-Preferred-Identity)=<sip:${%s}@%s>)", ppiVar, t.ppiDomain()))
						w.dialplan(" same => n(done),Return()")
						continue
					}
					w.dialplan(fmt.Sprintf(`exten => %s,1,GotoIf($["${%s}" = ""]?done)`, ep, ppiVar))
					w.dialplan(fmt.Sprintf(" same => n,Set(PJSIP_HEADER(add,P-Preferred-Identity)=<sip:${%s}@%s>)", ppiVar, t.ppiDomain()))
					w.dialplan(" same => n(done),Return()")
				}
			}
		}
	}

	fb := cfg.InboundFallback
	targets := sortedEndpoints(fb.DeviceIDs)
	if fb.Number != "" {
		targets = append(targets, "PJSIP/"+fb.Number+"@"+TrunkEndpoint(fb.TrunkID))
	}
	w.section(FailsafeInboundContext, "Failsafe for inbound calls: ring the fallback destination.")
	if len(targets) == 0 {
		w.dialplan("exten => s,1,Hangup(34)")
		return
	}
	ring := fb.RingSeconds
	if ring == 0 {
		ring = 60
	}
	// The handlers of the calls to the fallback before they go out
	devicesOptions, allOptions := dialOptions, dialOptions
	if doors {
		devicesOptions += fmt.Sprintf("b(%s^s^1)", FailsafeDoorContext)
	}
	if fb.Number != "" {
		allOptions += fmt.Sprintf("b(%s^mark^1)", FailsafeLoopContext)
	}
	steps, version := blockSteps(fb.Blocks.Patterns)
	renderCallerCheck(w, fb.Blocks, version)
	// A call that may be the emergency service calling back never ends for
	// silence, nor does its call to the fallback number (#2976). The failsafe
	// knows no departments, so within the hour it is every call
	w.dialplan(fmt.Sprintf(" same => n(ring),Set(_%s=${IF($[%s]?1)})", LineStaysVar, mayBeCallBack()))
	if fb.Number == "" {
		w.dialplan(fmt.Sprintf(" same => n,Dial(%s,%d,%s)", strings.Join(targets, "&"), ring, devicesOptions))
	} else {
		// The outside number may forward back here (#111): the guard says
		// whether this is a call the failsafe sent out itself
		w.dialplan(fmt.Sprintf(" same => n,Gosub(%s,s,1)", FailsafeLoopContext))
		w.dialplan(` same => n,GotoIf($["${GOSUB_RETVAL}" = "loop"]?looped)`)
		w.dialplan(` same => n,GotoIf($["${GOSUB_RETVAL}" = "held"]?held)`)
		w.dialplan(fmt.Sprintf(" same => n,Dial(%s,%d,%s)", strings.Join(targets, "&"), ring, allOptions))
	}
	w.dialplan(" same => n,Hangup()")
	w.dialplan(" same => n(blocked),Log(NOTICE,The failsafe refused a caller the server blocks on ${CHANNEL})")
	w.dialplan(" same => n,Hangup(21)")
	if fb.Number != "" {
		w.dialplan(" same => n(looped),Log(NOTICE,The failsafe refused a call its fallback number sent back on ${CHANNEL})")
		w.dialplan(" same => n,Hangup(17)")
		if devices := sortedEndpoints(fb.DeviceIDs); len(devices) > 0 {
			w.dialplan(fmt.Sprintf(" same => n(held),Dial(%s,%d,%s)", strings.Join(devices, "&"), ring, devicesOptions))
			w.dialplan(" same => n,Hangup()")
		} else {
			w.dialplan(" same => n(held),Log(NOTICE,The failsafe rings the fallback number for this caller already, or for its most callers without a number, and refused ${CHANNEL})")
			w.dialplan(" same => n,Hangup(17)")
		}
		var line Trunk
		if i := slices.IndexFunc(cfg.Trunks, func(t Trunk) bool { return t.ID == fb.TrunkID }); i >= 0 {
			line = cfg.Trunks[i]
		}
		renderFailsafeLoop(w, ring, fb.Mark, doors, line)
	}
	if doors {
		renderFailsafeDoor(w)
	}
	w.section(FailsafeBlocksContext, "The steps of the inbound failsafe's block check: each returns 1 when the",
		"caller's E.164 number matches one of its blocks; a step past the last returns end.")
	w.dialplan("exten => _X!,1,Return(end)")
	for i, st := range steps {
		w.dialplan(fmt.Sprintf(`exten => %d,1,Return(${REGEX("%s" ${%s})})`, i+1, st, blockE164Var))
	}
}

// FailsafeEmergencyEndContext is the hangup handler of the failsafe's
// emergency calls.
const FailsafeEmergencyEndContext = "neopbx-failsafe-emergency-end"

// When the failsafe last had an emergency call up: the global variable from
// its start on, and the entry in Asterisk's database from its end on.
const (
	failsafeEmergencyVar = "NPBX_FS_EMERGENCY_AT"
	failsafeEmergencyKey = fallbackFamily + "/emergency"
)

// mayBeCallBack is the expression that is true for CallBackSeconds after an
// emergency call, of the engine or of the failsafe. A time in the future (a
// clock set back) counts too, as in the engine.
func mayBeCallBack() string {
	var is []string
	for _, at := range []string{EmergencyAtVar, "DB(" + EmergencyAtFamily + "/" + EmergencyAtKey + ")", failsafeEmergencyVar, "DB(" + failsafeEmergencyKey + ")"} {
		is = append(is, fmt.Sprintf("${EPOCH} - 0${FILTER(0-9,${%s})} <= %d", at, CallBackSeconds))
	}
	return strings.Join(is, " | ")
}

// The inbound failsafe's guard against a fallback number that forwards
// back here (#111).
const (
	// fallbackHops is how many calls without a caller number the failsafe
	// has up to the fallback's outside number at once, those it started
	// within the ring time: what ends a loop whose calls come back without
	// a caller. Callers with a number do not count.
	fallbackHops = 5
	// fallbackSlack is what a call that was sent out may take past the
	// ring time to come back, in seconds.
	fallbackSlack = 15
	// fallbackFamily holds the calls up to the outside number in
	// Asterisk's database: from<end of the caller's number>, or out1 to
	// out<fallbackHops> for callers without one. The value starts with the
	// ten digits of EPOCH when the call started. failsafeEmergencyKey is
	// in it too.
	fallbackFamily = "neopbx-failsafe"
	loopCallerVar  = "NPBX_FS_FROM"
	loopHopVar     = "NPBX_FS_HOP"
	loopKeyVar     = "NPBX_FS_KEY"
	loopEntryVar   = "NPBX_FS_ENTRY"
	loopMineVar    = "NPBX_FS_MINE"
	// loopDigits are how many digits from the end of a number the guard
	// compares: a provider may send the caller back in another form.
	loopDigits = 9
)

// renderFailsafeLoop writes FailsafeLoopContext. Extension s returns loop
// for a call that carries this server's mark (InboundFallback.Mark), which
// only a call its failsafe sent out itself has; another server's mark says
// nothing here (#2778), so its call goes on as one without. It returns held for one that may be such a call and rings the fallback's
// devices only; and nothing for one that may go out, which it then writes
// down.
//
// A provider may drop the mark, so a caller whose number the failsafe is
// ringing the outside number for right now is held: a forward keeps the
// caller. It may as well be a second person of a company that shows one
// number, or a control room that calls back twice, so held is not refused
// while the fallback has devices. The number it called does not count: the
// outside number forwards to the office's main number, whichever one the
// caller dialled. Callers without a number cannot be told apart, and no one
// of them is held for another: only fallbackHops of them at once are the
// most. No caller with a number is ever held for somebody else's calls.
//
// The entry goes when the call ends (extension end, its hangup handler) and
// counts for the ring time and fallbackSlack only, so a caller who tries
// again, and a person who calls back, goes out as ever, and a crash leaves
// nothing that holds anybody.
// Nothing here is on the way of a device's call or an emergency number.
//
// Everything a caller sends goes into an expression as digits.
func renderFailsafeLoop(w *confWriter, ring int, mark string, doors bool, line Trunk) {
	entry := fmt.Sprintf("%s/${%s}", fallbackFamily, loopKeyVar)
	w.section(FailsafeLoopContext, "Whether an inbound call is one the failsafe sent to its fallback number and",
		"got back (loop), or may be one (held), and the mark of the calls it sends out.")
	// The letter keeps the comparison one of texts: as numbers, two marks
	// that differ in their last digits would be equal
	w.dialplan(fmt.Sprintf(`exten => s,1,GotoIf($["m${FILTER(0-9,${PJSIP_HEADER(read,%s)})}" = "m%s"]?loop)`, FailsafeMarkHeader, mark))
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=${FILTER(0-9,${%s:-%d})})", loopCallerVar, blockCallerVar, loopDigits))
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=1)", loopHopVar))
	w.dialplan(fmt.Sprintf(` same => n(next),Set(%s=${IF($["${%s}" = ""]?out${%s}:from${%s})})`, loopKeyVar, loopCallerVar, loopHopVar, loopCallerVar))
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=${FILTER(0-9,${DB(%s)})})", loopEntryVar, entry))
	// An entry that is missing, broken, too old or in the future (a clock
	// set back) is a free one
	age := fmt.Sprintf("${EPOCH} - 0${%s:0:10}", loopEntryVar)
	w.dialplan(fmt.Sprintf(" same => n,GotoIf($[%s >= 0 & %s < %d]?up)", age, age, ring+fallbackSlack))
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=${EPOCH}-${UNIQUEID})", loopMineVar))
	w.dialplan(fmt.Sprintf(" same => n,Set(DB(%s)=${%s})", entry, loopMineVar))
	w.dialplan(fmt.Sprintf(" same => n,Set(CHANNEL(hangup_handler_push)=%s,end,1)", FailsafeLoopContext))
	w.dialplan(" same => n,Return()")
	w.dialplan(fmt.Sprintf(" same => n(up),Set(%s=$[${%s} + 1])", loopHopVar, loopHopVar))
	w.dialplan(fmt.Sprintf(` same => n,GotoIf($["${%s}" = "" & ${%s} <= %d]?next)`, loopCallerVar, loopHopVar, fallbackHops))
	w.dialplan(" same => n,Return(held)")
	w.dialplan(" same => n(loop),Return(loop)")
	// The call is over: its entry goes, unless another call has it by now
	w.dialplan(fmt.Sprintf(`exten => end,1,GotoIf($["${DB(%s)}" != "${%s}"]?done)`, entry, loopMineVar))
	w.dialplan(fmt.Sprintf(" same => n,Set(DB_DELETE(%s)=)", entry))
	w.dialplan(" same => n(done),Return()")
	// The pre-dial handler of the calls to the fallback
	w.dialplan(fmt.Sprintf("exten => mark,1,Set(PJSIP_HEADER(add,%s)=%s)", FailsafeMarkHeader, mark))
	if doors {
		// Dial takes one handler, so this one does the doors' too
		w.dialplan(fmt.Sprintf(" same => n,Gosub(%s,s,1)", FailsafeDoorContext))
	}
	if line.LineInFrom {
		// Its provider takes only the line in From. The caller's number, unless
		// they hide it, goes where the provider reads the number shown
		w.dialplan(fmt.Sprintf(` same => n,GotoIf($["${CHANNEL(endpoint)}" != "%s"]?done)`, TrunkEndpoint(line.ID)))
		w.dialplan(` same => n,Set(NPBX_SHOWN=${IF($["${CONNECTEDLINE(num-pres):0:7}" = "allowed"]?${FILTER(0-9+,${CONNECTEDLINE(num)})})})`)
		w.dialplan(" same => n,Set(CONNECTEDLINE(pres,i)=allowed)")
		w.dialplan(fmt.Sprintf(" same => n,Set(CONNECTEDLINE(num,i)=%s)", line.LineUser()))
		w.dialplan(" same => n,Set(CONNECTEDLINE(name,i)=${NPBX_SHOWN})")
		w.dialplan(` same => n,GotoIf($["${NPBX_SHOWN}" = ""]?done)`)
		for _, header := range []string{"P-Asserted-Identity", "P-Preferred-Identity"} {
			w.dialplan(fmt.Sprintf(" same => n,Set(PJSIP_HEADER(add,%s)=<sip:${NPBX_SHOWN}@%s>)", header, line.ppiDomain()))
		}
		w.dialplan(" same => n(done),Return()")
		return
	}
	w.dialplan(" same => n,Return()")
}

// noTones keeps every tone from the channel it runs on, as telephone events
// and as SIP INFO. The door's code goes out from the call engine alone, so
// with the server down no call opens a door.
const noTones = "Set(PJSIP_DTMF_MODE()=none)"

// renderFailsafeDoor writes FailsafeDoorContext. A station that would keep its
// tones is not rung; its emergency calls go out whatever that step does.
func renderFailsafeDoor(w *confWriter) {
	w.section(FailsafeDoorContext, "Before a call of the failsafe rings a door station: no tone of the other side",
		"reaches it, so nobody opens the door with the code.")
	w.dialplan(fmt.Sprintf(`exten => s,1,GotoIf($["${%s}" = ""]?done)`, DoorStationVar))
	w.dialplan(" same => n," + noTones)
	w.dialplan(` same => n,GotoIf($["${PJSIP_DTMF_MODE()}" = "none"]?done)`)
	w.dialplan(" same => n,Hangup()")
	w.dialplan(" same => n(done),Return()")
}

// FailsafeBlocksContext holds the steps of the inbound failsafe's block
// check, one extension each, so their number never moves a priority of
// FailsafeInboundContext.
const FailsafeBlocksContext = "neopbx-failsafe-blocks"

// The inbound failsafe's variables: the position its reading has reached,
// the caller number it read, that number in E.164, the step of the block
// check and the version of the steps it started with.
const (
	blockAtVar      = "NPBX_FS_AT"
	blockCallerVar  = "NPBX_FS_CALLER"
	blockE164Var    = "NPBX_FS_E164"
	blockStepVar    = "NPBX_FS_STEP"
	blockVersionVar = "NPBX_FS_VERSION"
)

// funcArgBytes is what Asterisk holds of a dialplan function's arguments
// once their variables are in: a longer REGEX is cut, and from about 100
// bytes more it fails and its step never blocks (review of #1976).
const funcArgBytes = 4095

// blockSubjectBytes is the longest E.164 number the failsafe reads: a
// plus, a country code of three digits and callerMax digits (a plan
// without a national prefix reads the whole caller as the national
// number).
const blockSubjectBytes = 4 + callerMax

// blockStepBytes bounds the regular expression of one step, so that
// REGEX("<step>" <number>) always fits in funcArgBytes.
const blockStepBytes = funcArgBytes - len(`REGEX("`) - len(`" `) - len(`)`) - blockSubjectBytes

// blockSteps puts the block patterns' regular expressions into steps of
// at most blockStepBytes, and gives their version: a hash of the steps.
func blockSteps(patterns []string) (steps []string, version string) {
	var step []string
	size := 0
	flush := func() {
		if len(step) > 0 {
			steps = append(steps, strings.Join(step, "|"))
		}
		step, size = nil, 0
	}
	for _, p := range patterns {
		re := blockRegex(p)
		if re == "" {
			continue
		}
		if size > 0 && size+1+len(re) > blockStepBytes {
			flush()
		}
		step = append(step, re)
		size += 1 + len(re)
	}
	flush()
	h := sha256.Sum256([]byte(strings.Join(steps, "\n")))
	return steps, hex.EncodeToString(h[:6])
}

// renderCallerCheck writes the inbound failsafe's check of the server's
// blocks, the steps before its Dial (label ring). The same number of
// steps runs whatever the blocks are, so a dialplan reload never moves a
// call's place in this context; the steps of the blocks are extensions of
// FailsafeBlocksContext, and a reload in the middle of them starts the
// check again (the version it started with is no longer the one written).
//
// It reads the caller as the engine reads the number at the start of what
// the line sent (numbering.LeadingNumber): up to the first byte that is
// neither a digit, a separator nor a plus with only separators before it,
// at most callerMax bytes, without its separators. A caller without a
// digit is anonymous. One with digits is read into E.164 with the
// server's plan; one the plan cannot read so rings, as the failsafe
// cannot tell its blocks. Each block pattern is a regular expression on
// the E.164 number with numbering.Match's meaning; a match ends the call
// with cause 21, as the engine refuses a blocked caller. Every value that
// goes into an expression is digits and a leading plus by then, and the
// caller's bytes go through FILTER one at a time, as in
// CallerNumberContext.
func renderCallerCheck(w *confWriter, bl CallerBlocks, version string) {
	num := "CALLERID(num)"
	digitsSeps := filterChars("0123456789" + numbering.EmergencySeparators)
	// What may not come before the plus: a digit or another plus
	w.dialplan(fmt.Sprintf("exten => s,1,Set(%s=0)", blockAtVar))
	w.dialplan(fmt.Sprintf(" same => n(lead),GotoIf($[${%s} >= ${LEN(${%s})} | ${%s} >= %d]?cut)", blockAtVar, num, blockAtVar, callerMax))
	w.dialplan(fmt.Sprintf(" same => n,GotoIf($[${LEN(${FILTER(%s,${%s:${%s}:1})})} = 0]?plus)", digitsSeps, num, blockAtVar))
	w.dialplan(fmt.Sprintf(" same => n(on),Set(%s=$[${%s} + 1])", blockAtVar, blockAtVar))
	w.dialplan(" same => n,Goto(lead)")
	w.dialplan(fmt.Sprintf(" same => n(plus),GotoIf($[${LEN(${FILTER(+,${%s:${%s}:1})})} = 0]?cut)", num, blockAtVar))
	w.dialplan(fmt.Sprintf(" same => n,GotoIf($[${LEN(${FILTER(0-9+,${%s:0:${%s}})})} = 0]?on)", num, blockAtVar))
	w.dialplan(fmt.Sprintf(" same => n(cut),Set(%s=${FILTER(0-9+,${%s:0:${%s}})})", blockCallerVar, num, blockAtVar))
	w.dialplan(fmt.Sprintf(" same => n,GotoIf($[${LEN(${FILTER(0-9,${%s})})} = 0]?anonymous)", blockCallerVar))
	// Into E.164, in numbering.Plan.Received's order. Each branch has its
	// step whatever the plan and the trunks are, with a condition that
	// does not hold when it does not apply.
	caller := "${" + blockCallerVar + "}"
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=)", blockE164Var))
	w.dialplan(fmt.Sprintf(` same => n,GotoIf($["${%s:0:1}" = "+"]?e164)`, blockCallerVar))
	noPlus := "0"
	if len(bl.TrunksWithoutPlus) > 0 {
		var is []string
		for _, id := range bl.TrunksWithoutPlus {
			is = append(is, fmt.Sprintf(`"${CHANNEL(endpoint)}" = "%s"`, TrunkEndpoint(id)))
		}
		noPlus = fmt.Sprintf(`("${%s:0:1}" != "0") & (%s)`, blockCallerVar, strings.Join(is, " | "))
	}
	w.dialplan(fmt.Sprintf(" same => n,GotoIf($[%s]?noplus)", noPlus))
	ip, np := bl.InternationalPrefix, bl.NationalPrefix
	international := "0"
	if ip != "" {
		international = fmt.Sprintf(`"${%s:0:%d}" = "%s"`, blockCallerVar, len(ip), ip)
	}
	w.dialplan(fmt.Sprintf(" same => n,GotoIf($[%s]?international)", international))
	// Without a national prefix the number is national as dialled
	national := "1"
	if np != "" {
		national = fmt.Sprintf(`"${%s:0:%d}" = "%s"`, blockCallerVar, len(np), np)
	}
	w.dialplan(fmt.Sprintf(" same => n,GotoIf($[%s]?national)", national))
	// A whole national number without its prefix: ten digits in North
	// America (#2673)
	whole := "0"
	if n := bl.NationalWithoutPrefix; n > 0 {
		whole = fmt.Sprintf(`${LEN(${%s})} = %d & "${%s:0:1}" != "0"`, blockCallerVar, n, blockCallerVar)
	}
	w.dialplan(fmt.Sprintf(" same => n,GotoIf($[%s]?whole:ring)", whole))
	w.dialplan(fmt.Sprintf(" same => n(whole),Set(%s=+%s%s)", blockE164Var, bl.CountryCode, caller))
	w.dialplan(" same => n,Goto(check)")
	w.dialplan(fmt.Sprintf(" same => n(e164),Set(%s=%s)", blockE164Var, caller))
	w.dialplan(" same => n,Goto(check)")
	w.dialplan(fmt.Sprintf(" same => n(noplus),Set(%s=+%s)", blockE164Var, caller))
	w.dialplan(" same => n,Goto(check)")
	w.dialplan(fmt.Sprintf(" same => n(international),Set(%s=+${%s:%d})", blockE164Var, blockCallerVar, len(ip)))
	w.dialplan(" same => n,Goto(check)")
	w.dialplan(fmt.Sprintf(" same => n(national),Set(%s=+%s${%s:%d})", blockE164Var, bl.CountryCode, blockCallerVar, len(np)))
	// The steps, until one returns 1 or the steps end
	w.dialplan(fmt.Sprintf(" same => n(check),Set(%s=1)", blockStepVar))
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=%s)", blockVersionVar, version))
	w.dialplan(fmt.Sprintf(` same => n(step),GotoIf($["${%s}" != "%s"]?check)`, blockVersionVar, version))
	w.dialplan(fmt.Sprintf(" same => n,Gosub(%s,${%s},1)", FailsafeBlocksContext, blockStepVar))
	w.dialplan(fmt.Sprintf(` same => n,GotoIf($["${%s}" != "%s"]?check)`, blockVersionVar, version))
	w.dialplan(` same => n,GotoIf($["${GOSUB_RETVAL}" = "end"]?ring)`)
	w.dialplan(` same => n,GotoIf($["${GOSUB_RETVAL}" = "1"]?blocked)`)
	w.dialplan(fmt.Sprintf(" same => n,Set(%s=$[${%s} + 1])", blockStepVar, blockStepVar))
	w.dialplan(" same => n,Goto(step)")
	anonymous := "ring"
	if slices.Contains(bl.Patterns, numbering.Anonymous) {
		anonymous = "blocked"
	}
	w.dialplan(fmt.Sprintf(" same => n(anonymous),Goto(%s)", anonymous))
}

// blockRegex is a block pattern as a regular expression on an E.164
// number, with numbering.Match's meaning; "" for "anonymous", which is no
// number. The plus is written as a set: a backslash means something to
// the dialplan's reader.
func blockRegex(pattern string) string {
	if pattern == numbering.Anonymous {
		return ""
	}
	body := strings.Trim(pattern, "*")
	body = strings.ReplaceAll(body, "+", "[+]")
	first, last := strings.HasPrefix(pattern, "*"), strings.HasSuffix(pattern, "*")
	if !first {
		body = "^" + body
	}
	if !last {
		body += "$"
	}
	return body
}

// sortedEndpoints returns "PJSIP/dev-<id>" for each device, sorted.
func sortedEndpoints(ids []string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = "PJSIP/" + DeviceEndpoint(id)
	}
	sort.Strings(out)
	return out
}

// sortedAliases lists the aliases of the emergency numbers that are no
// emergency number themselves and lead to one, sorted.
func sortedAliases(aliases map[string]string, numbers []string) []string {
	is := map[string]bool{}
	for _, n := range numbers {
		is[n] = true
	}
	var out []string
	for a, n := range aliases {
		if is[n] && !is[a] {
			out = append(out, a)
		}
	}
	sort.Strings(out)
	return out
}

// FailsafePPIContext is the pre-dial handler of the failsafe's emergency
// calls: an extension per trunk that sends P-Preferred-Identity (P42a).
const FailsafePPIContext = "neopbx-failsafe-ppi"

// ppiVar carries the emergency caller ID to the new channel of an
// emergency call, for its P-Preferred-Identity header.
const ppiVar = "NPBX_PPI"
