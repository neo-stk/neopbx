package chat

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The formats of an export.
const (
	FormatText = "text"
	FormatJSON = "json"
)

// Transcript is a whole conversation for an export or a mail.
type Transcript struct {
	Conversation Conversation `json:"conversation"`
	Messages     []Message    `json:"messages"`
}

// MaxTranscript is the most messages an export holds; older ones are
// left out and the text says so.
const MaxTranscript = 20000

// Transcript reads a conversation with all its messages, oldest first.
func (s *Service) Transcript(ctx context.Context, v Viewer, id int64) (Transcript, error) {
	cv, err := s.Get(ctx, v, id)
	if err != nil {
		return Transcript{}, err
	}
	st, err := ReadSettings(ctx, s.o.DB)
	if err != nil {
		return Transcript{}, err
	}
	rows, err := s.o.DB.Query(ctx, `SELECT `+messageColumns+` FROM chat_messages m WHERE m.conversation_id = ? ORDER BY m.id DESC LIMIT ?`, id, MaxTranscript)
	if err != nil {
		return Transcript{}, err
	}
	var list []messageRow
	for rows.Next() {
		r, err := scanMessage(rows)
		if err != nil {
			rows.Close()
			return Transcript{}, err
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Transcript{}, err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].internal < list[j].internal })
	t := Transcript{Conversation: cv, Messages: make([]Message, 0, len(list))}
	for _, r := range list {
		m, err := s.fill(ctx, s.o.DB, r, st.EditMinutes)
		if err != nil {
			return Transcript{}, err
		}
		t.Messages = append(t.Messages, m)
	}
	return t, nil
}

// TextLabels are the words of a text transcript in the reader's
// language; System writes a system line as a sentence.
type TextLabels struct {
	Deleted, Edited, File string
	System                func(l SystemLine) string
	Location              *time.Location
}

// Text writes a transcript as plain text, one message per line.
func (t Transcript) Text(l TextLabels) string {
	loc := l.Location
	if loc == nil {
		loc = time.UTC
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n", t.Conversation.Title)
	for _, m := range t.Messages {
		at := m.CreatedAt.Time.In(loc).Format("2006-01-02 15:04")
		switch {
		case m.System != nil:
			text := m.System.Code
			if l.System != nil {
				text = l.System(*m.System)
			}
			fmt.Fprintf(&b, "[%s] %s\n", at, text)
			continue
		case m.Deleted:
			fmt.Fprintf(&b, "[%s] %s: (%s)\n", at, m.Author.Name, l.Deleted)
			continue
		}
		body := strings.ReplaceAll(m.Body, "\n", "\n    ")
		edited := ""
		if m.EditedAt != nil {
			edited = " (" + l.Edited + ")"
		}
		fmt.Fprintf(&b, "[%s] %s: %s%s\n", at, m.Author.Name, body, edited)
		for _, f := range m.Attachments {
			fmt.Fprintf(&b, "    %s: %s\n", l.File, f.Name)
		}
	}
	return b.String()
}

// JSON writes a transcript as JSON.
func (t Transcript) JSON() ([]byte, error) { return json.MarshalIndent(t, "", "  ") }

// AuditExport writes the audit entry of an export or a mailed transcript.
func (s *Service) AuditExport(ctx context.Context, act auditlog.Actor, cv Conversation, action, format, to string) error {
	var dept int64
	if cv.row.DepartmentID.Valid {
		dept = cv.row.DepartmentID.Int64
	}
	details := map[string]any{"format": format}
	if to != "" {
		details["to"] = to
	}
	return s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		switch action {
		case "mailed":
			return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.transcript_mailed", TargetType: "chat_conversation",
				TargetID: cv.ID, DepartmentID: dept, Details: details})
		default:
			return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.conversation_exported", TargetType: "chat_conversation",
				TargetID: cv.ID, DepartmentID: dept, Details: details})
		}
	})
}

// Preferences are an account's own chat settings.
type Preferences struct {
	// DigestMail sends the account mails about messages it missed, while
	// the server sends digests.
	DigestMail bool `json:"digest_mail"`
	// DigestMinutes is the server's setting, so the page can say whether
	// digests are sent at all.
	DigestMinutes int `json:"digest_minutes"`
	// FileTypes and MaxFileBytes are the files the chat takes, for the
	// file picker.
	FileTypes    []string `json:"file_types"`
	MaxFileBytes int64    `json:"max_file_bytes"`
	// TeamChatsArchived: the server archives the chats of colleagues with
	// each other every day (archive.go), which the chat says in each such
	// conversation.
	TeamChatsArchived bool `json:"team_chats_archived"`
}

// PreferencesOf reads an account's chat settings.
func (s *Service) PreferencesOf(ctx context.Context, account int64) (Preferences, error) {
	p := Preferences{DigestMail: true}
	var digest int
	err := s.o.DB.QueryRow(ctx, `SELECT digest_mail FROM chat_preferences WHERE account_id = ?`, account).Scan(&digest)
	if err == nil {
		p.DigestMail = digest == 1
	} else if !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	st, err := ReadSettings(ctx, s.o.DB)
	p.DigestMinutes, p.FileTypes, p.MaxFileBytes = st.DigestMinutes, AllowedExtensions(), st.MaxFileBytes
	p.TeamChatsArchived = st.ArchiveTargetID != "" && st.ArchiveTeamChats
	return p, err
}

// SetPreferences saves an account's chat settings.
func (s *Service) SetPreferences(ctx context.Context, act auditlog.Actor, account int64, digest bool) (Preferences, error) {
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		v := 0
		if digest {
			v = 1
		}
		if _, err := tx.Exec(ctx, `INSERT INTO chat_preferences (account_id, digest_mail, updated_at) VALUES (?, ?, ?)
			ON CONFLICT (account_id) DO UPDATE SET digest_mail = excluded.digest_mail, updated_at = excluded.updated_at`,
			account, v, store.TimeValue(s.now())); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.preferences_changed", TargetType: "account",
			TargetID: idText(account), Details: map[string]any{"digest_mail": digest}})
	})
	if err != nil {
		return Preferences{}, err
	}
	return s.PreferencesOf(ctx, account)
}
