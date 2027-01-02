package calling

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// historyEvent is one thing that happened between a person and somebody
// else, whatever kind it is.
type historyEvent struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	At        httpx.Time `json:"at"`
	Direction string     `json:"direction"`
	// Failed: nobody answered the call, or the fax could not be sent.
	Failed         bool   `json:"failed"`
	Seconds        int64  `json:"seconds"`
	Pages          int    `json:"pages"`
	Text           string `json:"text"`
	Line           string `json:"line"`
	Recorded       bool   `json:"recorded"`
	ConversationID string `json:"conversation_id"`
}

const (
	maxHistoryNumbers = 10
	maxHistoryDepth   = 1000
	maxHistoryText    = 300
)

// history serves GET /api/me/history: what happened between the signed-in
// person and somebody else, by the other side's numbers (number, commas
// between them) or their extension (extension_id), the newest first. It
// needs no permission and shows nothing the person's own lists leave out:
//   - calls of the extensions they have and had, a caller who hid their
//     number not among them; recorded only where they may hear it;
//   - voicemail messages of the boxes they read themselves;
//   - faxes of the boxes they read themselves;
//   - chat messages of the conversations they may read, with a colleague
//     only when they may see that colleague's department.
//
// An admin who is signed in as the person gets neither the voicemail nor the
// chat messages.
//
// A colleague outside the person's directory is nobody here: their
// extension finds nothing of any kind.
func (h *handlers) history(w http.ResponseWriter, r *http.Request) {
	if routeutil.RefuseTokenNotForSelf(w, r) {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 20, 100)
	if !ok {
		return
	}
	with, colleague, ok := h.historyWith(w, r)
	if !ok {
		return
	}
	if with.None() {
		kit.OK(w, r, page([]historyEvent{}, 0, limit, offset))
		return
	}
	// Every kind is read as deep as the page reaches, then they are sorted into one list
	depth := min(offset+limit, maxHistoryDepth)
	var events []historyEvent
	total := 0
	kinds := []func(*http.Request, calling.With, calling.Extension, int) ([]historyEvent, int, error){h.callsWith, h.faxesWith}
	if authn.From(r).Impersonator == nil {
		kinds = append(kinds, h.voicemailWith, h.chatWith)
	}
	for _, read := range kinds {
		list, n, err := read(r, with, colleague, depth)
		if err != nil {
			routeutil.Internal(w, r, "history", err)
			return
		}
		events, total = append(events, list...), total+n
	}
	slices.SortStableFunc(events, func(a, b historyEvent) int {
		return cmp.Or(b.At.Time.Compare(a.At.Time), cmp.Compare(a.Kind, b.Kind), cmp.Compare(b.ID, a.ID))
	})
	events = events[:min(len(events), maxHistoryDepth)]
	events = events[min(offset, len(events)):]
	// No page reaches past the depth, so the total ends there too
	kit.OK(w, r, page(slices.Clip(append([]historyEvent{}, events[:min(limit, len(events))]...)), min(total, maxHistoryDepth), limit, offset))
}

// historyWith reads who the history is with. A colleague outside the
// person's directory counts as nobody: with is empty then, when no number
// is asked for.
func (h *handlers) historyWith(w http.ResponseWriter, r *http.Request) (with calling.With, colleague calling.Extension, ok bool) {
	ctx, q := r.Context(), r.URL.Query()
	if s := q.Get("number"); s != "" {
		numbers := strings.Split(s, ",")
		if len(numbers) > maxHistoryNumbers {
			routeutil.BadFilter(w, r, "number")
			return with, colleague, false
		}
		plan, err := calling.Plan(ctx, h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "plan", err)
			return with, colleague, false
		}
		emergency, err := calling.GetEmergency(ctx, h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "plan", err)
			return with, colleague, false
		}
		for _, n := range numbers {
			n = strings.TrimSpace(n)
			if n == "" || len(n) > 40 {
				routeutil.BadFilter(w, r, "number")
				return with, colleague, false
			}
			with.Numbers = append(with.Numbers, n)
			// The records keep an outside number in E.164
			if e164, err := plan.Dialled(n, emergency.AreaCode); err == nil && e164 != n {
				with.Numbers = append(with.Numbers, e164)
			}
		}
	}
	if s := q.Get("extension_id"); s != "" {
		id, valid := routeutil.ParseID(s)
		if !valid {
			routeutil.BadFilter(w, r, "extension_id")
			return with, colleague, false
		}
		x, found, err := h.visibleColleague(r, id)
		if err != nil {
			routeutil.Internal(w, r, "extension", err)
			return with, colleague, false
		}
		if found {
			with.ExtensionID, colleague = id, x
		}
	}
	if q.Get("number") == "" && q.Get("extension_id") == "" {
		routeutil.BadFilter(w, r, "number")
		return with, colleague, false
	}
	return with, colleague, true
}

func (h *handlers) callsWith(r *http.Request, with calling.With, _ calling.Extension, depth int) ([]historyEvent, int, error) {
	own, err := routeutil.OwnCalls(r, h.d.Store)
	if err != nil || own.None() {
		return nil, 0, err
	}
	calls, total, err := calling.ListCalls(r.Context(), h.d.Store, access.Scope{}, calling.CallFilter{Own: own, OnlyOwn: true, With: with}, depth, 0)
	if err != nil {
		return nil, 0, err
	}
	acc, err := h.callNameAccess(r)
	if err != nil {
		return nil, 0, err
	}
	if err := calling.ResolveCallListMeta(r.Context(), h.d.Store, calls, acc); err != nil {
		return nil, 0, err
	}
	out := make([]historyEvent, 0, len(calls))
	for _, c := range calls {
		e := historyEvent{ID: c.ID, Kind: "call", At: c.StartedAt, Direction: "in", Failed: c.AnsweredAt == nil || c.MissedAsFax,
			Seconds: int64(c.TalkMS) / 1000, Recorded: c.HasRecording}
		if c.FromExtensionID != "" && c.FromExtensionID == c.OwnExtensionID {
			e.Direction = "out"
		} else if c.ToExtensionID == "" {
			e.Line = c.ToName
		}
		out = append(out, e)
	}
	return out, total, nil
}

func (h *handlers) voicemailWith(r *http.Request, with calling.With, _ calling.Extension, depth int) ([]historyEvent, int, error) {
	list, total, err := voicemail.MessagesWith(r.Context(), h.d.Store, authn.From(r).Account.ID, with, depth)
	out := make([]historyEvent, 0, len(list))
	for _, m := range list {
		out = append(out, historyEvent{ID: idText(m.ID), Kind: "voicemail", At: m.ReceivedAt, Direction: "in",
			Seconds: int64(m.DurationMS) / 1000, Text: short(m.Transcript)})
	}
	return out, total, err
}

func (h *handlers) faxesWith(r *http.Request, with calling.With, _ calling.Extension, depth int) ([]historyEvent, int, error) {
	if len(with.Numbers) == 0 {
		return nil, 0, nil
	}
	list, total, err := fax.ListFaxes(r.Context(), h.d.Store, fax.FaxFilter{AccountID: authn.From(r).Account.ID, RemoteNumbers: with.Numbers}, depth, 0)
	out := make([]historyEvent, 0, len(list))
	for _, f := range list {
		out = append(out, historyEvent{ID: idText(f.ID), Kind: "fax", At: f.CreatedAt, Direction: f.Direction,
			Failed: f.Status == fax.StatusFailed || f.Status == fax.StatusCancelled, Pages: f.Pages})
	}
	return out, total, err
}

func (h *handlers) chatWith(r *http.Request, with calling.With, colleague calling.Extension, depth int) ([]historyEvent, int, error) {
	v, err := chat.ViewerOf(r.Context(), h.d.Store, authn.From(r).Account.ID, authn.Grants(r))
	if err != nil {
		return nil, 0, err
	}
	var account int64
	if colleague.AccountID != nil {
		account = *colleague.AccountID
	}
	if account == v.AccountID {
		account = 0
	}
	list, total, err := h.chats.MessagesWith(r.Context(), v, account, with.Numbers, depth)
	out := make([]historyEvent, 0, len(list))
	for _, m := range list {
		direction := "in"
		if m.Mine {
			direction = "out"
		}
		out = append(out, historyEvent{ID: m.ID, Kind: "message", At: httpx.Time{Time: m.At}, Direction: direction,
			Text: short(m.Body), ConversationID: m.ConversationID})
	}
	return out, total, err
}

// short is the start of a text on one line, as a list shows it.
func short(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= maxHistoryText {
		return s
	}
	return string([]rune(s)[:maxHistoryText-1]) + "…"
}

// visibleColleague is the extension when the person may see its department
// in directories, as the team list and the chat's people do.
func (h *handlers) visibleColleague(r *http.Request, id int64) (calling.Extension, bool, error) {
	v, err := chat.ViewerOf(r.Context(), h.d.Store, authn.From(r).Account.ID, authn.Grants(r))
	if err != nil {
		return calling.Extension{}, false, err
	}
	x, err := calling.GetExtension(r.Context(), h.d.Store, id)
	if errors.Is(err, calling.ErrExtensionNotFound) {
		return x, false, nil
	}
	return x, err == nil && v.Reach().Contains(x.DepartmentID), err
}
