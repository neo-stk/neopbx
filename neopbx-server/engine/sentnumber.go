package engine

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// takeSentNumber keeps the number of a caller from a line whose number the
// plan cannot read as a full one, such as an internal number of another phone
// system (#3580): everybody sees it as it came, and it is not anonymous.
//
// It stands in the place of a number only when nobody can reach anybody else
// with it (reachesSomebodyElse). Our 200, 112 or a number an outside line
// makes of it would be called back, and phones and apps would show our 200 as
// who calls. Then the caller has no number, and the name says what the line
// sent: "200 (Name of the line)". CallerIDReceived has it in both cases.
//
// It reports false for what is no number at all. Letters or other signs may
// hide a number no block can see, so that stays anonymous (#1944).
func (c *Call) takeSentNumber(from outsideCaller, t Trunk, r *Routing) (string, bool) {
	sent, ok := numbering.SentNumber(from.Number)
	if from.Hidden || !ok {
		return "", false
	}
	c.rec.CallerIDReceived = sent
	c.rec.Anonymous, c.caller.anonymous, c.caller.e164 = false, false, ""
	c.rec.From = Party{Number: sent, Name: from.Name, TrunkID: t.ID}
	if c.e.reachesSomebodyElse(r, sent) {
		// The channel forgets the number, as for a hidden caller, and gets
		// the name
		c.hide(c.caller)
		c.rec.From.Number, c.rec.From.Name = "", sentName(from.Name, sent, t.Name)
		c.caller.Number, c.shownNumber = "", "anonymous"
		c.setCallerID("CALLERID(name)", c.rec.From.Name)
		return sent, true
	}
	c.caller.Number, c.shownNumber = sent, sent
	c.setCallerID("CALLERID(num)", sent)
	return sent, true
}

// takeAsHidden takes a sent number for no number after all: one an emergency
// service has, on a call that may be the service calling back. It rings
// through and shows as a hidden number, like every call back that names none.
func (c *Call) takeAsHidden(from outsideCaller, trunk string) {
	c.hideUnreadableCaller()
	c.rec.Anonymous, c.caller.anonymous = true, true
	c.rec.From = Party{Name: from.Name, TrunkID: trunk}
	c.caller.Number, c.shownNumber = "", "anonymous"
	c.syncLeg(c.caller)
}

// emergencySent reports whether a sent number is an emergency number of a
// country in use, also behind the country code alone, as a line without a plus
// sends it ("49112").
func (r *Routing) emergencySent(sent string) bool {
	return slices.ContainsFunc(r.plansInUse(), func(p *numbering.Plan) bool {
		_, ok := p.Emergency(sent)
		if !ok && strings.HasPrefix(sent, p.CountryCode) {
			_, ok = p.Emergency("+" + sent)
		}
		return ok
	})
}

func (c *Call) setCallerID(name, value string) {
	ch := c.caller.Channel
	c.Do("set caller id", func(ctx context.Context, p asterisk.Port) error {
		return p.SetVariable(ctx, ch, name, value)
	})
}

// sentName is the name of a caller whose number stands in it: "200
// (Reception line)", "Max Weber 200 (Reception line)".
func sentName(name, number, line string) string {
	out := strings.TrimSpace(name + " " + number)
	if line != "" {
		out += " (" + line + ")"
	}
	// Asterisk reads a name between quotes (withLine)
	return strings.NewReplacer(`"`, "'", `\`, "/").Replace(out)
}

// reachesSomebodyElse reports whether somebody who dials a number a line sent
// may reach anybody: whoever has it here, an emergency service or a help line
// of a country in use, or a number of the outside world, which the server's
// area code or a rule that takes digits off can make of it. A directory that
// does not answer counts as yes.
func (e *Engine) reachesSomebodyElse(r *Routing, number string) bool {
	if r == nil || r.Plan == nil {
		return true
	}
	// The apps compare numbers without the zeros and the plus in front: 0200
	// would show there as our 200
	bare := strings.TrimPrefix(number, "+")
	for _, n := range []string{number, bare, strings.TrimPrefix(bare, "0"), strings.TrimPrefix(bare, "00")} {
		ctx, cancel := e.command()
		_, err := e.cfg.Directory.ResolveNumber(ctx, n)
		cancel()
		if !errors.Is(err, ErrUnknown) {
			return true
		}
	}
	lines := AllOutsideLines(r.Outbound)
	for _, p := range r.plansInUse() {
		if _, ok := p.EmergencyVia(number, lines); ok {
			return true
		}
		if _, ok := p.HelpLineVia(number, lines); ok {
			return true
		}
	}
	if _, err := r.Plan.Dialled(number, r.AreaCode); err == nil {
		return true
	}
	for _, rule := range r.Outbound {
		if (rule.StripDigits > 0 || rule.Prepend != "") && strings.HasPrefix(number, rule.Prefix) {
			if _, err := r.Plan.Dialled(rule.rewrite(number), r.AreaCode); err == nil {
				return true
			}
		}
	}
	return false
}

// sentForms are the forms a pattern of a block or of an inbound rule is
// compared with for such a number: as it came, and in E.164 when it starts as
// a national or an international number, so "+4930*" catches "030" with too
// many digits behind it. A short number stays what it is.
func (r *Routing) sentForms(sent string) []string {
	out := []string{sent}
	p := r.Plan
	if p == nil {
		return out
	}
	if p.InternationalPrefix != "" && strings.HasPrefix(sent, p.InternationalPrefix) || p.NationalPrefix == "0" && strings.HasPrefix(sent, "0") {
		if e := strings.TrimSuffix(p.PatternE164(sent+"*"), "*"); e != sent {
			out = append(out, e)
		}
	}
	return out
}

// sentMatches reports whether a pattern means such a number. "anonymous"
// never does.
func (r *Routing) sentMatches(pattern, sent string) bool {
	for _, form := range r.sentForms(sent) {
		if r.Plan.MatchAnyForm(pattern, form) {
			return true
		}
	}
	return false
}

// sentBlocked reports whether such a number is blocked for a department.
func (r *Routing) sentBlocked(sent, department string) bool {
	for _, form := range r.sentForms(sent) {
		if r.blocked(form, "inbound", department) {
			return true
		}
	}
	return false
}

// nobodyHas reports whether the number of a leg's party is one a line sent
// that reaches nobody from here (takeSentNumber).
func (c *Call) nobodyHas(l *Leg) bool {
	if l == nil || l.Trunk == "" || l.e164 != "" || l.anonymous || l.Role != RoleCaller {
		return false
	}
	r := c.e.lastRouting()
	return r == nil || r.Trunks[cmp.Or(l.cameOn, l.Trunk)].Bridge == nil
}
