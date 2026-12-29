// Package chat holds the routes of the team chat, the conversations with
// contacts through message channels, and SMS (docs/chat.md). The rules of
// who reads and writes what are package chat's; the routes read the
// request, ask the service and answer.
//
// Team chat needs no permission: every signed-in account chats with the
// people of its departments. A scoped API token reaches its person's chats
// only when it names chat.view or chat.edit. chat.view lets an account take the
// conversations of contacts of its departments, chat.edit lets it
// supervise them and change the chat's settings, SMS numbers and quick
// replies there; the settings for the whole server need chat.edit from a
// system role and, from a browser, a step-up. The malware scanner's address
// needs server.config too.
package chat

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/chat/sms"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
	"github.com/neodeskapp/neopbx/neopbx-server/notifications"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// The chat's files are files next to their rows, so every backup holds
// them.
func init() {
	backup.Register(backup.Item{
		Name: "chat_files", Group: "chat", Dir: true, KeepNewer: true,
		Path: func(cfg *config.Config) string {
			if cfg.MediaDir == "" {
				return ""
			}
			return filepath.Join(cfg.MediaDir, chat.FilesFolder)
		},
	})
}

type handlers struct {
	d       *kit.Deps
	a       *authn.Service
	s       *chat.Service
	sms     *sms.Service
	note    *notifier
	backups *backup.Service
}

// Chat is what the console keeps of the group: the service, and where it
// learns who has a tab open.
type Chat struct {
	Service *chat.Service
	note    *notifier
}

// SetOnline tells the chat's notifications who has a tab open (the
// console's events socket). Call it before the server serves.
func (c *Chat) SetOnline(online func(accountID int64) bool) {
	if c != nil {
		c.note.online = online
	}
}

// Register adds the group's routes and the chat's jobs. It answers nil
// without a store.
func Register(d *kit.Deps, a *authn.Service, sends *notifications.Notifier) *Chat {
	if d.Store == nil || a == nil {
		return nil
	}
	smsSvc := sms.New(sms.Options{DB: d.Store, Sealer: a.Sealer()})
	reg := channel.NewRegistry()
	reg.Add(sms.Channel{S: smsSvc})
	dir := ""
	if d.Config != nil && d.Config.MediaDir != "" {
		dir = filepath.Join(d.Config.MediaDir, chat.FilesFolder)
	}
	note := &notifier{sends: sends}
	o := chat.Options{DB: d.Store, Bus: d.Bus, FilesDir: dir, Channels: reg, Notifier: note, Now: a.Now}
	// The archive goes to a backup target, whose settings and sealed
	// secrets the backup part keeps, encrypted with the backup schedule's
	// passphrase like the backups.
	backups := backup.NewService(backup.Options{Env: backup.Env{Config: d.Config, Store: d.Store, Version: d.Version}, Sealer: a.Sealer()})
	o.Archive = &chat.Archive{Target: archiveTarget(backups), Passphrase: backups.SchedulePassphrase,
		ServerID: func(ctx context.Context) (string, error) { return bridges.ServerID(ctx, d.Store) }}
	if d.Config != nil {
		o.Archive.TempDir, o.Archive.DataDir = d.Config.DataDir, d.Config.DataDir
		o.OwnSockets = []string{d.Config.AsteriskControl, d.Config.SIPFirewallSocket}
	}
	// SMS numbers follow the office hours the calls follow, from the same
	// cache, which every change of a schedule refreshes.
	if d.Calling != nil {
		o.Hours = d.Calling.Schedules().HoursState
		o.OpenBetween = d.Calling.Schedules().OpenBetween
	}
	// A queue offers its chats by its strategy, skipping agents the call
	// side has on a call or in wrap-up.
	if d.Queues != nil && d.Queues.Manager != nil {
		o.Queues = d.Queues.Manager
	}
	s := chat.New(o)
	h := &handlers{d: d, a: a, s: s, sms: smsSvc, backups: backups}

	auth := d.RequireAuth
	supervisor := d.RequirePermission(chat.PermSupervisor)
	// The conversations are the person's own: closed while an admin is signed in as them.
	theirs := a.NotSignedInAs
	r := d.Router
	r.Get("/api/chat/conversations", h.list, auth, theirs)
	r.Post("/api/chat/conversations", h.create, auth, theirs, ownChats)
	r.Get("/api/chat/conversations/{id}", h.get, auth, theirs)
	r.Patch("/api/chat/conversations/{id}", h.update, auth, theirs)
	r.Delete("/api/chat/conversations/{id}", h.remove, auth, theirs)
	r.Get("/api/chat/conversations/{id}/members", h.members, auth, theirs)
	r.Post("/api/chat/conversations/{id}/members", h.addMember, auth, theirs)
	r.Patch("/api/chat/conversations/{id}/members/{account_id}", h.setMemberRole, auth, theirs)
	r.Delete("/api/chat/conversations/{id}/members/{account_id}", h.removeMember, auth, theirs)
	r.Get("/api/chat/conversations/{id}/messages", h.messages, auth, theirs)
	r.Post("/api/chat/conversations/{id}/messages", h.send, auth, theirs)
	r.Post("/api/chat/conversations/{id}/read", h.read, auth, theirs)
	r.Post("/api/chat/conversations/{id}/typing", h.typing, auth, theirs)
	r.Post("/api/chat/conversations/{id}/take", h.take, auth, theirs)
	r.Post("/api/chat/conversations/{id}/decline", h.decline, auth, theirs)
	r.Post("/api/chat/conversations/{id}/transfer", h.transfer, auth, theirs)
	r.Post("/api/chat/conversations/{id}/close", h.close, auth, theirs)
	r.Post("/api/chat/conversations/{id}/reopen", h.reopen, auth, theirs)
	r.Get("/api/chat/conversations/{id}/export", h.export, auth, theirs)
	r.Patch("/api/chat/messages/{id}", h.edit, auth, theirs)
	r.Delete("/api/chat/messages/{id}", h.deleteMessage, auth, theirs)
	r.Post("/api/chat/files", h.upload, auth, theirs, ownChats, kit.Upload(chat.MaxFileBytesLimit+64<<10))
	r.Get("/api/chat/files/{id}", h.file, auth, theirs)
	r.Get("/api/chat/search", h.search, auth, theirs)
	r.Get("/api/chat/people", h.people, auth, theirs, ownChats)
	r.Get("/api/chat/unread", h.unread, auth, theirs)
	r.Get("/api/chat/preferences", h.preferences, auth, ownChats)
	r.Patch("/api/chat/preferences", h.setPreferences, auth, ownChats)
	r.Get("/api/chat/quick-replies", h.quickReplies, auth)
	r.Post("/api/chat/quick-replies", h.createQuickReply, supervisor)
	r.Patch("/api/chat/quick-replies/{id}", h.updateQuickReply, supervisor)
	r.Delete("/api/chat/quick-replies/{id}", h.deleteQuickReply, supervisor)
	r.Get("/api/chat/contacts", h.contacts, supervisor, theirs)
	r.Patch("/api/chat/contacts/{id}", h.updateContact, supervisor, theirs)
	r.Get("/api/chat/settings", h.settings, supervisor)
	r.Patch("/api/chat/settings", h.saveSettings, supervisor, a.StepUpForSessions)
	r.Get("/api/chat/sms", h.smsSettings, supervisor)
	r.Patch("/api/chat/sms", h.saveSMSSettings, supervisor, a.StepUpForSessions)
	r.Get("/api/chat/sms/numbers", h.smsNumbers, auth)
	r.Post("/api/chat/sms/numbers", h.createSMSNumber, supervisor)
	r.Patch("/api/chat/sms/numbers/{id}", h.updateSMSNumber, supervisor)
	r.Delete("/api/chat/sms/numbers/{id}", h.deleteSMSNumber, supervisor)
	r.Post("/api/chat/sms/webhook/{token}", h.webhook, kit.MachineCall)

	if d.Housekeeping != nil {
		d.Housekeeping.Add(s.RetentionRule())
		d.Housekeeping.Add(housekeeping.Rule{Name: "chat webhook nonces", Table: "chat_webhook_nonces", Column: "seen_at", Key: "nonce",
			Keep: func(context.Context) time.Duration { return 10 * time.Minute }})
	}
	if d.Jobs != nil {
		d.Jobs.Add("chat outbox", func(ctx context.Context) { s.RunOutbox(ctx, 30*time.Second) })
		d.Jobs.Add("chat upkeep", func(ctx context.Context) { s.RunUpkeep(ctx, &digestMailer{d: d}) })
		d.Jobs.Add("chat malware check", s.RunScanCheck)
		d.Jobs.Add("chat archive", s.RunArchiveJob)
	}
	return &Chat{Service: s, note: note}
}

// ownChats is a guard for the routes that act as the person in the chat and
// have no conversation to check: a scoped API token needs a permission of
// the chat for them (chat.OwnChats).
func ownChats(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !chat.OwnChats(authn.Grants(r)) {
			routeutil.Forbidden(w, r, chat.PermAgent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// notifier is the chat's chat.Notifier: online by the console's events
// socket, pushes through the web caller's push service.
type notifier struct {
	sends  *notifications.Notifier
	online func(accountID int64) bool
}

func (n *notifier) Online(account int64) bool { return n.online != nil && n.online(account) }

func (n *notifier) Push(_ context.Context, browser, mobile []int64, conversationID string, at time.Time) {
	if n.sends != nil {
		n.sends.Chat(browser, mobile, conversationID, at)
	}
}

func (h *handlers) viewer(w http.ResponseWriter, r *http.Request) (chat.Viewer, bool) {
	p := authn.From(r)
	if p == nil {
		routeutil.Fail(w, r, http.StatusUnauthorized, "api_errors.sign_in_required", "sign_in_required")
		return chat.Viewer{}, false
	}
	v, err := chat.ViewerOf(r.Context(), h.d.Store, p.Account.ID, authn.Grants(r))
	if err != nil {
		routeutil.Internal(w, r, "viewer", err)
		return v, false
	}
	return v, true
}

func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := chat.AsProblem(err); ok {
		if p == chat.ErrForbidden {
			routeutil.Forbidden(w, r, "")
			return
		}
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func (h *handlers) id(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return routeutil.ID(w, r, "id", "api_errors.chat_conversation_not_found", "chat_conversation_not_found")
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	q := r.URL.Query()
	show := q.Get("show")
	if !chat.ValidShow(show) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.chat_show_invalid", "chat_show_invalid")
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	blocked, ok := widget.ParseBlocked(q.Get("blocked"))
	if !ok {
		routeutil.BadFilter(w, r, "blocked")
		return
	}
	f := chat.Filter{Show: show, Search: q.Get("search"), SetHidden: blocked == widget.BlockedHidden, SetOnly: blocked == widget.BlockedOnly}
	if show == "closed" {
		missed, err := widget.ReadBlockedMissed(r.Context(), h.d.Store, h.s.Now())
		if err != nil {
			fail(w, r, "list", err)
			return
		}
		f.Set = missed.Conversations
	}
	items, total, missed, err := h.s.ListSet(r.Context(), v, f, limit, offset)
	if err != nil {
		fail(w, r, "list", err)
		return
	}
	kit.OK(w, r, routeutil.BlockedPage[chat.Conversation]{Items: items, Total: total, Limit: limit, Offset: offset, BlockedMissed: missed})
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in chat.CreateInput
	if !kit.Bind(w, r, &in) {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	c, created, err := h.s.Create(r.Context(), v, authn.Actor(r), in)
	if err != nil {
		fail(w, r, "create", err)
		return
	}
	if created {
		kit.Created(w, r, c)
		return
	}
	kit.OK(w, r, c)
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	c, err := h.s.Get(r.Context(), v, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.OK(w, r, c)
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	var in chat.UpdateInput
	if !kit.Bind(w, r, &in) {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	c, err := h.s.Update(r.Context(), v, authn.Actor(r), id, in)
	if err != nil {
		fail(w, r, "update", err)
		return
	}
	kit.OK(w, r, c)
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	if err := h.s.Delete(r.Context(), v, authn.Actor(r), id); err != nil {
		fail(w, r, "delete", err)
		return
	}
	kit.OK(w, r, map[string]any{"deleted": true})
}

func (h *handlers) members(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	list, err := h.s.Members(r.Context(), v, id)
	if err != nil {
		fail(w, r, "members", err)
		return
	}
	kit.OK(w, r, kit.Page[chat.Member]{Items: list, Total: len(list), Limit: len(list), Offset: 0})
}

type memberInput struct {
	AccountID string `json:"account_id"`
}

func (h *handlers) addMember(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	var in memberInput
	if !kit.Bind(w, r, &in) {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	list, err := h.s.AddMember(r.Context(), v, authn.Actor(r), id, in.AccountID)
	if err != nil {
		fail(w, r, "add member", err)
		return
	}
	kit.OK(w, r, kit.Page[chat.Member]{Items: list, Total: len(list), Limit: len(list), Offset: 0})
}

type roleInput struct {
	Role string `json:"role"`
}

func (h *handlers) setMemberRole(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	var in roleInput
	if !kit.Bind(w, r, &in) {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	list, err := h.s.SetMemberRole(r.Context(), v, authn.Actor(r), id, r.PathValue("account_id"), in.Role)
	if err != nil {
		fail(w, r, "member role", err)
		return
	}
	kit.OK(w, r, kit.Page[chat.Member]{Items: list, Total: len(list), Limit: len(list), Offset: 0})
}

func (h *handlers) removeMember(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	if err := h.s.RemoveMember(r.Context(), v, authn.Actor(r), id, r.PathValue("account_id")); err != nil {
		fail(w, r, "remove member", err)
		return
	}
	kit.OK(w, r, map[string]any{"removed": true})
}

// messagePage is a page of messages: oldest first, offset counted from
// the newest message.
type messagePage struct {
	Items   []chat.Message `json:"items"`
	Total   int            `json:"total"`
	Limit   int            `json:"limit"`
	Offset  int            `json:"offset"`
	HasMore bool           `json:"has_more"`
}

// messages serves GET /api/chat/conversations/{id}/messages. Any signed-in
// reader of the conversation (direct/group/department members, or external
// conversation candidates, assignee and chat.edit supervisors) may call it;
// non-readers receive 404. Accepts limit, offset, before_id (older messages
// before a cursor) or after_id (newer messages after a cursor).
func (h *handlers) messages(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	var before, after int64
	if s := r.URL.Query().Get("before_id"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n <= 0 {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.chat_message_not_found", "chat_message_not_found")
			return
		}
		before = n
	}
	if s := r.URL.Query().Get("after_id"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.chat_message_not_found", "chat_message_not_found")
			return
		}
		after = n
	}
	if before > 0 && after > 0 {
		routeutil.BadFilter(w, r, "before_id")
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	p, err := h.s.MessagesPage(r.Context(), v, id, before, after, limit, offset)
	if err != nil {
		fail(w, r, "messages", err)
		return
	}
	kit.OK(w, r, messagePage{Items: p.Items, Total: p.Total, Limit: limit, Offset: offset, HasMore: p.HasMore})
}

// send serves POST /api/chat/conversations/{id}/messages. Any signed-in
// account with write access to the conversation may call it; non-readers
// receive 404. A non-empty client_id is deduplicated per conversation and
// author so retries return the existing message.
func (h *handlers) send(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	var in chat.SendInput
	if !kit.Bind(w, r, &in) {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	m, err := h.s.Send(r.Context(), v, authn.Actor(r), id, in)
	if err != nil {
		fail(w, r, "send", err)
		return
	}
	kit.Created(w, r, m)
}

type readInput struct {
	LastReadID string `json:"last_read_id"`
}

func (h *handlers) read(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	var in readInput
	if !kit.BindOptional(w, r, &in) {
		return
	}
	var last int64
	if in.LastReadID != "" {
		n, err := strconv.ParseInt(in.LastReadID, 10, 64)
		if err != nil || n < 0 {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.chat_message_not_found", "chat_message_not_found")
			return
		}
		last = n
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	mark, err := h.s.MarkRead(r.Context(), v, id, last)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.OK(w, r, map[string]any{"last_read_id": mark})
}

func (h *handlers) typing(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	if err := h.s.Typing(r.Context(), v, id); err != nil {
		fail(w, r, "typing", err)
		return
	}
	kit.OK(w, r, map[string]any{"sent": true})
}

func (h *handlers) take(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	c, err := h.s.Take(r.Context(), v, authn.Actor(r), id)
	if err != nil {
		fail(w, r, "take", err)
		return
	}
	kit.OK(w, r, c)
}

func (h *handlers) decline(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	c, err := h.s.Decline(r.Context(), v, authn.Actor(r), id)
	if err != nil {
		fail(w, r, "decline", err)
		return
	}
	kit.OK(w, r, c)
}

func (h *handlers) transfer(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	var in chat.TransferInput
	if !kit.Bind(w, r, &in) {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	c, err := h.s.Transfer(r.Context(), v, authn.Actor(r), id, in)
	if err != nil {
		fail(w, r, "transfer", err)
		return
	}
	kit.OK(w, r, c)
}

type closeInput struct {
	TranscriptTo string `json:"transcript_to"`
}

type closeAnswer struct {
	chat.Conversation
	TranscriptQueued bool `json:"transcript_queued"`
}

func (h *handlers) close(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	var in closeInput
	if !kit.BindOptional(w, r, &in) {
		return
	}
	to := strings.TrimSpace(in.TranscriptTo)
	if to != "" && !validAddress(to) {
		fail(w, r, "", chat.ErrMailAddressInvalid)
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	if to != "" {
		if h.d.Mail == nil {
			fail(w, r, "", chat.ErrMailOff)
			return
		}
		if _, ready, err := h.d.Mail.Ready(r.Context(), h.d.Store); err != nil || !ready {
			fail(w, r, "", chat.ErrMailOff)
			return
		}
	}
	c, err := h.s.Close(r.Context(), v, authn.Actor(r), id)
	if err != nil {
		fail(w, r, "close", err)
		return
	}
	ans := closeAnswer{Conversation: c}
	if to != "" {
		if err := h.mailTranscript(r, v, id, to); err != nil {
			routeutil.Internal(w, r, "transcript", err)
			return
		}
		ans.TranscriptQueued = true
	}
	kit.OK(w, r, ans)
}

func (h *handlers) reopen(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	c, err := h.s.Reopen(r.Context(), v, authn.Actor(r), id)
	if err != nil {
		fail(w, r, "reopen", err)
		return
	}
	kit.OK(w, r, c)
}

// labels are the words of a text transcript in the request's language.
func (h *handlers) labels(r *http.Request) chat.TextLabels {
	return chat.TextLabels{
		Deleted: kit.T(r, "server.chat.transcript.deleted", nil),
		Edited:  kit.T(r, "server.chat.transcript.edited", nil),
		File:    kit.T(r, "server.chat.transcript.file", nil),
		System: func(l chat.SystemLine) string {
			vars := kit.Vars{}
			for k, v := range l.Vars {
				vars[k] = v
			}
			return kit.T(r, "chat.system."+l.Code, vars)
		},
	}
}

func (h *handlers) export(w http.ResponseWriter, r *http.Request) {
	id, ok := h.id(w, r)
	if !ok {
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = chat.FormatText
	}
	if format != chat.FormatText && format != chat.FormatJSON {
		fail(w, r, "", chat.ErrExportFormatInvalid)
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	t, err := h.s.Transcript(r.Context(), v, id)
	if err != nil {
		fail(w, r, "export", err)
		return
	}
	var body []byte
	ctype, ext := "text/plain; charset=utf-8", "txt"
	if format == chat.FormatJSON {
		if body, err = t.JSON(); err != nil {
			routeutil.Internal(w, r, "export", err)
			return
		}
		ctype, ext = "application/json", "json"
	} else {
		body = []byte(t.Text(h.labels(r)))
	}
	if err := h.s.AuditExport(r.Context(), authn.Actor(r), t.Conversation, "exported", format, ""); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, exportfile.Name("chat-"+t.Conversation.ID, ext, time.Now())))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

func (h *handlers) edit(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.chat_message_not_found", "chat_message_not_found")
	if !ok {
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	m, err := h.s.Edit(r.Context(), v, authn.Actor(r), id, in.Body)
	if err != nil {
		fail(w, r, "edit", err)
		return
	}
	kit.OK(w, r, m)
}

func (h *handlers) deleteMessage(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.chat_message_not_found", "chat_message_not_found")
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	m, err := h.s.DeleteMessage(r.Context(), v, authn.Actor(r), id)
	if err != nil {
		fail(w, r, "delete message", err)
		return
	}
	kit.OK(w, r, m)
}

func (h *handlers) upload(w http.ResponseWriter, r *http.Request) {
	// Who sends it and the server's file limit come first, so a file over
	// the limit is refused without reading it into memory (#557).
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	st, err := chat.ReadSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	// The form around the file takes a few hundred bytes.
	if r.ContentLength > st.MaxFileBytes+64<<10 {
		fail(w, r, "", chat.ErrFileTooLarge)
		return
	}
	// A large file may take longer than the pipeline's 30 seconds.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(10 * time.Minute))
	mr, err := r.MultipartReader()
	if err != nil {
		fail(w, r, "", chat.ErrUploadMissing)
		return
	}
	for {
		part, err := mr.NextPart()
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				fail(w, r, "", chat.ErrFileTooLarge)
			} else {
				fail(w, r, "", chat.ErrUploadMissing)
			}
			return
		}
		if part.FormName() != "file" {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(part, st.MaxFileBytes+1))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				fail(w, r, "", chat.ErrFileTooLarge)
				return
			}
			fail(w, r, "", chat.ErrUploadMissing)
			return
		}
		if int64(len(data)) > st.MaxFileBytes {
			fail(w, r, "", chat.ErrFileTooLarge)
			return
		}
		f, err := h.s.Upload(r.Context(), v, authn.Actor(r), part.FileName(), data)
		if err != nil {
			fail(w, r, "upload", err)
			return
		}
		kit.Created(w, r, f)
		return
	}
}

func (h *handlers) file(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.chat_file_not_found", "chat_file_not_found")
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	f, err := h.s.ReadFile(r.Context(), v, id)
	if err != nil {
		fail(w, r, "file", err)
		return
	}
	disposition := "attachment"
	if chat.IsImage(f.MediaType) {
		disposition = "inline"
	}
	w.Header().Set("Content-Type", f.MediaType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": f.Name}))
	w.Header().Set("Content-Length", strconv.Itoa(len(f.Data)))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(f.Data)
}

func (h *handlers) search(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 20, 100)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	items, total, err := h.s.Search(r.Context(), v, r.URL.Query().Get("q"), limit, offset)
	if err != nil {
		fail(w, r, "search", err)
		return
	}
	kit.OK(w, r, kit.Page[chat.SearchResult]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) people(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	items, total, err := h.s.People(r.Context(), v, r.URL.Query().Get("search"), limit, offset)
	if err != nil {
		fail(w, r, "people", err)
		return
	}
	kit.OK(w, r, kit.Page[chat.PersonResult]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) unread(w http.ResponseWriter, r *http.Request) {
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	u, err := h.s.UnreadOf(r.Context(), v)
	if err != nil {
		fail(w, r, "unread", err)
		return
	}
	kit.OK(w, r, u)
}

func (h *handlers) preferences(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	prefs, err := h.s.PreferencesOf(r.Context(), p.Account.ID)
	if err != nil {
		routeutil.Internal(w, r, "preferences", err)
		return
	}
	kit.OK(w, r, prefs)
}

func (h *handlers) setPreferences(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DigestMail *bool `json:"digest_mail"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	p := authn.From(r)
	if in.DigestMail == nil {
		prefs, err := h.s.PreferencesOf(r.Context(), p.Account.ID)
		if err != nil {
			routeutil.Internal(w, r, "preferences", err)
			return
		}
		kit.OK(w, r, prefs)
		return
	}
	prefs, err := h.s.SetPreferences(r.Context(), authn.Actor(r), p.Account.ID, *in.DigestMail)
	if err != nil {
		routeutil.Internal(w, r, "preferences", err)
		return
	}
	kit.OK(w, r, prefs)
}

func (h *handlers) quickReplies(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 500)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	items, total, err := h.s.QuickReplies(r.Context(), v, chat.QuickReplyFilter{Category: q.Get("category"), Language: q.Get("language"),
		Search: q.Get("search")}, limit, offset)
	if err != nil {
		fail(w, r, "quick replies", err)
		return
	}
	kit.OK(w, r, kit.Page[chat.QuickReply]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) createQuickReply(w http.ResponseWriter, r *http.Request) {
	var in chat.QuickReplyInput
	if !kit.Bind(w, r, &in) {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	q, err := h.s.CreateQuickReply(r.Context(), v, authn.Actor(r), in)
	if err != nil {
		fail(w, r, "quick reply", err)
		return
	}
	kit.Created(w, r, q)
}

func (h *handlers) updateQuickReply(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.chat_quick_reply_not_found", "chat_quick_reply_not_found")
	if !ok {
		return
	}
	var in chat.QuickReplyInput
	if !kit.Bind(w, r, &in) {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	q, err := h.s.UpdateQuickReply(r.Context(), v, authn.Actor(r), id, in)
	if err != nil {
		fail(w, r, "quick reply", err)
		return
	}
	kit.OK(w, r, q)
}

func (h *handlers) deleteQuickReply(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.chat_quick_reply_not_found", "chat_quick_reply_not_found")
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	if err := h.s.DeleteQuickReply(r.Context(), v, authn.Actor(r), id); err != nil {
		fail(w, r, "quick reply", err)
		return
	}
	kit.OK(w, r, map[string]any{"deleted": true})
}

func (h *handlers) contacts(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	optedOut := q.Get("opted_out") == "true" || q.Get("opted_out") == "1"
	items, total, err := h.s.Contacts(r.Context(), v, q.Get("search"), optedOut, limit, offset)
	if err != nil {
		fail(w, r, "contacts", err)
		return
	}
	kit.OK(w, r, kit.Page[chat.Contact]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) updateContact(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.chat_contact_not_found", "chat_contact_not_found")
	if !ok {
		return
	}
	var in chat.ContactInput
	if !kit.Bind(w, r, &in) {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	c, err := h.s.UpdateContact(r.Context(), v, authn.Actor(r), id, in)
	if err != nil {
		fail(w, r, "contact", err)
		return
	}
	kit.OK(w, r, c)
}

// settingsAnswer is the chat's settings with what the page needs around
// them.
type settingsAnswer struct {
	chat.Settings
	// CanEdit: the settings are the server's, so only a system role with
	// chat.edit changes them.
	CanEdit bool `json:"can_edit"`
	// FileTypes are the file extensions the chat takes.
	FileTypes []string `json:"file_types"`
	// CanEditArchive: the archive's target and whether it takes the team
	// chats also need backup.view from a system role, which shows the
	// targets (ArchiveTargets, empty without it).
	CanEditArchive bool            `json:"can_edit_archive"`
	ArchiveTargets []archiveOption `json:"archive_targets"`
	Archive        archiveAnswer   `json:"archive"`
}

// archiveOption is a backup target the archive can go to.
type archiveOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// archiveAnswer is how far the archive got, and whether its files are
// encrypted: they are when the backup schedule has a passphrase, as the
// backups are.
type archiveAnswer struct {
	chat.ArchiveStatus
	Encrypted bool `json:"encrypted"`
	// StaysEncrypted: the archive was saved, or last written, with a
	// passphrase, so without one it stops until a save with
	// archive_without_encryption.
	StaysEncrypted bool `json:"stays_encrypted"`
	// NotArchivedDays are the days after the mark up to yesterday with
	// messages the archive takes (chat.Service.NotArchivedDays), which
	// switching it off leaves to retention.
	NotArchivedDays int `json:"not_archived_days"`
}

// archiveFailed is the last error for a reader without backup.view from
// a system role: the error itself may name the target's path, host or
// bucket, which only backup.view shows.
const archiveFailed = "The last archive run failed."

// mayEditArchive: the archive sends conversations to a backup target, so
// besides the chat's settings it needs backup.view, which sees the targets.
func mayEditArchive(r *http.Request) bool {
	g := authn.Grants(r)
	return g.HasSystem(chat.PermSupervisor) && g.HasSystem("backup.view")
}

func (h *handlers) settingsOf(r *http.Request) (settingsAnswer, error) {
	ctx := r.Context()
	st, err := chat.ReadSettings(ctx, h.d.Store)
	if err != nil {
		return settingsAnswer{}, err
	}
	ans := settingsAnswer{Settings: st, CanEdit: authn.Grants(r).HasSystem(chat.PermSupervisor), FileTypes: chat.AllowedExtensions(),
		CanEditArchive: mayEditArchive(r), ArchiveTargets: []archiveOption{}}
	if ans.Archive.ArchiveStatus, err = chat.ReadArchiveStatus(ctx, h.d.Store); err != nil {
		return ans, err
	}
	if ans.Archive.Encrypted, err = h.backups.SchedulePassphraseSet(ctx); err != nil {
		return ans, err
	}
	ans.Archive.StaysEncrypted = st.ArchiveTargetID != "" && ans.Archive.SavedEncrypted
	if ans.Archive.NotArchivedDays, err = h.s.NotArchivedDays(ctx); err != nil {
		return ans, err
	}
	if !authn.Grants(r).HasSystem("backup.view") {
		if ans.Archive.Failed {
			ans.Archive.LastError = archiveFailed
		}
	} else {
		targets, err := h.backups.Targets(ctx)
		if err != nil {
			return ans, err
		}
		for _, t := range targets {
			ans.ArchiveTargets = append(ans.ArchiveTargets, archiveOption{ID: routeutil.IDText(t.ID), Name: t.Name})
		}
	}
	return ans, nil
}

// archiveTarget reads the archive's target for the chat archive: one that
// is off or whose secrets do not open is an error, as for the backups.
func archiveTarget(backups *backup.Service) func(ctx context.Context, id int64) (target.Settings, error) {
	return func(ctx context.Context, id int64) (target.Settings, error) {
		t, err := backups.Target(ctx, id)
		switch {
		case err != nil:
			return target.Settings{}, err
		case !t.Enabled:
			return target.Settings{}, errors.New("the backup target is off")
		case t.LastError == "secrets_unreadable":
			return target.Settings{}, errors.New("the backup target's secrets do not open with this server's secret")
		}
		return t.Settings, nil
	}
}

func (h *handlers) settings(w http.ResponseWriter, r *http.Request) {
	ans, err := h.settingsOf(r)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	kit.OK(w, r, ans)
}

type settingsInput struct {
	RetentionDays  *int    `json:"retention_days"`
	CloseAfterDays *int    `json:"close_after_days"`
	EditMinutes    *int    `json:"edit_minutes"`
	MaxFileBytes   *int64  `json:"max_file_bytes"`
	DigestMinutes  *int    `json:"digest_minutes"`
	ClamdAddress   *string `json:"clamd_address"`
	// VisitorRetentionDays is how long website visitors are kept.
	VisitorRetentionDays *int `json:"visitor_retention_days"`
	// ArchiveTargetID and ArchiveTeamChats need backup.view too
	// (mayEditArchive).
	ArchiveTargetID  *string `json:"archive_target_id"`
	ArchiveTeamChats *bool   `json:"archive_team_chats"`
	// ArchiveWithoutEncryption confirms that an archive saved or written
	// encrypted goes on unencrypted now that the backup schedule has no
	// passphrase; without it such an archive stays stopped.
	ArchiveWithoutEncryption *bool `json:"archive_without_encryption"`
}

func (h *handlers) saveSettings(w http.ResponseWriter, r *http.Request) {
	if !authn.Grants(r).HasSystem(chat.PermSupervisor) {
		routeutil.ForbiddenServer(w, r, chat.PermSupervisor)
		return
	}
	var in settingsInput
	if !kit.Bind(w, r, &in) {
		return
	}
	keeping := h.a.Keeping()
	defer keeping.Done()
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		st, err := chat.ReadSettings(r.Context(), tx)
		if err != nil {
			return err
		}
		days, visitorDays := st.RetentionDays, st.VisitorRetentionDays
		changed := map[string]any{}
		set := func(name string, dst *int, src *int) {
			if src != nil && *src != *dst {
				*dst = *src
				changed[name] = *src
			}
		}
		set("retention_days", &st.RetentionDays, in.RetentionDays)
		set("close_after_days", &st.CloseAfterDays, in.CloseAfterDays)
		set("edit_minutes", &st.EditMinutes, in.EditMinutes)
		set("digest_minutes", &st.DigestMinutes, in.DigestMinutes)
		set("visitor_retention_days", &st.VisitorRetentionDays, in.VisitorRetentionDays)
		if in.MaxFileBytes != nil && *in.MaxFileBytes != st.MaxFileBytes {
			st.MaxFileBytes = *in.MaxFileBytes
			changed["max_file_bytes"] = st.MaxFileBytes
		}
		// The console sends the address with every save: only another one is
		// a change
		if in.ClamdAddress != nil && strings.TrimSpace(*in.ClamdAddress) != st.ClamdAddress {
			if !authn.Grants(r).HasSystem("server.config") {
				routeutil.ForbiddenServer(w, r, "server.config")
				return errAnswered
			}
			st.ClamdAddress = strings.TrimSpace(*in.ClamdAddress)
			changed["clamd_address"] = st.ClamdAddress
		}
		before := st
		archive, encrypted, err := h.changeArchive(r, tx, &st, in)
		if err != nil {
			return err
		}
		if err := chat.CheckSettings(st); err != nil {
			return err
		}
		keep := []authn.Keep{authn.KeepDays("retention_days", days, st.RetentionDays),
			authn.KeepDays("visitor_retention_days", visitorDays, st.VisitorRetentionDays)}
		// The entry chat.archive_changed has both values of these
		if !keeping.MayKeepLess(w, r, authn.RetentionToken, append(slices.Clone(keep),
			authn.KeepArchive("archive_target_id", before.ArchiveTargetID, st.ArchiveTargetID),
			authn.KeepFlag("archive_team_chats", before.ArchiveTargetID != "" && before.ArchiveTeamChats, st.ArchiveTeamChats))...) {
			return errAnswered
		}
		if before.ArchiveTargetID != "" && st.ArchiveTargetID == "" {
			if archive["not_archived_days"], err = h.s.NotArchivedDays(r.Context()); err != nil {
				return err
			}
		}
		authn.KeepAudit(changed, keep...)
		if len(changed) == 0 && archive == nil {
			return nil
		}
		if err := chat.WriteSettings(r.Context(), tx, st, time.Now()); err != nil {
			return err
		}
		if archive != nil {
			if err := h.s.SaveArchive(r.Context(), tx, before, st, encrypted); err != nil {
				return err
			}
			if err := auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "chat.archive_changed", TargetType: "chat_settings",
				Details: archive}); err != nil {
				return err
			}
		}
		if len(changed) == 0 {
			return nil
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "chat.settings_changed", TargetType: "chat_settings",
			Details: changed})
	})
	if errors.Is(err, errAnswered) {
		return
	}
	if errors.Is(err, errArchiveNeedsBackupView) {
		kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.permission_denied", kit.Vars{"permission": "backup.view"}), "permission_denied")
		return
	}
	if err != nil {
		fail(w, r, "settings", err)
		return
	}
	// Another address of clamd shows on Admin home soon if it is wrong
	h.s.CheckScannerSoon()
	ans, err := h.settingsOf(r)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	kit.OK(w, r, ans)
}

// errAnswered ends the change of settings whose refusal is written.
var errAnswered = errors.New("the request is answered")

// errArchiveNeedsBackupView refuses a change of the archive without
// backup.view.
var errArchiveNeedsBackupView = errors.New("the chat archive needs backup.view")

// changeArchive applies the archive's members of in to st. It answers
// the audit details, with the old and the new value of each change, nil
// when nothing changes, and whether the archive is saved encrypted. A
// change needs backup.view too, and a backup target that is on. The
// archive is saved encrypted when the backup schedule has a passphrase,
// and also without one when it was saved or written encrypted before:
// only archive_without_encryption takes it plain from then on, which is
// a change of its own. Saving the archive as it is with backup.view is a
// save too when the schedule's passphrase came since: it is encrypted
// from then on (chat.SaveArchive).
func (h *handlers) changeArchive(r *http.Request, tx *store.Tx, st *chat.Settings, in settingsInput) (map[string]any, bool, error) {
	ctx := r.Context()
	details := map[string]any{}
	before := *st
	if in.ArchiveTargetID != nil && strings.TrimSpace(*in.ArchiveTargetID) != st.ArchiveTargetID {
		next := strings.TrimSpace(*in.ArchiveTargetID)
		details["previous_target_id"], details["target_id"] = st.ArchiveTargetID, next
		st.ArchiveTargetID = next
	}
	if in.ArchiveTeamChats != nil && *in.ArchiveTeamChats != st.ArchiveTeamChats {
		details["previous_team_chats"], details["team_chats"] = st.ArchiveTeamChats, *in.ArchiveTeamChats
		st.ArchiveTeamChats = *in.ArchiveTeamChats
	}
	plain := in.ArchiveWithoutEncryption != nil && *in.ArchiveWithoutEncryption
	given := in.ArchiveTargetID != nil || in.ArchiveTeamChats != nil || plain
	if len(details) == 0 && (!given || st.ArchiveTargetID == "" || !mayEditArchive(r) && !plain) {
		return nil, false, nil
	}
	if !mayEditArchive(r) {
		return nil, false, errArchiveNeedsBackupView
	}
	if st.ArchiveTargetID != "" && st.ArchiveTargetID != before.ArchiveTargetID {
		id, ok := routeutil.ParseID(st.ArchiveTargetID)
		if !ok {
			return nil, false, chat.ErrArchiveTargetInvalid
		}
		t, err := h.backups.Target(ctx, id)
		if errors.Is(err, backup.ErrTargetNotFound) {
			return nil, false, chat.ErrArchiveTargetInvalid
		} else if err != nil {
			return nil, false, err
		}
		if !t.Enabled {
			return nil, false, chat.ErrArchiveTargetOff
		}
	}
	encrypted, err := h.backups.SchedulePassphraseSet(ctx)
	if err != nil {
		return nil, false, err
	}
	if st.ArchiveTargetID != "" {
		was, err := chat.ReadArchiveStatus(ctx, tx)
		if err != nil {
			return nil, false, err
		}
		// An archive switched on now starts plain or encrypted as the
		// schedule is; one that was on stays encrypted without the
		// confirm.
		on := before.ArchiveTargetID != ""
		if on && was.SavedEncrypted && !encrypted && !plain {
			encrypted = true
		}
		if len(details) == 0 && was.SavedEncrypted == encrypted {
			return nil, false, nil
		}
		if on && was.SavedEncrypted != encrypted {
			details["previous_encrypted"] = was.SavedEncrypted
		}
		details["encrypted"] = encrypted
	}
	return details, encrypted, nil
}

// smsAnswer is the SMS settings with the webhook's whole address.
type smsAnswer struct {
	sms.Settings
	WebhookURL string `json:"webhook_url"`
	CanEdit    bool   `json:"can_edit"`
}

func (h *handlers) smsOf(r *http.Request) (smsAnswer, error) {
	st, err := h.sms.Read(r.Context())
	if err != nil {
		return smsAnswer{}, err
	}
	ans := smsAnswer{Settings: st, CanEdit: authn.Grants(r).HasSystem(chat.PermSupervisor)}
	if !ans.CanEdit {
		// The token in the address lets anyone hand the server SMS for
		// every department, so only those who set the provider up see it.
		ans.WebhookPath = ""
		return ans, nil
	}
	public := ""
	if h.d.Config != nil {
		public = h.d.Config.PublicURL
	}
	ans.WebhookURL = routeutil.BaseURL(r, public) + st.WebhookPath
	return ans, nil
}

func (h *handlers) smsSettings(w http.ResponseWriter, r *http.Request) {
	ans, err := h.smsOf(r)
	if err != nil {
		routeutil.Internal(w, r, "sms settings", err)
		return
	}
	kit.OK(w, r, ans)
}

func (h *handlers) saveSMSSettings(w http.ResponseWriter, r *http.Request) {
	if !authn.Grants(r).HasSystem(chat.PermSupervisor) {
		routeutil.ForbiddenServer(w, r, chat.PermSupervisor)
		return
	}
	var in sms.Input
	if !kit.Bind(w, r, &in) {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := h.sms.Write(r.Context(), tx, in); err != nil {
			return err
		}
		details := map[string]any{}
		if in.Provider != nil {
			details["provider"] = *in.Provider
		}
		if in.APIKey != nil {
			details["api_key_changed"] = true
		}
		if in.SigningKey != nil {
			details["signing_key_changed"] = true
		}
		if in.NewWebhookToken {
			details["new_webhook_address"] = true
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "chat.sms_settings_changed", TargetType: "chat_sms",
			Details: details})
	})
	if errors.Is(err, sms.ErrInvalid) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.chat_sms_settings_invalid", "chat_sms_settings_invalid")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "sms settings", err)
		return
	}
	h.s.Wake()
	ans, err := h.smsOf(r)
	if err != nil {
		routeutil.Internal(w, r, "sms settings", err)
		return
	}
	kit.OK(w, r, ans)
}

func (h *handlers) smsNumbers(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 500)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	items, total, err := h.s.SMSNumbers(r.Context(), v, limit, offset)
	if err != nil {
		fail(w, r, "sms numbers", err)
		return
	}
	kit.OK(w, r, kit.Page[chat.SMSNumber]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) createSMSNumber(w http.ResponseWriter, r *http.Request) {
	var in chat.SMSNumberInput
	if !kit.Bind(w, r, &in) {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	n, err := h.s.CreateSMSNumber(r.Context(), v, authn.Actor(r), in)
	if err != nil {
		fail(w, r, "sms number", err)
		return
	}
	kit.Created(w, r, n)
}

func (h *handlers) updateSMSNumber(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.chat_sms_number_not_found", "chat_sms_number_not_found")
	if !ok {
		return
	}
	var in chat.SMSNumberInput
	if !kit.Bind(w, r, &in) {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	n, err := h.s.UpdateSMSNumber(r.Context(), v, authn.Actor(r), id, in)
	if err != nil {
		fail(w, r, "sms number", err)
		return
	}
	kit.OK(w, r, n)
}

func (h *handlers) deleteSMSNumber(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.chat_sms_number_not_found", "chat_sms_number_not_found")
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	if err := h.s.DeleteSMSNumber(r.Context(), v, authn.Actor(r), id); err != nil {
		fail(w, r, "sms number", err)
		return
	}
	kit.OK(w, r, map[string]any{"deleted": true})
}

// MaxWebhookBytes is the largest webhook body taken.
const MaxWebhookBytes = 64 << 10

// webhook takes a provider's request: the token in the address says it
// is this server's, the provider checks its signature, and every event
// goes to the chat. A failure answers 500, so the provider tries again.
func (h *handlers) webhook(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	token, err := h.sms.WebhookToken(ctx)
	if err != nil {
		routeutil.Internal(w, r, "webhook", err)
		return
	}
	if !equalToken(r.PathValue("token"), token) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.chat_webhook_unknown", "chat_webhook_unknown")
		return
	}
	p, err := h.sms.Provider(ctx)
	if err != nil {
		routeutil.Internal(w, r, "webhook", err)
		return
	}
	if p == nil {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.chat_channel_off", "chat_channel_off")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, MaxWebhookBytes+1))
	if err != nil || len(body) > MaxWebhookBytes {
		routeutil.Fail(w, r, http.StatusRequestEntityTooLarge, "api_errors.upload_too_large", "body_too_large")
		return
	}
	public := ""
	if h.d.Config != nil {
		public = h.d.Config.PublicURL
	}
	evs, err := p.Webhook(r, routeutil.BaseURL(r, public)+r.URL.Path, body)
	switch {
	case errors.Is(err, sms.ErrSignature), errors.Is(err, sms.ErrReplay):
		routeutil.Fail(w, r, http.StatusUnauthorized, "api_errors.chat_webhook_signature", "chat_webhook_signature")
		return
	case err != nil:
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return
	}
	for _, ev := range evs {
		var err error
		if ev.Inbound != nil {
			err = h.s.Receive(ctx, *ev.Inbound)
		} else if ev.Status != nil {
			err = h.s.Status(ctx, *ev.Status)
		}
		if err != nil {
			routeutil.Internal(w, r, "webhook", err)
			return
		}
	}
	kit.OK(w, r, map[string]any{"received": len(evs)})
}
