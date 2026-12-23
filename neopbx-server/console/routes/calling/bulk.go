package calling

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	forwardroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/doors"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// refusal is a refusal of the store as the shared bulk and import answers
// carry it, with the field it is about; any other error stays as it is.
func refusal(err error, field string) error {
	if p, ok := voicemail.AsProblem(err); ok {
		return &routeutil.Refusal{Status: p.Status, Code: p.Code, Column: field}
	}
	p, ok := calling.AsProblem(err)
	if !ok {
		return err
	}
	vars := kit.Vars{}
	for k, v := range p.Vars {
		vars[k] = v
	}
	return &routeutil.Refusal{Status: p.Status, Code: p.Code, Vars: vars, Column: field}
}

// bulkUpdateExtensions changes several extensions at once (EXT-42, #330):
// the department, whether they are on, the outside calls, whether they
// show their number, the ring time, whether directories list them, whether
// their people get mails about new recordings, the transcripts of their recordings and voicemail, what one
// status does with calls and the voicemail greeting (#2630). All or nothing in one transaction, each
// extension saved as PATCH /api/extensions/{id} does, with one audit entry
// that names everything that changed on it.
// An extension the caller may not see refuses the request as one that does
// not exist, one they see but may not change with 403.
func (h *handlers) bulkUpdateExtensions(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs             []string `json:"ids"`
		Check           bool     `json:"check"`
		DepartmentID    *string  `json:"department_id"`
		Enabled         *bool    `json:"enabled"`
		OutboundCalls   *string  `json:"outbound_calls"`
		ShowNumber      *string  `json:"show_number"`
		RingSeconds     *int     `json:"ring_seconds"`
		HideInPhonebook *bool    `json:"hide_in_phonebook"`
		RecordingMail   *bool    `json:"recording_mail"`
		// RecordingTranscripts is server, on or off (#602)
		RecordingTranscripts *string `json:"recording_transcripts"`
		// VoicemailTranscripts is the same for their mailboxes (#2843)
		VoicemailTranscripts *string `json:"voicemail_transcripts"`
		// Forwarding names a status and the parts of its profile that
		// change; Greeting the greeting every box gets
		Forwarding json.RawMessage `json:"forwarding"`
		Greeting   *greetingChange `json:"greeting"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	notFound := func() { problem(w, r, calling.ErrExtensionNotFound) }
	ids, ok := routeutil.BulkIDs(w, r, in.IDs, notFound)
	if !ok {
		return
	}
	change := extensionFields{DepartmentID: in.DepartmentID, Enabled: in.Enabled, OutboundCalls: in.OutboundCalls,
		ShowNumber: in.ShowNumber, RingSeconds: in.RingSeconds, HideInPhonebook: in.HideInPhonebook, RecordingMail: in.RecordingMail,
		RecordingTranscripts: in.RecordingTranscripts, VoicemailTranscripts: in.VoicemailTranscripts}
	more, ok := h.bulkMore(w, r, in.Forwarding, in.Greeting, in.Check)
	if !ok {
		return
	}
	if change == (extensionFields{}) && more.nothing() {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.bulk_no_change", "bulk_no_change")
		return
	}
	if in.RecordingTranscripts != nil && *in.RecordingTranscripts == calling.TranscriptsOn {
		if err := routeutil.MayTurnTranscriptsOn(r, h.a); err != nil {
			problem(w, r, err)
			return
		}
	}
	if in.VoicemailTranscripts != nil && *in.VoicemailTranscripts == calling.TranscriptsOn {
		if err := routeutil.MayTurnVoicemailTranscriptsOn(r, h.a); err != nil {
			problem(w, r, err)
			return
		}
	}
	g := authn.Grants(r)
	if in.DepartmentID != nil {
		if id, ok := routeutil.ParseID(*in.DepartmentID); !ok || !g.HasIn("extension.edit", id) {
			problem(w, r, calling.ErrDepartmentInvalid)
			return
		}
	}
	keeping := h.a.Keeping()
	defer keeping.Done()
	var keys routeutil.PhoneKeys
	var changes []extensionChange
	var keep []authn.Keep
	started := false
	answer, ok := routeutil.Bulk(w, r, h.d.Store, ids, in.Check, notFound,
		func(ctx context.Context, tx *store.Tx, id int64) (string, error) {
			if !started {
				started = true
				if err := keys.Before(ctx, tx); err != nil {
					return "", err
				}
			}
			x, err := calling.GetExtension(ctx, tx, id)
			if err == calling.ErrExtensionNotFound || err == nil && !g.HasIn("extension.view", x.DepartmentID) && !g.HasIn("extension.edit", x.DepartmentID) {
				return "", routeutil.ErrNotThere
			}
			if err != nil {
				return "", err
			}
			if !g.HasIn("extension.edit", x.DepartmentID) {
				return x.Number, routeutil.NotAllowed("extension.edit")
			}
			name, from := x.Number, x.DepartmentID
			if err := change.apply(&x); err != nil {
				return name, refusal(err, "")
			}
			c, err := h.saveExtension(r, tx, x, from, &keys, change, func(x calling.Extension) (map[string]any, error) { return more.change(ctx, tx, x) })
			if err != nil {
				return name, refusal(err, "")
			}
			changes, keep = append(changes, c), append(keep, c.keep...)
			return name, nil
		},
		func(ctx context.Context, tx *store.Tx) error {
			if !keeping.MayKeepLess(w, r, authn.RetentionToken, keep...) {
				return routeutil.ErrAnswered
			}
			return keys.After(ctx, tx)
		})
	more.finish(ok)
	if !ok {
		return
	}
	h.s.Changed()
	h.extensionsSaved(r, changes, &keys)
	kit.OK(w, r, answer)
}

// greetingChange is the voicemail greeting every extension of a bulk change
// gets: a copy of another extension's, or with FromExtensionID "" the
// standard one.
type greetingChange struct {
	Kind            string `json:"kind"`
	FromExtensionID string `json:"from_extension_id"`
}

// bulkMore is what a bulk change does beside the extension itself.
type bulkMore struct {
	h     *handlers
	r     *http.Request
	check bool
	// profile is the JSON of the status's profile, status and fields what
	// it names
	profile json.RawMessage
	status  forwarding.Status
	fields  []string
	// greeting changes to a copy of source, or goes when source is nil
	greeting *greetingChange
	source   *voicemail.Greeting
	// made and old are the folders of new and replaced greetings, boxes
	// the boxes that changed
	made, old []string
	boxes     []int64
}

// bulkMore reads the forwarding and the greeting of a bulk change and
// answers a refusal of its own. A greeting is copied from a box the caller
// may listen to; one they may not answers as one without a greeting.
func (h *handlers) bulkMore(w http.ResponseWriter, r *http.Request, profile json.RawMessage, g *greetingChange, check bool) (*bulkMore, bool) {
	m := &bulkMore{h: h, r: r, check: check, greeting: g}
	if len(profile) > 0 && !bytes.Equal(profile, []byte("null")) {
		var p forwarding.Profile
		var named map[string]json.RawMessage
		dec := json.NewDecoder(bytes.NewReader(profile))
		dec.DisallowUnknownFields()
		if dec.Decode(&p) != nil || json.Unmarshal(profile, &named) != nil || !p.Status.Valid() || h.d.Forwarding == nil {
			problem(w, r, forwarding.ErrProfileInvalid)
			return nil, false
		}
		for name := range named {
			if name != "status" {
				m.fields = append(m.fields, name)
			}
		}
		slices.Sort(m.fields)
		m.profile, m.status = profile, p.Status
	}
	if g == nil {
		return m, true
	}
	refuse := func(err error) (*bulkMore, bool) {
		p, _ := voicemail.AsProblem(err)
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return nil, false
	}
	if g.Kind != voicemail.GreetingUnavailable && g.Kind != voicemail.GreetingBusy {
		return refuse(voicemail.ErrGreetingKind)
	}
	if h.d.Voicemail == nil {
		return refuse(voicemail.ErrGreetingNotFound)
	}
	if g.FromExtensionID == "" {
		return m, true
	}
	id, ok := routeutil.ParseID(g.FromExtensionID)
	if !ok {
		return refuse(voicemail.ErrGreetingNotFound)
	}
	var box int64
	var dept int64
	err := h.d.Store.QueryRow(r.Context(), `SELECT b.id, b.department_id FROM voicemail_boxes b JOIN extensions e ON e.id = b.extension_id
		WHERE e.id = ?`, id).Scan(&box, &dept)
	own, isOwn := h.ownExtension(r)
	grants := authn.Grants(r)
	if err != nil || !(isOwn && own.ID == id) && !grants.HasIn("voicemail.view", dept) && !grants.HasIn("voicemail.edit", dept) {
		return refuse(voicemail.ErrGreetingNotFound)
	}
	src, err := voicemail.GetGreeting(r.Context(), h.d.Store, box, g.Kind)
	if _, ok := voicemail.AsProblem(err); ok {
		return refuse(err)
	}
	if err != nil {
		routeutil.Internal(w, r, "greeting", err)
		return nil, false
	}
	err = h.d.Voicemail.TakesGreetings(r.Context())
	if _, ok := voicemail.AsProblem(err); ok {
		return refuse(err)
	}
	if err != nil {
		routeutil.Internal(w, r, "greetings", err)
		return nil, false
	}
	m.source = &src
	return m, true
}

func (m *bulkMore) nothing() bool { return len(m.fields) == 0 && m.greeting == nil }

// change makes the forwarding and the greeting of x in the transaction and
// returns what the audit entry says about them.
func (m *bulkMore) change(ctx context.Context, tx *store.Tx, x calling.Extension) (map[string]any, error) {
	details := map[string]any{}
	if len(m.fields) > 0 {
		if err := doors.MayForward(ctx, tx, x.ID); err != nil {
			return nil, err
		}
		f, err := forwarding.GetForwarding(ctx, tx, x.ID)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(f.Profiles, func(p forwarding.Profile) bool { return p.Status == m.status })
		// What the request names replaces what the extension has
		p := f.Profiles[i]
		m.clearNamed(&p.Forward)
		if err := json.Unmarshal(m.profile, &p); err != nil {
			return nil, forwarding.ErrProfileInvalid
		}
		if err := m.ownBoxes(ctx, tx, x, &p.Forward); err != nil {
			return nil, err
		}
		if err := forwardroutes.CheckPlaces(m.h.d, m.r, tx, x, forwardroutes.Targets(f.Profiles[i:i+1]), forwardroutes.Targets([]forwarding.Profile{p})); err != nil {
			return nil, err
		}
		if err := m.h.d.Forwarding.UpdateForwarding(ctx, tx, x.ID, forwarding.ForwardingChange{Profiles: []forwarding.Profile{p}}); err != nil {
			return nil, err
		}
		details["forwarding"] = map[string]any{"status": string(m.status), "changed": m.fields}
	}
	if m.greeting == nil {
		return details, nil
	}
	now := m.h.d.Voicemail.Now()
	b, err := voicemail.ExtensionBox(ctx, tx, x.ID, now)
	if err != nil {
		return nil, err
	}
	g := authn.Grants(m.r)
	if own, isOwn := m.h.ownExtension(m.r); !(g.HasIn("voicemail.edit", x.DepartmentID) && g.HasIn("voicemail.edit", b.DepartmentID)) && !(isOwn && own.ID == x.ID) {
		return nil, routeutil.NotAllowed("voicemail.edit")
	}
	details["greeting"] = map[string]any{"kind": m.greeting.Kind, "from_extension_id": m.greeting.FromExtensionID}
	if m.source != nil && m.source.BoxID == b.ID {
		return details, nil
	}
	old := ""
	if m.source == nil {
		old, err = voicemail.DeleteGreeting(ctx, tx, b.ID, m.greeting.Kind, now)
		if p, ok := voicemail.AsProblem(err); ok && p == voicemail.ErrGreetingNotFound {
			err = nil
		}
	} else if !m.check {
		var folder string
		var by int64
		if p := authn.From(m.r); p != nil {
			by = p.Account.ID
		}
		folder, old, err = m.h.d.Voicemail.CopyGreeting(ctx, tx, *m.source, b.ID, by, now)
		m.made = append(m.made, folder)
	}
	if err != nil {
		return nil, err
	}
	m.old, m.boxes = append(m.old, old), append(m.boxes, b.ID)
	return details, nil
}

// ownBoxes sends a rule to voicemail that names no mailbox to the
// extension's own.
func (m *bulkMore) ownBoxes(ctx context.Context, tx *store.Tx, x calling.Extension, rules *forwarding.Rules) error {
	for _, rule := range []*forwarding.Rule{&rules.NoAnswer, &rules.Busy, &rules.Unregistered} {
		for _, t := range []*forwarding.Target{rule.Internal, rule.External} {
			if t == nil || t.Kind != voicemail.KindVoicemail || t.ID != "" || m.h.d.Voicemail == nil {
				continue
			}
			b, err := voicemail.ExtensionBox(ctx, tx, x.ID, m.h.d.Voicemail.Now())
			if err != nil {
				return err
			}
			t.ID = idText(b.ID)
		}
	}
	return nil
}

// clearNamed empties the rules the request names, so a new target takes
// nothing over from the old one.
func (m *bulkMore) clearNamed(rules *forwarding.Rules) {
	var named struct {
		Forward map[string]map[string]json.RawMessage `json:"forward"`
	}
	if json.Unmarshal(m.profile, &named) != nil {
		return
	}
	for condition, callers := range named.Forward {
		rule := map[string]*forwarding.Rule{string(forwarding.NoAnswer): &rules.NoAnswer, string(forwarding.Busy): &rules.Busy,
			string(forwarding.Unregistered): &rules.Unregistered}[condition]
		if rule == nil {
			continue
		}
		for caller := range callers {
			if caller == string(forwarding.External) {
				rule.External = nil
			} else {
				rule.Internal = nil
			}
		}
	}
}

// finish removes the files the change left behind and tells the engine and
// the people of the changed boxes, once the transaction ended.
func (m *bulkMore) finish(changed bool) {
	if !changed {
		if len(m.made) > 0 {
			m.h.d.Voicemail.RemoveFiles(m.made...)
		}
		return
	}
	if len(m.fields) > 0 {
		m.h.d.Forwarding.Changed()
	}
	if len(m.boxes) > 0 {
		m.h.d.Voicemail.RemoveFiles(m.old...)
		for _, id := range m.boxes {
			m.h.d.Voicemail.PublishBoxUpdated(m.r.Context(), id)
		}
	}
}
