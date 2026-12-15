package astconf

import (
	"fmt"
	"sort"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// anyNumber matches every dialled string that starts with a digit, "*", "#",
// "+" or an opening bracket ("(0049) 112", as a contact or a tel: link may
// carry a number). It does not match the special extensions (h, i, s, t),
// which a pattern such as "_." would.
const anyNumber = "_[0-9*#+(]!"

// dialledVar holds a dialled string without the characters people write
// numbers with, in the failsafe.
const dialledVar = "NPBX_DIALLED"

// safeExten is the dialled string for a Goto's argument: GotoIf and Goto
// split their arguments at commas and colons, so "112,1" would go to 112.
// Both become an x, which no emergency form has and the failsafe refuses,
// as the engine refuses a number with a comma.
const safeExten = `${REPLACE(EXTEN,\,:,x)}`

// failsafeVar holds the dialled string in the failsafe, with safeExten's
// replacements, so no comma splits a function's arguments.
const failsafeVar = "NPBX_FAILSAFE_EXTEN"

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
	w.setBool("clearglobalvars", true)

	w.section("globals")

	// Entry into the call engine. When the engine has not registered the
	// Stasis application, Stasis sets STASISSTATUS to FAILED right away and
	// the call goes on to the failsafe. When the engine is done with a call
	// and hands it back without a new place in the dialplan, it ends.
	entry := func(context, kind, failsafe, failsafeExten string, extens ...string) {
		w.section(context, fmt.Sprintf("Calls from %ss enter the call engine. The failsafe takes them when", kind),
			"the engine is not connected.")
		for _, e := range extens {
			w.dialplan(fmt.Sprintf("exten => %s,1,Stasis(%s,%s)", e, ARIApplication, kind))
			w.dialplan(fmt.Sprintf(` same => n,GotoIf($["${STASISSTATUS}" = "FAILED"]?%s,%s,1)`, failsafe, failsafeExten))
			w.dialplan(" same => n,Hangup()")
		}
	}
	entry(DeviceContext, "device", FailsafeDispatchContext, safeExten, anyNumber)
	entry(TrunkContext, "trunk", FailsafeInboundContext, "s", append([]string{anyNumber, "s"}, contactExtensions(cfg)...)...)
	faxDetectEntry(w, cfg)

	// SIP MESSAGE requests of every endpoint land here. The context has no
	// extensions, so Asterisk answers them with 404.
	w.section(MessageContext, "SIP MESSAGE from devices and trunks. No extensions: every MESSAGE is",
		"refused with 404 and never reaches the call dialplan.")

	renderGuestContext(w, cfg)
	renderHints(w, cfg)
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

func renderHints(w *confWriter, cfg Config) {
	hints := append([]Hint(nil), cfg.Hints...)
	sort.Slice(hints, func(i, j int) bool { return hints[i].Extension < hints[j].Extension })
	line := func(h Hint) string {
		devs := sortedEndpoints(h.DeviceIDs)
		if h.CustomState {
			devs = append(devs, "Stasis:"+CustomStateName(h.Extension))
		}
		l := fmt.Sprintf("exten => %s,hint,%s", h.Extension, strings.Join(devs, "&"))
		if h.Presence {
			l += ",CustomPresence:" + h.Extension
		}
		return l
	}
	w.section(HintContext, "Hints for BLF keys and presence. Devices without a subscribe scope",
		"subscribe here (the endpoints' subscribe_context).")
	departments := map[string]bool{}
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
	}
}

func renderFailsafe(w *confWriter, cfg Config) {
	e := cfg.Emergency
	numbers := emergencyNumberSet(e)
	routes := len(e.Route) > 0
	for _, d := range cfg.Devices {
		routes = routes || len(d.EmergencyRoute) > 0
	}
	emergency := routes && len(numbers) > 0

	// The engine hands calls over here, and so do the device entry and a
	// device that may call emergency numbers only: on to the company's own
	// failsafe context when its endpoint names one, else the server's.
	w.section(FailsafeDispatchContext,
		"Failsafe for calls from devices: on to the failsafe context of the",
		"device's company when its endpoint names one, else the server's.",
	)
	w.dialplan(fmt.Sprintf(`exten => %s,1,GotoIf($["${%s}" != ""]?${%s},%s,1)`, anyNumber, FailsafeContextVar, FailsafeContextVar, safeExten))
	w.dialplan(fmt.Sprintf(" same => n,Goto(%s,%s,1)", FailsafeDeviceContext, safeExten))

	aliases := emergencyAliases(e)
	plain := map[string]bool{}
	for a := range aliases {
		plain[a] = true
	}
	for _, n := range numbers {
		plain[n] = true
	}
	devices := func(context string, lines []numbering.OutsideLine, comment ...string) {
		w.section(context, comment...)
		if emergency {
			for _, n := range numbers {
				w.dialplan(fmt.Sprintf("exten => %s,1,Goto(%s,${EXTEN},1)", n, FailsafeEmergencyContext))
			}
			// The other forms people dial (an outside-line 0 before 112) go
			// out as the number itself.
			for _, a := range sortedAliases(aliases, numbers) {
				w.dialplan(fmt.Sprintf("exten => %s,1,Goto(%s,%s,1)", a, FailsafeEmergencyContext, aliases[a]))
			}
			// The forms after an outside line of the rules (P152, P153),
			// a pattern for the digits a rule takes off without naming them.
			for _, v := range emergencyVia(e.Countries, lines, plainOf(plain)) {
				w.dialplan(fmt.Sprintf("exten => %s,1,Goto(%s,%s,1)", v.exten, FailsafeEmergencyContext, v.number))
			}
		}
		// A number written with spaces, brackets or dots ("+49 (0) 112")
		// matches nothing above: it is tried once more without them, exactly
		// as the engine reads it (numbering.EmergencyKey). A number with any
		// other character ("112,1", "11x2") is refused, as the engine refuses
		// it. The lengths are compared, so the dialled string never goes into
		// an expression.
		digits := filterChars(numbering.EmergencyDigits)
		w.dialplan(fmt.Sprintf("exten => %s,1,Set(%s=%s)", anyNumber, failsafeVar, safeExten))
		w.dialplan(fmt.Sprintf(" same => n,Set(%s=${FILTER(%s,${%s})})", dialledVar, digits, failsafeVar))
		w.dialplan(fmt.Sprintf(" same => n,GotoIf($[${LEN(${FILTER(%s,${%s})})} != ${LEN(${%s})}]?refuse)",
			digits+filterChars(numbering.EmergencySeparators), failsafeVar, failsafeVar))
		w.dialplan(fmt.Sprintf(" same => n,GotoIf($[${LEN(${%s})} = 0 | ${LEN(${%s})} = ${LEN(${%s})}]?refuse)", dialledVar, dialledVar, failsafeVar))
		w.dialplan(fmt.Sprintf(" same => n,Goto(%s,${%s},1)", context, dialledVar))
		w.dialplan(" same => n(refuse),Hangup(34)")
	}
	devices(FailsafeDeviceContext, e.OutsideLines,
		"Failsafe for calls from devices: emergency numbers go out through the",
		"emergency route, everything else is refused with cause 34 (no circuit).",
	)
	companies := make([]string, 0, len(e.CompanyLines))
	for c := range e.CompanyLines {
		companies = append(companies, c)
	}
	sort.Strings(companies)
	for _, c := range companies {
		devices(FailsafeCompanyContext(c), e.CompanyLines[c],
			"Failsafe for calls from the devices of company "+c+": as "+FailsafeDeviceContext+",",
			"also through the outside lines of the company's own rules.",
		)
	}

	if emergency {
		w.section(FailsafeEmergencyContext,
			"Emergency calls try the trunks of the device's emergency route (set_var on",
			"its endpoint) or else of the server's, in turn, the next one after any",
			"failure. Each trunk carries its own caller ID, and they are never anonymous.",
		)
		trunk := func(i int) string { return fmt.Sprintf("%s%d", EmergencyTrunkVar, i) }
		cid := func(i int) string { return fmt.Sprintf("%s%d", EmergencyCallerIDVar, i) }
		for _, n := range numbers {
			w.dialplan(fmt.Sprintf(`exten => %s,1,GotoIf($["${%s}" != ""]?route)`, n, trunk(1)))
			for i, hop := range e.Route {
				w.dialplan(fmt.Sprintf(" same => n,Set(%s=%s)", trunk(i+1), TrunkEndpoint(hop.TrunkID)))
				if hop.CallerID != "" {
					w.dialplan(fmt.Sprintf(" same => n,Set(%s=%s)", cid(i+1), hop.CallerID))
				}
			}
			w.dialplan(" same => n(route),Set(NPBX_HOP=1)")
			w.dialplan(fmt.Sprintf(" same => n(next),Set(NPBX_TRUNK=${%s${NPBX_HOP}})", EmergencyTrunkVar))
			w.dialplan(` same => n,GotoIf($["${NPBX_TRUNK}" = ""]?none)`)
			w.dialplan(fmt.Sprintf(` same => n,GotoIf($["${%s${NPBX_HOP}}" = ""]?dial)`, EmergencyCallerIDVar))
			w.dialplan(fmt.Sprintf(" same => n,Set(CALLERID(num)=${%s${NPBX_HOP}})", EmergencyCallerIDVar))
			w.dialplan(" same => n(dial),Set(CALLERID(num-pres)=allowed)")
			w.dialplan(" same => n,Dial(PJSIP/${EXTEN}@${NPBX_TRUNK})")
			w.dialplan(` same => n,GotoIf($["${DIALSTATUS}" = "ANSWER"]?done)`)
			w.dialplan(" same => n,Set(NPBX_HOP=$[${NPBX_HOP} + 1])")
			w.dialplan(" same => n,Goto(next)")
			w.dialplan(" same => n(none),Hangup(34)")
			w.dialplan(" same => n(done),Hangup()")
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
	w.dialplan(fmt.Sprintf("exten => s,1,Dial(%s,%d)", strings.Join(targets, "&"), ring))
	w.dialplan(" same => n,Hangup()")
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

// plainOf returns the set as a map for emergencyVia.
func plainOf(set map[string]bool) map[string]string {
	out := make(map[string]string, len(set))
	for k := range set {
		out[k] = k
	}
	return out
}
