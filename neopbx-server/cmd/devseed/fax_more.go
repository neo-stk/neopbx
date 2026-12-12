package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// envFaxMore asks the fax step for more faxes: a second box for Ben Schulz
// (the Support department's) and faxes of several pages in both of his
// boxes, received and sent, read and unread, failed and waiting. The web
// caller's fax pages are judged on them. Off by default, so the contract
// goldens and browser tests keep the seed they were recorded against.
const envFaxMore = "DEVSEED_FAX_MORE"

// textPDF draws a fax whose every page is text: the first line of each
// page large, the rest in the body size.
func textPDF(pages []string) ([]byte, error) {
	var b bytes.Buffer
	w := document.NewPDF(&b)
	for _, text := range pages {
		p, err := document.Cover(text, document.FineYRes)
		if err != nil {
			return nil, err
		}
		if err := w.AddPage(p); err != nil {
			return nil, err
		}
	}
	if err := w.Close("Fax", time.Time{}); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// letterPages makes n pages of a letter with a title on the first.
func letterPages(title, from string, n int) []string {
	body := []string{
		"Thank you for your order. We confirm the items and dates below and ask you to check them before Friday.",
		"Item 1: desk phone, 12 pieces, delivered to the side entrance.\nItem 2: analogue adapter, 2 pieces.\nItem 3: headset, 6 pieces.",
		"Payment within 14 days without deduction. Please quote the order number on every payment.",
		"If anything is missing or damaged, call us on 030 23125 990 or send a fax to 030 23125 991.",
		"Kind regards",
	}
	pages := make([]string, n)
	for i := range n {
		head := title
		if i > 0 {
			head = fmt.Sprintf("%s, page %d", title, i+1)
		}
		text := head + "\n\n" + from + "\n\n"
		for j, line := range body {
			if i > 0 && j == 0 {
				continue
			}
			text += line + "\n\n"
		}
		pages[i] = text
	}
	return pages
}

// seedFaxMore adds the second box and the extra faxes; benBox is Ben's own.
func seedFaxMore(ctx context.Context, s *seeder, tx *store.Tx, benBox fax.Box, benBoxID, ben int64) (int, error) {
	if os.Getenv(envFaxMore) != "1" {
		return 0, nil
	}
	support := fax.Box{DepartmentID: s.departments["Support"], Name: "Support fax", Kind: fax.KindDepartment, Number: "886",
		FaxNumber: "+493023125007", Header: "Fernhill IT Support", MailMembers: false}
	supportID, err := fax.CreateBox(ctx, tx, support, s.now)
	if err != nil {
		return 0, err
	}
	type extra struct {
		box                      int64
		dept                     int64
		direction, status        string
		remote, name, station    string
		subject, errCode, detail string
		ago                      time.Duration
		read, cover              bool
		attempts, maxAttempts    int
		pages                    []string
	}
	mine, team := benBoxID, supportID
	md, td := benBox.DepartmentID, support.DepartmentID
	faxes := []extra{
		{box: mine, dept: md, direction: "in", status: "received", remote: "+493023125996", name: "Praxis Dr. Albers", station: "+49 30 23125996",
			ago: 9 * time.Minute, pages: letterPages("Referral", "Praxis Dr. Albers, Gartenweg 4, Berlin", 3)},
		{box: mine, dept: md, direction: "in", status: "received", remote: "+493023125993", name: "Nordlicht Logistik", station: "+49 30 23125993",
			ago: 75 * time.Minute, pages: letterPages("Delivery note 2026-4471", "Nordlicht Logistik GmbH", 2)},
		{box: mine, dept: md, direction: "out", status: "sent", remote: "+493023125993", name: "Nordlicht Logistik", station: "+49 30 23125993",
			subject: "Order 2026-4471", ago: 26 * time.Hour, cover: true, attempts: 1, maxAttempts: 3,
			pages: append([]string{"Fax\n\nTo: Nordlicht Logistik, 030 23125 993\nFrom: Ben Schulz, Fernhill IT Support\nPages: 4\nSubject: Order 2026-4471\n\nPlease find the signed order attached."},
				letterPages("Order 2026-4471", "Fernhill IT, Support", 3)...)},
		{box: mine, dept: md, direction: "in", status: "received", remote: "+493023125993", name: "Nordlicht Logistik", station: "+49 30 23125993",
			ago: 50 * time.Hour, read: true, pages: letterPages("Quote 2026-338", "Nordlicht Logistik GmbH", 2)},
		{box: mine, dept: md, direction: "out", status: "sent", remote: "+493023125997", name: "Kanzlei Berger", station: "+49 30 23125997",
			subject: "Contract", ago: 3 * 24 * time.Hour, attempts: 2, maxAttempts: 3, pages: letterPages("Service contract", "Fernhill IT, Support", 5)},
		{box: team, dept: td, direction: "in", status: "received", remote: "+493023125997", name: "Kanzlei Berger", station: "+49 30 23125997",
			ago: 32 * time.Minute, pages: letterPages("Service contract, signed", "Kanzlei Berger, Lindenallee 12, Berlin", 7)},
		{box: team, dept: td, direction: "in", status: "received", remote: "+493023125998", station: "+49 30 23125998",
			ago: 28 * time.Hour, read: true, pages: letterPages("Repair order", "Hausverwaltung Ostkreuz", 1)},
		{box: team, dept: td, direction: "out", status: "sent", remote: "+493023125991", name: "Praxis Dr. Albers", station: "+49 30 23125991",
			subject: "Maintenance", ago: 4 * 24 * time.Hour, attempts: 1, maxAttempts: 3, pages: letterPages("Maintenance report", "Fernhill IT, Support", 2)},
	}
	for _, f := range faxes {
		pdf, err := textPDF(f.pages)
		if err != nil {
			return 0, err
		}
		token, err := writeFaxFile(pdf, nil)
		if err != nil {
			return 0, err
		}
		at := s.now.Add(-f.ago).Truncate(time.Second)
		var readAt, sentBy any
		if f.read {
			readAt = store.TimeValue(at.Add(time.Hour))
		}
		if f.direction == "out" {
			sentBy = ben
		}
		maxAttempts := max(f.maxAttempts, 1)
		if _, err := tx.Exec(ctx, `INSERT INTO faxes (box_id, department_id, direction, status, remote_number, remote_name, remote_station_id,
			subject, pages, rate_bps, ecm, t38, error, detail, call_id, file, file_bytes, cover, attempts, max_attempts, next_attempt_at,
			sent_by, read_at, created_at, started_at, finished_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 14400, 1, 1, ?, ?, '', ?, ?, ?, ?, ?, NULL, ?, ?, ?, ?, ?)`,
			f.box, f.dept, f.direction, f.status, f.remote, f.name, f.station, f.subject, len(f.pages), f.errCode, f.detail,
			token, len(pdf), boolInt(f.cover), f.attempts, maxAttempts, sentBy, readAt,
			store.TimeValue(at), store.TimeValue(at), store.TimeValue(at.Add(time.Duration(len(f.pages))*40*time.Second))); err != nil {
			return 0, err
		}
	}
	return len(faxes), nil
}
