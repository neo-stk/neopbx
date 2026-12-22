package astconf

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// GuestContext is the dialplan context of the guest endpoints: website
// visitors who call through a live chat widget (docs/live-chat.md).
const GuestContext = "neopbx-guests"

// GuestTarget is the one extension a guest may dial; anything else gets
// 404 from the dialplan before the call engine sees it.
const GuestTarget = "call"

// GuestPrefix starts the name of every guest endpoint.
const GuestPrefix = "gst-"

// Guest is one guest slot: a PJSIP endpoint a visitor's browser calls
// from, through the server's guest socket. It has no password and no aor.
// Its address list takes only the loopback addresses, which is where the
// server's socket connects from, so the endpoint cannot be used from
// anywhere else: not over UDP, TCP or TLS from the network, and not over
// the server's own SIP socket, which the guest socket does not share. It
// can make calls and nothing else: no registration, no subscription, no
// video.
type Guest struct {
	// Name is the endpoint's name, "gst-" and lowercase letters, digits
	// and dashes.
	Name string
	// CallerName is the caller ID name Asterisk sets on the channel; the
	// engine names the visitor itself.
	CallerName string
}

var reGuestName = regexp.MustCompile(`^gst-[a-z0-9-]{1,40}$`)

// guestCodecs are audio only: a browser offers Opus, and G.711 is there
// for a browser that does not.
var guestCodecs = []string{"opus", "alaw", "ulaw"}

func (c *checker) guests(list []Guest) {
	seen := map[string]bool{}
	for i, g := range list {
		f := fmt.Sprintf("guests[%d]", i)
		if !reGuestName.MatchString(g.Name) {
			c.add(f+".name", "must be gst- and 1 to 40 lowercase letters, digits and dashes")
		} else if seen[g.Name] {
			c.add(f+".name", "%q is used twice", g.Name)
		}
		seen[g.Name] = true
		c.displayName(f+".caller_name", g.CallerName)
	}
}

// renderGuests writes the guest endpoints into the devices' file.
func renderGuests(w *confWriter, cfg Config) {
	if len(cfg.Guests) == 0 {
		return
	}
	guests := append([]Guest(nil), cfg.Guests...)
	sort.Slice(guests, func(i, j int) bool { return guests[i].Name < guests[j].Name })
	w.blank()
	w.comment("Guest slots of the live chat widgets: calls from website visitors through",
		"the server's guest socket, to one destination each. Loopback only, no",
		"password, no registration.")
	codecs := guestCodecs
	if cfg.NoOpus {
		codecs = CodecsWithoutOpus(codecs)
	}
	for _, g := range guests {
		w.section(g.Name)
		w.set("type", "endpoint")
		w.set("context", GuestContext)
		w.set("message_context", MessageContext)
		w.set("identify_by", "username")
		w.set("callerid", `"`+g.CallerName+`" <>`)
		w.set("disallow", "all")
		w.set("allow", strings.Join(codecs, ","))
		w.set("dtmf_mode", "rfc4733")
		w.setBool("direct_media", false)
		w.setBool("allow_overlap", false)
		w.setBool("allow_subscribe", false)
		w.setBool("webrtc", true)
		w.set("from_domain", WebRTCFromDomain)
		w.set("moh_suggest", "default")
		socketPeersOnly(w, cfg.System.HTTP)
	}
}

// socketPeersOnly writes the address list of an endpoint that only the
// server's own sockets reach: every address is refused but the networks
// the server connects to Asterisk from.
func socketPeersOnly(w *confWriter, h HTTPServer) {
	w.set("deny", "0.0.0.0/0.0.0.0")
	w.set("deny", "::/0")
	for _, n := range h.SocketPeers() {
		w.set("permit", n)
	}
}

// renderGuestContext writes the guests' dialplan: GuestTarget enters the
// call engine, nothing else exists. There is no failsafe: without the
// engine a guest has nobody to call.
func renderGuestContext(w *confWriter, cfg Config) {
	if len(cfg.Guests) == 0 {
		return
	}
	w.section(GuestContext, "Calls of website visitors enter the call engine, which sends them to",
		"the widget's destination. Every other extension is unknown.")
	w.dialplan(fmt.Sprintf("exten => %s,1,Stasis(%s,guest)", GuestTarget, ARIApplication))
	w.dialplan(" same => n,Hangup(21)")
}
