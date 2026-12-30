package meetings

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
)

// KeyHeader carries a participant's key on the meeting page's requests.
const KeyHeader = "X-Meeting-Key"

func registerMeet(h *handlers) {
	r := h.d.Router
	r.Get("/api/meet/{link}", h.meetInfo)
	r.Post("/api/meet/{link}/check", h.meetCheck)
	r.Post("/api/meet/{link}/join", h.meetJoin)
	r.Get("/api/meet/{link}/me", h.meetMe)
	r.Post("/api/meet/{link}/token", h.meetToken)
	r.Post("/api/meet/{link}/leave", h.meetLeave)
	r.Get("/api/meet/{link}/participants", h.meetParticipants)
	r.Post("/api/meet/{link}/participants/{pid}/actions", h.meetParticipantAction)
	r.Post("/api/meet/{link}/actions", h.meetAction)
	r.Post("/api/meet/{link}/hand", h.meetHand)
	r.Get("/api/meet/{link}/messages", h.meetMessages)
	r.Post("/api/meet/{link}/messages", h.meetPost)
	r.Post("/api/meet/{link}/dial-out", h.meetDialOut, routeutil.NoCallsAs)
	r.Get("/api/meet/{link}/invitation.ics", h.meetICS)
}

func (h *handlers) meetInfo(w http.ResponseWriter, r *http.Request) {
	var account int64
	name := ""
	if p := authn.From(r); p != nil && p.Impersonator == nil && p.Grants.ActsForSelf() {
		account = p.Account.ID
		name = strings.TrimSpace(p.Account.FirstName + " " + p.Account.LastName)
		if name == "" {
			name = p.Account.Username
		}
	}
	info, err := h.svc.PublicInfo(r.Context(), r.PathValue("link"), account, authn.Grants(r), name)
	if err != nil {
		fail(w, r, "meeting info", err)
		return
	}
	kit.OK(w, r, info)
}

type joinInput struct {
	Name     string `json:"name"`
	Passcode string `json:"passcode"`
}

// Connection is what the meeting page connects to the SFU with.
type Connection struct {
	URL       string     `json:"url"`
	Token     string     `json:"token"`
	Room      string     `json:"room"`
	Identity  string     `json:"identity"`
	ExpiresAt httpx.Time `json:"expires_at"`
}

// Joined answers a join.
type Joined struct {
	Participant *meetings.Participant `json:"participant"`
	Key         string                `json:"key"`
	Connection  *Connection           `json:"connection"`
}

func (h *handlers) connection(r *http.Request, c *meetings.Connection) *Connection {
	if c == nil {
		return nil
	}
	return &Connection{URL: h.sfuURL(r), Token: c.Token, Room: c.Room, Identity: c.Identity, ExpiresAt: c.ExpiresAt}
}

func (h *handlers) meetJoin(w http.ResponseWriter, r *http.Request) {
	var in joinInput
	if !kit.Bind(w, r, &in) {
		return
	}
	req := meetings.JoinRequest{Name: in.Name, Passcode: in.Passcode, IP: kit.ClientIP(r)}
	if p := authn.From(r); p != nil && p.Impersonator == nil && p.Grants.ActsForSelf() {
		req.AccountID, req.Grants = p.Account.ID, authn.Grants(r)
	}
	j, err := h.svc.Join(r.Context(), r.PathValue("link"), req)
	if err != nil {
		fail(w, r, "join meeting", err)
		return
	}
	kit.Created(w, r, Joined{Participant: j.Participant, Key: j.Key, Connection: h.connection(r, j.Connection)})
}

// Check is what the meeting page tests a browser's connection with.
type Check struct {
	Send    *Connection `json:"send"`
	Receive *Connection `json:"receive"`
}

func (h *handlers) meetCheck(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.StartCheck(r.Context(), r.PathValue("link"), kit.ClientIP(r))
	if err != nil {
		fail(w, r, "self test", err)
		return
	}
	kit.Created(w, r, Check{Send: h.connection(r, &c.Send), Receive: h.connection(r, &c.Receive)})
}

// attend reads the participant behind the request's key.
func (h *handlers) attend(w http.ResponseWriter, r *http.Request) (*meetings.Meeting, *meetings.Participant, bool) {
	m, p, err := h.svc.Attend(r.Context(), r.PathValue("link"), r.Header.Get(KeyHeader))
	if err != nil {
		fail(w, r, "", err)
		return nil, nil, false
	}
	return m, p, true
}

// organiser reads the participant behind the key and checks that it runs
// the meeting.
func (h *handlers) organiser(w http.ResponseWriter, r *http.Request) (*meetings.Meeting, *meetings.Participant, bool) {
	m, p, ok := h.attend(w, r)
	if !ok {
		return nil, nil, false
	}
	if !p.Organises() || p.State != meetings.StateAdmitted {
		fail(w, r, "", meetings.ErrNotOrganiser)
		return nil, nil, false
	}
	return m, p, true
}

// State is what the meeting page knows about the meeting while in it.
type State struct {
	Title     string          `json:"title"`
	Kind      string          `json:"kind"`
	Profile   string          `json:"profile"`
	Lobby     bool            `json:"lobby"`
	Locked    bool            `json:"locked"`
	Live      bool            `json:"live"`
	Rights    meetings.Rights `json:"rights"`
	Number    string          `json:"number"`
	URL       string          `json:"url"`
	Recording bool            `json:"recording"`
	// RecordingProblem is why the last recording ended by itself, for who
	// runs the meeting: meetings.RecordingProblem
	RecordingProblem string          `json:"recording_problem"`
	Features         MeetingFeatures `json:"features"`
}

// MeetingFeatures says what the server can do for this meeting.
type MeetingFeatures struct {
	DialOut   bool `json:"dial_out"`
	Recording bool `json:"recording"`
}

// Me answers a participant's own state.
type Me struct {
	Participant *meetings.Participant `json:"participant"`
	Meeting     State                 `json:"meeting"`
}

func (h *handlers) state(r *http.Request, m *meetings.Meeting, p *meetings.Participant) State {
	st := State{Title: m.Title, Kind: m.Kind, Profile: m.Profile, Lobby: m.Lobby, Locked: m.Locked, Live: m.Live(), Rights: m.Rights}
	if p.State == meetings.StateAdmitted {
		st.Number, st.URL = m.Number, h.d.ConsoleURL(h.base(r), "/meet/"+m.Link)
	}
	// Whoever waits in the lobby sees it too, before they are in the meeting
	list, err := meetings.Recordings(r.Context(), h.d.Store, m.RowID())
	if err == nil && len(list) > 0 && (list[0].State == meetings.RecordingStarting || list[0].State == meetings.RecordingRecording) {
		st.Recording = true
	}
	set := h.svc.Settings()
	if p.Organises() && p.State == meetings.StateAdmitted {
		why, err := meetings.RecordingProblem(r.Context(), h.d.Store, m)
		if err != nil {
			logging.Logf("meetings", "WARN: %v", err)
		}
		st.RecordingProblem = why
	}
	if p.Organises() {
		st.Features = MeetingFeatures{DialOut: set.DialIn && mayDialOut(r, p) && h.svc.DialInState(r.Context()) == meetings.DialInOK, Recording: set.Recording}
	}
	return st
}

func (h *handlers) meetMe(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.attend(w, r)
	if !ok {
		return
	}
	if err := h.svc.Me(r.Context(), m, p); err != nil {
		fail(w, r, "meeting state", err)
		return
	}
	kit.OK(w, r, Me{Participant: p, Meeting: h.state(r, m, p)})
}

func (h *handlers) meetToken(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.attend(w, r)
	if !ok {
		return
	}
	c, err := h.svc.Token(r.Context(), m, p)
	if err != nil {
		fail(w, r, "meeting token", err)
		return
	}
	kit.OK(w, r, h.connection(r, c))
}

func (h *handlers) meetLeave(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.attend(w, r)
	if !ok {
		return
	}
	if err := h.svc.Leave(r.Context(), m, p, kit.ClientIP(r)); err != nil {
		fail(w, r, "leave meeting", err)
		return
	}
	kit.OK(w, r, p)
}

func (h *handlers) meetParticipants(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.attend(w, r)
	if !ok {
		return
	}
	if p.State != meetings.StateAdmitted {
		fail(w, r, "", meetings.ErrNotAdmitted)
		return
	}
	list, err := meetings.Participants(r.Context(), h.d.Store, m)
	if err != nil {
		fail(w, r, "list participants", err)
		return
	}
	h.svc.MarkUnheard(list)
	if !p.Organises() {
		// Everybody sees who is in the meeting; only organisers see the
		// lobby and who left.
		in := list[:0]
		for _, q := range list {
			if q.State == meetings.StateAdmitted {
				in = append(in, q)
			}
		}
		list = in
	}
	for _, q := range list {
		if !p.Organises() {
			q.PhoneNumber = ""
		}
	}
	kit.OK(w, r, kit.Page[*meetings.Participant]{Items: list, Total: len(list), Limit: len(list), Offset: 0})
}

func (h *handlers) meetParticipantAction(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.organiser(w, r)
	if !ok {
		return
	}
	pid, ok := routeutil.ID(w, r, "pid", "api_errors.meeting_participant_not_found", "meeting_participant_not_found")
	if !ok {
		return
	}
	var in actionInput
	if !kit.Bind(w, r, &in) {
		return
	}
	q, err := h.svc.ActOnParticipant(r.Context(), m, meetings.ParticipantActor(p, kit.ClientIP(r)), p.RowID(), pid, in.Action)
	if err != nil {
		fail(w, r, "participant action", err)
		return
	}
	kit.OK(w, r, q)
}

func (h *handlers) meetAction(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.organiser(w, r)
	if !ok {
		return
	}
	var in actionInput
	if !kit.Bind(w, r, &in) {
		return
	}
	m, err := h.svc.ActOnMeeting(r.Context(), m, meetings.ParticipantActor(p, kit.ClientIP(r)), p.Name, in.Action)
	if err != nil {
		fail(w, r, "meeting action", err)
		return
	}
	kit.OK(w, r, h.state(r, m, p))
}

type handInput struct {
	Raised bool `json:"raised"`
}

func (h *handlers) meetHand(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.attend(w, r)
	if !ok {
		return
	}
	var in handInput
	if !kit.Bind(w, r, &in) {
		return
	}
	if err := h.svc.RaiseHand(r.Context(), m, p, in.Raised, kit.ClientIP(r)); err != nil {
		fail(w, r, "raise hand", err)
		return
	}
	kit.OK(w, r, p)
}

func (h *handlers) meetMessages(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.attend(w, r)
	if !ok {
		return
	}
	if p.State != meetings.StateAdmitted {
		fail(w, r, "", meetings.ErrNotAdmitted)
		return
	}
	after := int64(0)
	if v := r.URL.Query().Get("after"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.meeting_message_invalid", "meeting_message_invalid")
			return
		}
		after = n
	}
	list, err := h.svc.Chat().List(r.Context(), m, after, 200)
	if err != nil {
		fail(w, r, "list messages", err)
		return
	}
	kit.OK(w, r, kit.Page[meetings.Message]{Items: list, Total: len(list), Limit: 200, Offset: 0})
}

type messageInput struct {
	Body string `json:"body"`
}

func (h *handlers) meetPost(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.attend(w, r)
	if !ok {
		return
	}
	var in messageInput
	if !kit.Bind(w, r, &in) {
		return
	}
	msg, err := h.svc.PostMessage(r.Context(), m, p, in.Body)
	if err != nil {
		fail(w, r, "post message", err)
		return
	}
	kit.Created(w, r, msg)
}

func mayDialOut(r *http.Request, participant *meetings.Participant) bool {
	return participant.Account() != 0 && (authn.From(r) == nil || authn.Grants(r).ActsForSelf())
}

func (h *handlers) meetDialOut(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.organiser(w, r)
	if !ok {
		return
	}
	if !mayDialOut(r, p) {
		fail(w, r, "", meetings.ErrDialOutRefused)
		return
	}
	var in dialInput
	if !kit.Bind(w, r, &in) {
		return
	}
	q, err := h.svc.DialOut(r.Context(), m, meetings.ParticipantActor(p, kit.ClientIP(r)), p.Account(), in.Number)
	if err != nil {
		fail(w, r, "dial out", err)
		return
	}
	kit.Created(w, r, q)
}
