package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/chat/sms"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// seedChat gives the chat pages data (docs/chat.md): a direct
// conversation of Clara and Ben, the group "Project Elbe", a line in the
// department conversation of Fernhill IT, quick replies, and SMS through
// the test provider on +49 30 23125005, which goes to the support line
// (600): one conversation that waits, one Ben took, one that was dealt
// with, and a person who sent STOP. The people outside are invented, with
// mobile numbers of the range for made-up numbers.
func seedChat(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	acc := map[string]int64{}
	names := map[string]string{}
	for _, u := range []string{"e2e_owner", "e2e_system_admin", "e2e_manager", "e2e_receptionist", "e2e_user"} {
		var id int64
		var first, last string
		if err := tx.QueryRow(ctx, `SELECT id, first_name, last_name FROM accounts WHERE username = ?`, u).Scan(&id, &first, &last); err != nil {
			return "", fmt.Errorf("account %s: %w", u, err)
		}
		acc[u], names[u] = id, first+" "+last
	}
	at := func(ago time.Duration) any { return store.TimeValue(s.now.Add(-ago)) }
	conv := func(kind string, fields map[string]any, created time.Duration) (int64, error) {
		cols, marks := "kind, created_at, updated_at", "?, ?, ?"
		args := []any{kind, at(created), at(created)}
		for _, k := range []string{"department_id", "title", "direct_key", "created_by", "channel", "channel_address", "contact_id",
			"state", "assignee_id", "destination_kind", "destination_id", "closed_at", "closed_by"} {
			if v, ok := fields[k]; ok {
				cols += ", " + k
				marks += ", ?"
				args = append(args, v)
			}
		}
		return tx.Insert(ctx, `INSERT INTO chat_conversations (`+cols+`) VALUES (`+marks+`)`, args...)
	}
	var messages int
	msg := func(c int64, author string, body string, ago time.Duration, extra map[string]any) (int64, error) {
		cols, marks := "conversation_id, author_kind, author_id, author_name, body, created_at", "?, 'account', ?, ?, ?, ?"
		args := []any{c, acc[author], names[author], body, at(ago)}
		if author == "" {
			cols, marks = "conversation_id, author_kind, author_name, body, created_at", "?, ?, ?, ?, ?"
			args = []any{c, extra["kind"], extra["name"], body, at(ago)}
		}
		for _, k := range []string{"reply_to_id", "direction", "delivery", "provider_id", "system_code", "system_vars"} {
			if v, ok := extra[k]; ok {
				cols += ", " + k
				marks += ", ?"
				args = append(args, v)
			}
		}
		id, err := tx.Insert(ctx, `INSERT INTO chat_messages (`+cols+`) VALUES (`+marks+`)`, args...)
		if err != nil {
			return 0, err
		}
		messages++
		_, err = tx.Exec(ctx, `UPDATE chat_conversations SET last_message_id = ?, last_message_at = ?, updated_at = ? WHERE id = ?`, id, at(ago), at(ago), c)
		return id, err
	}
	system := func(c int64, code string, vars map[string]string, ago time.Duration) (int64, error) {
		raw, _ := json.Marshal(vars)
		return msg(c, "", "", ago, map[string]any{"kind": "system", "name": "", "system_code": code, "system_vars": string(raw)})
	}
	member := func(c int64, u, role string, ago time.Duration) error {
		_, err := tx.Exec(ctx, `INSERT INTO chat_members (conversation_id, account_id, role, joined_at) VALUES (?, ?, ?, ?)`, c, acc[u], role, at(ago))
		return err
	}
	read := func(c int64, u string, upTo int64) error {
		_, err := tx.Exec(ctx, `INSERT INTO chat_reads (conversation_id, account_id, last_read_id, read_at) VALUES (?, ?, ?, ?)`, c, acc[u], upTo, at(time.Minute))
		return err
	}
	// Clara and Ben.
	clara, ben := acc["e2e_owner"], acc["e2e_user"]
	key := fmt.Sprintf("%d:%d", min(clara, ben), max(clara, ben))
	direct, err := conv("direct", map[string]any{"direct_key": key, "created_by": clara, "state": "open"}, 26*time.Hour)
	if err != nil {
		return "", err
	}
	for _, u := range []string{"e2e_owner", "e2e_user"} {
		if err := member(direct, u, "member", 26*time.Hour); err != nil {
			return "", err
		}
	}
	q, err := msg(direct, "e2e_owner", "Ben, could you look at the printer in meeting room 2? It shows a paper jam.", 26*time.Hour, nil)
	if err != nil {
		return "", err
	}
	if _, err := msg(direct, "e2e_user", "On my way. I will take a toner cartridge too.", 25*time.Hour+50*time.Minute, map[string]any{"reply_to_id": q}); err != nil {
		return "", err
	}
	last, err := msg(direct, "e2e_user", "Done, it prints again.", 25*time.Hour, nil)
	if err != nil {
		return "", err
	}
	if err := read(direct, "e2e_owner", last); err != nil {
		return "", err
	}
	if err := read(direct, "e2e_user", last); err != nil {
		return "", err
	}
	// Project Elbe.
	elbe, err := conv("group", map[string]any{"title": "Project Elbe", "created_by": clara, "state": "open"}, 3*24*time.Hour)
	if err != nil {
		return "", err
	}
	for u, role := range map[string]string{"e2e_owner": "owner", "e2e_system_admin": "admin", "e2e_manager": "member", "e2e_user": "member"} {
		if err := member(elbe, u, role, 3*24*time.Hour); err != nil {
			return "", err
		}
	}
	if _, err := system(elbe, "group_created", map[string]string{"name": names["e2e_owner"], "title": "Project Elbe"}, 3*24*time.Hour); err != nil {
		return "", err
	}
	steps := []struct {
		who, body string
		ago       time.Duration
	}{
		{"e2e_owner", "Welcome to Project Elbe. The new office opens on the first of the month.", 3*24*time.Hour - time.Minute},
		{"e2e_system_admin", "The switches are ordered. @e2e_manager can Support move on the Friday before?", 2 * 24 * time.Hour},
		{"e2e_manager", "Yes, Friday works. We keep the hotline on the old line until noon.", 2*24*time.Hour - 30*time.Minute},
		{"e2e_user", "I will label the desk phones by extension.", 50 * time.Minute},
		{"e2e_system_admin", "Thanks. The floor plan with the desks is in the shared folder.", 20 * time.Minute},
	}
	var elbeLast int64
	for _, st := range steps {
		if elbeLast, err = msg(elbe, st.who, st.body, st.ago, nil); err != nil {
			return "", err
		}
		if st.who == "e2e_system_admin" && st.ago == 2*24*time.Hour {
			if _, err := tx.Exec(ctx, `INSERT INTO chat_mentions (message_id, account_id) VALUES (?, ?)`, elbeLast, acc["e2e_manager"]); err != nil {
				return "", err
			}
		}
	}
	if err := read(elbe, "e2e_system_admin", elbeLast); err != nil {
		return "", err
	}
	// The department conversation of Fernhill IT.
	main := s.departments["Fernhill IT"]
	dept, err := conv("department", map[string]any{"department_id": main, "state": "open"}, 7*24*time.Hour)
	if err != nil {
		return "", err
	}
	if _, err := msg(dept, "e2e_receptionist", "The lunch delivery comes at 12:30 today, in the kitchen on the second floor.", 2*time.Hour, nil); err != nil {
		return "", err
	}
	// Quick replies.
	support := s.departments["Support"]
	for _, qr := range []struct {
		dept                        any
		category, lang, title, body string
	}{
		{support, "Repairs", "en", "Repair ready", "Your repair is ready. You can pick it up Monday to Friday from 9 to 17."},
		{support, "Repairs", "de", "Reparatur fertig", "Deine Reparatur ist fertig. Du kannst sie Montag bis Freitag von 9 bis 17 Uhr abholen."},
		{nil, "General", "en", "Opening hours", "We are there for you Monday to Friday from 8 to 18."},
	} {
		if _, err := tx.Exec(ctx, `INSERT INTO chat_quick_replies (department_id, category, language, title, body, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, qr.dept, qr.category, qr.lang, qr.title, qr.body, at(10*24*time.Hour), at(10*24*time.Hour)); err != nil {
			return "", err
		}
	}
	// SMS through the test provider on the support hotline's number.
	for k, v := range map[string]string{sms.KeyProvider: sms.ProviderTest, "chat.digest_minutes": "60"} {
		if err := store.PutConfig(ctx, tx, k, v, s.now); err != nil {
			return "", err
		}
	}
	var did, didDept int64
	if err := tx.QueryRow(ctx, `SELECT id, department_id FROM dids WHERE number = ?`, "+493023125005").Scan(&did, &didDept); err != nil {
		return "", fmt.Errorf("the support hotline's DID: %w", err)
	}
	var line int64
	if err := tx.QueryRow(ctx, `SELECT id FROM ring_groups WHERE number = '600'`).Scan(&line); err != nil {
		return "", fmt.Errorf("the support line: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO chat_sms_numbers (did_id, department_id, destination_kind, destination_id, enabled, created_at, updated_at)
		VALUES (?, ?, 'ring_group', ?, 1, ?, ?)`, did, didDept, fmt.Sprint(line), at(10*24*time.Hour), at(10*24*time.Hour)); err != nil {
		return "", err
	}
	contact := func(number, name string, optedOut bool) (int64, error) {
		if optedOut {
			// An opt-out belongs to our number and the person's (docs/chat.md).
			if _, err := tx.Exec(ctx, `INSERT INTO chat_sms_opt_outs (number, address, opted_out_at) VALUES ('+493023125005', ?, ?)`,
				number, at(4*24*time.Hour)); err != nil {
				return 0, err
			}
		}
		return tx.Insert(ctx, `INSERT INTO chat_contacts (department_id, channel, address, name, created_at, updated_at)
			VALUES (?, 'sms', ?, ?, ?, ?)`, support, number, name, at(6*24*time.Hour), at(time.Hour))
	}
	external := func(ct int64, state string, assignee any, created time.Duration) (int64, error) {
		f := map[string]any{"department_id": support, "channel": "sms", "channel_address": "+493023125005", "contact_id": ct, "state": state,
			"destination_kind": "ring_group", "destination_id": fmt.Sprint(line)}
		if assignee != nil {
			f["assignee_id"] = assignee
		}
		if state == "closed" {
			f["closed_at"], f["closed_by"] = at(created-time.Hour), assignee
		}
		return conv("external", f, created)
	}
	in := func(c int64, name, body string, ago time.Duration) error {
		_, err := msg(c, "", body, ago, map[string]any{"kind": "contact", "name": name, "direction": "in"})
		return err
	}
	out := func(c int64, body, delivery string, ago time.Duration) error {
		_, err := msg(c, "e2e_user", body, ago, map[string]any{"direction": "out", "delivery": delivery, "provider_id": fmt.Sprintf("seed-%d", messages+1)})
		return err
	}
	waiting, err := contact("+493023125821", "", false)
	if err != nil {
		return "", err
	}
	wc, err := external(waiting, "waiting", nil, 12*time.Minute)
	if err != nil {
		return "", err
	}
	if err := in(wc, "+493023125821", "Hello, is my laptop repair ready? Order 4711.", 12*time.Minute); err != nil {
		return "", err
	}
	active, err := contact("+493023125822", "Frieda Lorenz", false)
	if err != nil {
		return "", err
	}
	ac, err := external(active, "active", ben, 3*time.Hour)
	if err != nil {
		return "", err
	}
	if err := in(ac, "Frieda Lorenz", "Hi, the new headset does not connect to my phone.", 3*time.Hour); err != nil {
		return "", err
	}
	if _, err := system(ac, "taken", map[string]string{"name": names["e2e_user"]}, 2*time.Hour+50*time.Minute); err != nil {
		return "", err
	}
	if err := out(ac, "Hello Frieda, please hold the button on the left for five seconds until the light blinks blue.", "delivered", 2*time.Hour+49*time.Minute); err != nil {
		return "", err
	}
	if err := in(ac, "Frieda Lorenz", "It blinks blue now, but the phone does not find it.", 2*time.Hour+40*time.Minute); err != nil {
		return "", err
	}
	if err := out(ac, "Then open Bluetooth on the phone and look for Fernhill H2.", "sent", 2*time.Hour+38*time.Minute); err != nil {
		return "", err
	}
	done, err := contact("+493023125823", "Henrik Paulsen", false)
	if err != nil {
		return "", err
	}
	dc, err := external(done, "closed", ben, 2*24*time.Hour)
	if err != nil {
		return "", err
	}
	if err := in(dc, "Henrik Paulsen", "Can I pick up the printer tomorrow?", 2*24*time.Hour); err != nil {
		return "", err
	}
	if err := out(dc, "Yes, it is ready at the front desk.", "delivered", 2*24*time.Hour-10*time.Minute); err != nil {
		return "", err
	}
	if _, err := system(dc, "closed", map[string]string{"name": names["e2e_user"]}, 2*24*time.Hour-time.Hour); err != nil {
		return "", err
	}
	stopped, err := contact("+493023125824", "", true)
	if err != nil {
		return "", err
	}
	sc, err := external(stopped, "closed", ben, 5*24*time.Hour)
	if err != nil {
		return "", err
	}
	if err := in(sc, "+493023125824", "STOP", 4*24*time.Hour); err != nil {
		return "", err
	}
	if _, err := system(sc, "contact_opted_out", map[string]string{"name": "+493023125824"}, 4*24*time.Hour); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.chat_seeded", TargetType: "chat", TargetID: "devseed",
		Details: map[string]any{"messages": messages}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d chat messages in 7 conversations, 3 quick replies, SMS on +49 30 23125005 through the test provider", messages), nil
}
