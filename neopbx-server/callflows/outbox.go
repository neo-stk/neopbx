package callflows

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

// The kinds of message a flow sends.
const (
	MessageSMS   = "sms"
	MessageMail  = "mail"
	MessagePost  = "chat_post"
	MessageEvent = "webhook_event"
)

// The reasons the outbox refuses a message.
const (
	// RefusedBarred: a text to a number the department may not text: no
	// mobile number of the server's country, a country the department
	// may not call, a refused range, a blocked number or an emergency
	// number.
	RefusedBarred = "barred"
	// RefusedFlowHour: the flow sent as many as its cap per hour.
	RefusedFlowHour = "flow_hour"
	// RefusedRecipientDay: the recipient got as many from the
	// department's flows today as the cap per recipient and day.
	RefusedRecipientDay = "recipient_day"
)

// SegmentMessage is the segment of the call's record a refused message
// adds: its target is the flow, its result "refused", its detail the
// kind and the reason ("sms:flow_hour").
const SegmentMessage = "call_flow_message"

// OutMessage is a message a flow is about to send.
type OutMessage struct {
	FlowID       int64
	DepartmentID int64
	// Kind is MessageSMS, MessageMail, MessagePost or MessageEvent.
	Kind string
	// To is the number or address as the flow wrote it; "" for posts
	// and events.
	To     string
	CallID string
}

// Outbox admits each message a flow sends, across every call (P99). Admit
// answers "" to send, else the reason it is refused (RefusedBarred and
// the rest); an error refuses it too.
type Outbox interface {
	Admit(ctx context.Context, m OutMessage) (string, error)
}

// MessageLimits is the Outbox of the server: the department's barring for
// texts and the caps of the settings, counted in call_flow_messages.
type MessageLimits struct {
	DB *store.DB
	// Countries lists the country codes a department may call besides
	// the server's own (the call limits' allowed countries). A text goes
	// abroad only to a country it names; nil names none.
	Countries func(departmentID int64) []string
	Now       func() time.Time

	// mu makes counting and writing one step, so two calls at once
	// cannot both take the last place under a cap.
	mu     sync.Mutex
	pruned time.Time
}

// keep is how long call_flow_messages keeps a row.
const keep = 48 * time.Hour

func (l *MessageLimits) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// Admit implements Outbox.
func (l *MessageLimits) Admit(ctx context.Context, m OutMessage) (string, error) {
	set, err := LoadSettings(ctx, l.DB)
	if err != nil {
		return "", err
	}
	to, refused := strings.TrimSpace(m.To), ""
	var perHour, perDay int
	kinds := []string{m.Kind}
	switch m.Kind {
	case MessageSMS:
		perHour, perDay = set.SMSPerFlowHour, set.SMSPerRecipientDay
		if to, refused, err = l.screenText(ctx, m.DepartmentID, to); err != nil {
			return "", err
		}
	case MessageMail:
		perHour, perDay = set.MailsPerFlowHour, set.MailsPerRecipientDay
		to = strings.ToLower(to)
	default:
		perHour, to, kinds = set.PostsPerFlowHour, "", []string{MessagePost, MessageEvent}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if refused == "" {
		in := "?" + strings.Repeat(", ?", len(kinds)-1)
		args := []any{m.FlowID}
		for _, k := range kinds {
			args = append(args, k)
		}
		var n int
		if err := l.DB.QueryRow(ctx, `SELECT COUNT(*) FROM call_flow_messages WHERE flow_id = ? AND kind IN (`+in+`)
			AND refused = '' AND created_at > ?`, append(args, store.TimeValue(now.Add(-time.Hour)))...).Scan(&n); err != nil {
			return "", err
		}
		if n >= perHour {
			refused = RefusedFlowHour
		}
	}
	if refused == "" && perDay > 0 && to != "" {
		var n int
		if err := l.DB.QueryRow(ctx, `SELECT COUNT(*) FROM call_flow_messages WHERE department_id = ? AND kind = ? AND recipient = ?
			AND refused = '' AND created_at > ?`, m.DepartmentID, m.Kind, to, store.TimeValue(now.Add(-24*time.Hour))).Scan(&n); err != nil {
			return "", err
		}
		if n >= perDay {
			refused = RefusedRecipientDay
		}
	}
	if _, err := l.DB.Exec(ctx, `INSERT INTO call_flow_messages (flow_id, department_id, kind, recipient, call_id, refused, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, m.FlowID, m.DepartmentID, m.Kind, to, m.CallID, refused, store.TimeValue(now)); err != nil {
		return "", err
	}
	if now.Sub(l.pruned) > time.Hour {
		l.pruned = now
		_, _ = l.DB.Exec(ctx, `DELETE FROM call_flow_messages WHERE created_at < ?`, store.TimeValue(now.Add(-keep)))
	}
	return refused, nil
}

// screenText applies the department's barring to the recipient of a
// text, as to a call of the department, and stricter: a text goes to a
// mobile number of the server's country, or abroad only to a country
// the department's call limits name. Refused ranges, blocked numbers
// (outbound) and emergency numbers are barred. It answers the number in
// E.164, or what was written when it is no number.
func (l *MessageLimits) screenText(ctx context.Context, departmentID int64, to string) (string, string, error) {
	e164, err := chat.FlowSMSRecipient(ctx, l.DB, departmentID, to)
	if _, refused := chat.AsProblem(err); refused {
		return e164, RefusedBarred, nil
	}
	if err != nil {
		return to, "", err
	}
	plan, err := calling.Plan(ctx, l.DB)
	if err != nil {
		return to, "", err
	}
	if plan.Domestic(e164) {
		if !plan.Mobile(e164) {
			return e164, RefusedBarred, nil
		}
	} else {
		var allowed []string
		if l.Countries != nil {
			allowed = l.Countries(departmentID)
		}
		if !slices.Contains(allowed, security.CountryCodeOf(e164)) {
			return e164, RefusedBarred, nil
		}
	}
	return e164, "", nil
}

// textSteps lists the settings of a document's SMS steps by node id.
func textSteps(d Document) map[string]SendSMSConfig {
	out := map[string]SendSMSConfig{}
	for _, n := range d.Nodes {
		if n.Type != TypeSendSMS {
			continue
		}
		var cfg SendSMSConfig
		_ = json.Unmarshal(n.Config, &cfg)
		out[n.ID] = cfg
	}
	return out
}

// recordingMails lists the mail steps of a document that send a recording
// along, by node id.
func recordingMails(d Document) map[string]EmailConfig {
	out := map[string]EmailConfig{}
	for _, n := range d.Nodes {
		if cfg, ok := recordingMail(n); ok {
			out[n.ID] = cfg
		}
	}
	return out
}

func recordingMail(n Node) (EmailConfig, bool) {
	var cfg EmailConfig
	if n.Type == TypeEmail {
		_ = json.Unmarshal(n.Config, &cfg)
	}
	return cfg, cfg.Recording != ""
}

// MailsRecording reports whether a step is a mail that sends a recording
// along.
func MailsRecording(n Node) bool { _, ok := recordingMail(n); return ok }

// MailsRecordings reports whether a document has a mail step that sends a
// recording along.
func MailsRecordings(d Document) bool { return len(recordingMails(d)) > 0 }

// ChangesRecordingMails reports whether after has a mail step with a
// recording that before lacks, or has with other settings.
func ChangesRecordingMails(before, after Document) bool {
	had := recordingMails(before)
	for id, cfg := range recordingMails(after) {
		if old, ok := had[id]; !ok || old != cfg {
			return true
		}
	}
	return false
}

// WithoutRecordingMails is d with no mail sending a recording along: a
// ready flow for someone who may not listen to the department's
// recordings.
func WithoutRecordingMails(d Document) Document {
	mails := recordingMails(d)
	d.Nodes = slices.Clone(d.Nodes)
	for i, n := range d.Nodes {
		if cfg, ok := mails[n.ID]; ok {
			cfg.Recording = ""
			d.Nodes[i].Config, _ = json.Marshal(cfg)
		}
	}
	return d
}

// HasTexts reports whether a document has an SMS step.
func HasTexts(d Document) bool { return len(textSteps(d)) > 0 }

// ChangesTexts reports whether after has an SMS step that before lacks,
// or has with other settings. Removing one changes nothing to send.
func ChangesTexts(before, after Document) bool {
	had := textSteps(before)
	for id, cfg := range textSteps(after) {
		if old, ok := had[id]; !ok || old != cfg {
			return true
		}
	}
	return false
}
