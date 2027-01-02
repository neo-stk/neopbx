package main

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/widget"
)

// seededVisitor is a visitor session the live chat step writes.
type seededVisitor struct {
	widget             string
	name, email, phone string
	address, userAgent string
	page, title, from  string
	lang               string
	started, seen      time.Duration
	ended              bool
	endedBy            string
	rating, comment    string
	offline            bool
	messages           [][2]string // direction, text
}

// seedLiveChat gives Fernhill IT two live chat widgets: the website's,
// which sends chats to the support queue and calls to the front desk
// within office hours, and the shop's in Sales, which has the call button
// off and a German greeting; and visitors on both: one on the site now,
// one who rated the chat, one who left a message of the offline form.
func seedLiveChat(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	var queue, frontDesk int64
	if err := tx.QueryRow(ctx, `SELECT id FROM queues WHERE number = ?`, "700").Scan(&queue); err != nil {
		return "", fmt.Errorf("support queue: %w", err)
	}
	if err := tx.QueryRow(ctx, `SELECT id FROM ring_groups WHERE number = ?`, "601").Scan(&frontDesk); err != nil {
		return "", fmt.Errorf("front desk: %w", err)
	}
	site := widget.New()
	site.Name, site.DepartmentID = "Website", strconv.FormatInt(s.departments["Fernhill IT"], 10)
	site.AllowedOrigins = []string{"https://www.fernhill.example", "https://fernhill.example"}
	site.Destination = &calling.Destination{Kind: "queue", ID: strconv.FormatInt(queue, 10)}
	site.CallEnabled, site.CallDestination = true, &calling.Destination{Kind: "ring_group", ID: strconv.FormatInt(frontDesk, 10)}
	site.ScheduleID = strconv.FormatInt(s.schedules["office"], 10)
	site.Texts = map[string]widget.Texts{"en": {Title: "Fernhill IT support", GreetingOnline: "Hi! Ask us anything about your systems.",
		GreetingOffline: "We are out of the office. Leave us a message and we answer the next working day."}}
	site.Prechat = widget.Prechat{Name: widget.FieldRequired, Email: widget.FieldOptional, Phone: widget.FieldOff}
	site.OfflineMailTo = "support@fernhill.example"

	shop := widget.New()
	shop.Name, shop.DepartmentID = "Shop", strconv.FormatInt(s.departments["Sales"], 10)
	shop.AllowedOrigins = []string{"https://shop.fernhill.example"}
	var sales int64
	if err := tx.QueryRow(ctx, `SELECT id FROM queues WHERE number = ?`, "710").Scan(&sales); err != nil {
		return "", fmt.Errorf("sales queue: %w", err)
	}
	shop.Destination = &calling.Destination{Kind: "queue", ID: strconv.FormatInt(sales, 10)}
	shop.Language = "de"
	shop.Look.Color, shop.Look.Position, shop.Look.Style = "#2e7d32", "start", "bar"
	shop.Look.AgentDisplay, shop.Look.AgentName = "default", "Fernhill Shop"
	shop.Texts = map[string]widget.Texts{"de": {Title: "Fragen zur Bestellung?", GreetingOnline: "Schreib uns, wir helfen dir gern."}}
	shop.Challenge = widget.ChallengeProofOfWork

	ids := map[string]int64{}
	for _, w := range []*widget.Widget{&site, &shop} {
		id, err := widget.Create(ctx, tx, s.now, w)
		if err != nil {
			return "", fmt.Errorf("widget %s: %w", w.Name, err)
		}
		ids[w.Name] = id
	}

	firefox := "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0"
	safari := "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1"
	edge := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0"
	visitors := []seededVisitor{
		{widget: "Website", name: "Pia Brandt", email: "pia.brandt@example.com", address: "192.0.2.41", userAgent: firefox,
			page: "https://www.fernhill.example/services/backup", title: "Backup for small offices", from: "https://www.example.org/search",
			lang: "de", started: 4 * time.Minute, seen: 20 * time.Second,
			messages: [][2]string{{widget.DirectionIn, "Hello, does your backup service work with our NAS?"}}},
		{widget: "Website", name: "Jonas Keller", address: "198.51.100.23", userAgent: edge,
			page: "https://www.fernhill.example/contact", title: "Contact", lang: "en", started: 3 * time.Hour, seen: 150 * time.Minute,
			ended: true, endedBy: "agent", rating: "good", comment: "Quick and friendly.",
			messages: [][2]string{{widget.DirectionIn, "Can I move my appointment to Friday?"}, {widget.DirectionOut, "Yes, Friday at 10 works. See you then."}}},
		{widget: "Shop", name: "Lena Vogt", email: "lena.vogt@example.com", address: "203.0.113.77", userAgent: safari,
			page: "https://shop.fernhill.example/cart", title: "Warenkorb", lang: "de", started: 20 * time.Hour, seen: 20 * time.Hour,
			ended: true, endedBy: "visitor", offline: true,
			messages: [][2]string{{widget.DirectionIn, "Liefert ihr auch nach Österreich?"}}},
	}
	at := func(d time.Duration) any { return store.TimeValue(s.now.Add(-d)) }
	for i, v := range visitors {
		var ended any
		if v.ended {
			ended = at(v.seen)
		}
		sid, err := tx.Insert(ctx, `INSERT INTO chat_widget_sessions (widget_id, token_hash, address, user_agent, page_url, page_title,
			referrer, language, name, email, phone, rating, rating_comment, offline, created_at, last_seen_at, ended_at, ended_by)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ids[v.widget], widget.HashToken(fmt.Sprintf("devseed-visitor-%d", i)), v.address, v.userAgent, v.page, v.title, v.from, v.lang,
			v.name, v.email, v.phone, v.rating, v.comment, boolInt(v.offline), at(v.started), at(v.seen), ended, v.endedBy)
		if err != nil {
			return "", fmt.Errorf("visitor %s: %w", v.name, err)
		}
		for j, m := range v.messages {
			author := v.name
			if m[0] == widget.DirectionOut {
				author = "Ben Hartmann"
			}
			if _, err := tx.Exec(ctx, `INSERT INTO chat_widget_messages (session_id, direction, author_name, body, created_at) VALUES (?, ?, ?, ?, ?)`,
				sid, m[0], author, m[1], at(v.started-time.Duration(j)*time.Minute)); err != nil {
				return "", err
			}
		}
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.live_chat_seeded", TargetType: "chat_widget",
		Details: map[string]any{"widgets": len(ids), "visitors": len(visitors)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d widgets, %d visitors", len(ids), len(visitors)), nil
}
