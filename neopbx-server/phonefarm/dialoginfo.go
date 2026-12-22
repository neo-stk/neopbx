package phonefarm

import (
	"context"
	"encoding/xml"
	"strings"
)

// Dialog is what a dialog-info body (RFC 4235) says about a BLF key: the
// first dialog of the monitored extension.
type Dialog struct {
	// Version is the document's version; it rises with every NOTIFY of a
	// subscription.
	Version int
	// State is "early" (ringing), "confirmed" (in a call), "terminated"
	// (idle), or "" when the body has no dialog.
	State string
	// Direction is "recipient" when the extension is being called,
	// "initiator" when it calls, or "".
	Direction string
	// OnHold is set when the local target carries +sip.rendering=no: the
	// extension holds the call.
	OnHold bool
	// Remote is the identity of the other side (a sip: URI) and
	// RemoteName its display name, while the extension rings.
	Remote     string
	RemoteName string
}

type xmlDialogInfo struct {
	Version int `xml:"version,attr"`
	Dialogs []struct {
		Direction string `xml:"direction,attr"`
		State     string `xml:"state"`
		Local     struct {
			Target struct {
				Params []struct {
					Name  string `xml:"pname,attr"`
					Value string `xml:"pvalue,attr"`
				} `xml:"param"`
			} `xml:"target"`
		} `xml:"local"`
		Remote struct {
			Identity struct {
				Display string `xml:"display,attr"`
				URI     string `xml:",chardata"`
			} `xml:"identity"`
		} `xml:"remote"`
	} `xml:"dialog"`
}

// Dialog reads a dialog-info body. ok is false when the body is no
// dialog-info document.
func (n Notification) Dialog() (d Dialog, ok bool) {
	var x xmlDialogInfo
	if err := xml.Unmarshal(n.Body, &x); err != nil {
		return d, false
	}
	d.Version = x.Version
	if len(x.Dialogs) == 0 {
		return d, true
	}
	first := x.Dialogs[0]
	d.State = strings.ToLower(strings.TrimSpace(first.State))
	d.Direction = first.Direction
	for _, p := range first.Local.Target.Params {
		if p.Name == "+sip.rendering" && strings.EqualFold(p.Value, "no") {
			d.OnHold = true
		}
	}
	d.Remote = strings.TrimSpace(first.Remote.Identity.URI)
	d.RemoteName = first.Remote.Identity.Display
	return d, true
}

type xmlPresence struct {
	Tuples []struct {
		Basic  string `xml:"status>basic"`
		Digium struct {
			Type    string `xml:"type,attr"`
			Subtype string `xml:"subtype,attr"`
			Message string `xml:",chardata"`
		} `xml:"status>digium_presence"`
	} `xml:"tuple"`
	Notes []string `xml:"note"`
}

// Presence is what a PIDF body (RFC 3863) says.
type Presence struct {
	// Basic is "open" or "closed" from the first tuple.
	Basic string
	// Note is the first note, such as "Ready" or "On the phone".
	Note string
	// Activity, Subtype and Message are the person's presence where the
	// body carries it (Asterisk adds it for Digium and Sangoma phones):
	// "away", "dnd", "available".
	Activity string
	Subtype  string
	Message  string
}

// Presence reads a PIDF body. ok is false when the body is no PIDF
// document.
func (n Notification) Presence() (p Presence, ok bool) {
	var x xmlPresence
	if err := xml.Unmarshal(n.Body, &x); err != nil {
		return p, false
	}
	for _, t := range x.Tuples {
		if p.Basic == "" && t.Basic != "" {
			p.Basic = strings.ToLower(strings.TrimSpace(t.Basic))
		}
		if p.Activity == "" && t.Digium.Type != "" {
			p.Activity, p.Subtype, p.Message = t.Digium.Type, t.Digium.Subtype, strings.TrimSpace(t.Digium.Message)
		}
	}
	if len(x.Notes) > 0 {
		p.Note = strings.TrimSpace(x.Notes[0])
	}
	return p, true
}

// WaitDialog waits for a dialog-info NOTIFY whose dialog matches, looking
// at the ones already received first.
func (s *Subscription) WaitDialog(ctx context.Context, match func(Dialog) bool) (Dialog, error) {
	n, err := s.Wait(ctx, func(n Notification) bool {
		d, ok := n.Dialog()
		return ok && match(d)
	})
	if err != nil {
		return Dialog{}, err
	}
	d, _ := n.Dialog()
	return d, nil
}

// WaitPresence waits for a PIDF NOTIFY that matches.
func (s *Subscription) WaitPresence(ctx context.Context, match func(Presence) bool) (Presence, error) {
	n, err := s.Wait(ctx, func(n Notification) bool {
		p, ok := n.Presence()
		return ok && match(p)
	})
	if err != nil {
		return Presence{}, err
	}
	p, _ := n.Presence()
	return p, nil
}

// Latest returns the newest NOTIFY of the subscription, and false before
// the first.
func (s *Subscription) Latest() (Notification, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.notes) == 0 {
		return Notification{}, false
	}
	return s.notes[len(s.notes)-1], true
}

// Refresh renews the subscription inside its dialog before it expires,
// as a desk phone does (RFC 6665): a SUBSCRIBE with the same Call-ID and
// tags, for another 600 seconds. The server answers with a NOTIFY of the
// current state.
func (s *Subscription) Refresh(ctx context.Context) error {
	return s.send(ctx, s.p.cfg.SubscribeExpires)
}
