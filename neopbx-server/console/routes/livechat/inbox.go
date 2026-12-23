package livechat

import (
	"context"
	"errors"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// connect carries the widget's visitors into the chat as the channel
// "web" (docs/live-chat.md, "Chats in the agents' chat"): the widget
// hands visitor messages to the chat (Inbox), and the chat hands agents'
// answers and closes back to the widget (a channel of its registry).
// Register calls it before the server serves.
func connect(c *chat.Service, w *widget.Service) {
	if c == nil || w == nil || w.HasInbox() {
		return
	}
	c.Channels().Add(webChannel{w: w})
	w.SetInbox(inbox{c: c})
}

// inbox is the widget's Inbox over the chat.
type inbox struct{ c *chat.Service }

func (in inbox) Deliver(ctx context.Context, d widget.Delivery) (int64, error) {
	return in.c.ReceiveWeb(ctx, chat.WebMessage{ConversationID: d.ConversationID, SessionID: d.SessionID, DepartmentID: d.DepartmentID,
		Destination: d.Destination, Title: d.WidgetName, VisitorName: d.VisitorName, Text: d.Text, Files: d.Files, Offline: d.Offline})
}

func (in inbox) Upload(ctx context.Context, u widget.FileUpload) (widget.File, error) {
	f, err := in.c.UploadWeb(ctx, u.SessionID, u.DepartmentID, u.Name, u.Data)
	if errors.Is(err, chat.ErrFilesAway) {
		// A visitor hears the same as on a full disk, that files cannot be taken
		return widget.File{}, widget.ErrFilesDiskFull
	}
	if err != nil {
		return widget.File{}, err
	}
	return widget.File{ID: f.ID, Name: f.Name, MediaType: f.MediaType, SizeBytes: f.SizeBytes}, nil
}

func (in inbox) Room(context.Context) error {
	if !in.c.VisitorRoom() {
		return widget.ErrFilesDiskFull
	}
	return nil
}

func (in inbox) FileRules(ctx context.Context) (widget.FileRules, error) {
	st, err := chat.ReadSettings(ctx, in.c.DB())
	if err != nil {
		return widget.FileRules{}, err
	}
	return widget.FileRules{Types: chat.VisitorFiles.Extensions(), MaxBytes: st.MaxFileBytes}, nil
}

func (in inbox) Ended(ctx context.Context, conversationID, sessionID int64, how string) error {
	code := chat.WebEndedByVisitor
	switch how {
	case widget.EndedAgent:
		code = chat.WebEndedByAgent
	case widget.EndedMissed:
		code = chat.WebMissed
	}
	return in.c.WebEnded(ctx, conversationID, sessionID, code)
}

func (in inbox) Staffed(ctx context.Context, departmentID int64, d calling.Destination) bool {
	return in.c.WebStaffed(ctx, departmentID, d)
}

// webChannel is the chat's channel "web": an agent's answer goes to the
// visitor's session, and a conversation an agent closes ends it.
type webChannel struct{ w *widget.Service }

// firstName is the first name of the account that wrote a message of
// the chat, for widgets that show agents by their first name.
func (c webChannel) firstName(ctx context.Context, messageID int64) string {
	var first string
	_ = c.w.DB().QueryRow(ctx, `SELECT COALESCE(a.first_name, '') FROM chat_messages m JOIN accounts a ON a.id = m.author_id
		WHERE m.id = ?`, messageID).Scan(&first)
	return first
}

func (webChannel) Name() string               { return chat.ChannelWeb }
func (webChannel) Ready(context.Context) bool { return true }

// session is the visitor session of a conversation that can still get a
// message: not ended, and seen within widget.SessionIdle.
func (c webChannel) session(ctx context.Context, conversationID int64) (widget.Session, bool) {
	x, err := widget.SessionOfConversation(ctx, c.w.DB(), conversationID)
	if err != nil || x.EndedAt != nil || x.Offline || c.w.Now().Sub(x.LastSeenAt.Time) > widget.SessionIdle {
		return x, false
	}
	return x, true
}

func (c webChannel) Reachable(ctx context.Context, conversationID int64) bool {
	_, ok := c.session(ctx, conversationID)
	return ok
}

func (c webChannel) Send(ctx context.Context, m channel.Outbound) (string, error) {
	x, ok := c.session(ctx, m.ConversationID)
	if !ok {
		return "", channel.Permanent(errors.New("visitor_left"))
	}
	sid, _ := widget.ParseID(x.ID)
	err := c.w.Reply(ctx, sid, m.AuthorName, c.firstName(ctx, m.MessageID), m.Text, m.MessageID)
	if errors.Is(err, widget.ErrSessionEnded) || errors.Is(err, widget.ErrSessionNotFound) {
		return "", channel.Permanent(errors.New("visitor_left"))
	}
	if err != nil {
		return "", err
	}
	return "", nil
}

func (c webChannel) Closed(ctx context.Context, conversationID int64) {
	err := c.w.AgentEnded(ctx, conversationID)
	if err != nil && !errors.Is(err, widget.ErrVisitorNotFound) {
		logging.Logf("live-chat", "WARN: end the visitor of conversation %d: %v", conversationID, err)
	}
}
