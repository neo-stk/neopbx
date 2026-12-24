package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// drawFax is faxPDF; the tests keep what it drew, as they seed many times.
var drawFax = faxPDF

// faxPDF draws the pages of a seeded fax: a cover page with the text, and
// a page that looks like a letter. With tiff it also gives the pages as the
// TIFF a fax waiting to be sent keeps, nil otherwise.
func faxPDF(text string, letter, tiff bool) ([]byte, int, []byte, error) {
	cover, err := document.Cover(text, document.FineYRes)
	if err != nil {
		return nil, 0, nil, err
	}
	pages := []*document.Page{cover}
	if letter {
		p := document.NewPage(document.FaxWidth, document.A4Rows(document.FineYRes), document.FaxXRes, document.FineYRes)
		for line := 0; line < 40; line++ {
			y := 400 + line*40
			end := 1500 - (line%5)*120
			for x := 200; x < end; x++ {
				if (x/9)%7 != 0 {
					for dy := 0; dy < 14; dy++ {
						p.Set(x, y+dy)
					}
				}
			}
		}
		pages = append(pages, p)
	}
	var b bytes.Buffer
	w := document.NewPDF(&b)
	for _, p := range pages {
		if err := w.AddPage(p); err != nil {
			return nil, 0, nil, err
		}
	}
	if err := w.Close("Fax", time.Time{}); err != nil {
		return nil, 0, nil, err
	}
	var tif []byte
	if tiff {
		if tif, err = document.WriteTIFF(pages); err != nil {
			return nil, 0, nil, err
		}
	}
	return b.Bytes(), len(pages), tif, nil
}

// writeFaxFile keeps a seeded fax's PDF, and its TIFF when it has one, in
// the media folder as the server does.
func writeFaxFile(pdf, tif []byte) (string, error) {
	t := make([]byte, 16)
	_, _ = rand.Read(t)
	token := hex.EncodeToString(t)
	if mediaDir == "" {
		return token, nil
	}
	dir := filepath.Join(mediaDir, fax.Dir, token)
	if err := os.MkdirAll(dir, 0o2750); err != nil {
		return "", err
	}
	if tif != nil {
		if err := os.WriteFile(filepath.Join(dir, "fax.tif"), tif, 0o640); err != nil {
			return "", err
		}
	}
	return token, os.WriteFile(filepath.Join(dir, "fax.pdf"), pdf, 0o640)
}

// seedFax sets up the boxes the server made for the company and for Ben
// (fax.EnsureBoxes, as the server does at its start), adds a team's box,
// faxes received and sent, a DID that points at the office box and fax
// detection on the main number.
func seedFax(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	d := s.departments
	var accounts = map[string]int64{}
	for _, name := range []string{"e2e_owner", "e2e_manager", "e2e_user", "e2e_receptionist"} {
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE username = ?`, name).Scan(&id); err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		accounts[name] = id
	}
	// Every person with an extension and every department has a box the
	// server made; the company's becomes the office fax with a number of
	// its own, Ben's goes out under his number.
	if _, err := fax.EnsureBoxes(ctx, tx, s.now); err != nil {
		return "", err
	}
	var officeID, benID int64
	if err := tx.QueryRow(ctx, `SELECT id FROM fax_boxes WHERE automatic = 1 AND kind = 'department' AND department_id = ?`, d["Fernhill IT"]).Scan(&officeID); err != nil {
		return "", fmt.Errorf("the company's box: %w", err)
	}
	if err := tx.QueryRow(ctx, `SELECT id FROM fax_boxes WHERE automatic = 1 AND kind = 'user' AND extension_id = ?`, s.extensions["301"]).Scan(&benID); err != nil {
		return "", fmt.Errorf("ben's box: %w", err)
	}
	office, err := fax.GetBox(ctx, tx, officeID)
	if err != nil {
		return "", err
	}
	office.Rename("Office fax")
	office.Number, office.FaxNumber, office.Header, office.MailTo, office.MailMembers = "888", "+493023125009", "Fernhill IT", []string{"office@fernhill.example"}, false
	if err := fax.UpdateBox(ctx, tx, office, s.now); err != nil {
		return "", fmt.Errorf("the office box: %w", err)
	}
	benBox, err := fax.GetBox(ctx, tx, benID)
	if err != nil {
		return "", err
	}
	benBox.FaxNumber, benBox.Header = "+493023125004", "Fernhill IT Support"
	if err := fax.UpdateBox(ctx, tx, benBox, s.now); err != nil {
		return "", fmt.Errorf("ben's box: %w", err)
	}
	invoices, err := fax.CreateBox(ctx, tx, fax.Box{DepartmentID: d["Accounting"], Name: "Invoices", Kind: fax.KindShared, Number: "887",
		FaxNumber: "+493023125008", MemberIDs: []string{fmt.Sprint(accounts["e2e_manager"]), fmt.Sprint(accounts["e2e_owner"])}, MailMembers: true}, s.now)
	if err != nil {
		return "", fmt.Errorf("box Invoices: %w", err)
	}
	ids := []int64{officeID, benID, invoices}
	boxDepts := []int64{d["Fernhill IT"], benBox.DepartmentID, d["Accounting"]}
	// The office fax number points at the office box; the main number
	// listens for fax machines and sends them there too.
	var didID, mainID int64
	if err := tx.QueryRow(ctx, `SELECT id FROM dids WHERE number = ?`, "+493023125009").Scan(&didID); err != nil {
		return "", err
	}
	did, err := calling.GetDID(ctx, tx, didID)
	if err != nil {
		return "", err
	}
	did.Name = "Office fax"
	did.Destination = &calling.Destination{Kind: fax.NumberKind, ID: fmt.Sprint(ids[0])}
	if err := s.calling.UpdateDID(ctx, tx, did); err != nil {
		return "", err
	}
	if err := tx.QueryRow(ctx, `SELECT id FROM dids WHERE number = ?`, "+493023125000").Scan(&mainID); err != nil {
		return "", err
	}
	main, err := calling.GetDID(ctx, tx, mainID)
	if err != nil {
		return "", err
	}
	if office, err = fax.GetBox(ctx, tx, ids[0]); err != nil {
		return "", err
	}
	if err := fax.SetDetection(ctx, tx, main, office, s.now); err != nil {
		return "", err
	}

	type seeded struct {
		box                         int
		direction, status           string
		remote, name, station, subj string
		errCode, detail             string
		ago                         time.Duration
		read, cover, letter, t38    bool
		attempts, maxAttempts, rate int
		// done is the pages that went out of a fax that failed or was
		// cancelled; a fax sent or received has all of them.
		done   int
		sentBy string
		text   string
	}
	faxes := []seeded{
		{box: 0, direction: "in", status: "received", remote: "+493023125993", station: "+49 30 23125993", ago: 20 * time.Minute, letter: true, t38: true, rate: 14400,
			text: "Delivery note\n\nNordlicht Logistik GmbH\nOrder 2026-4471: 12 desk phones, 2 analogue adapters\nDelivery on Monday between 9 and 12"},
		{box: 0, direction: "in", status: "received", remote: "+493023125991", station: "+49 30 23125991", ago: 26 * time.Hour, read: true, letter: true, rate: 9600,
			text: "Order confirmation\n\nPraxis Dr. Albers\nWe confirm the maintenance appointment on Thursday at 14:00."},
		{box: 0, direction: "in", status: "received", remote: "", ago: 3 * 24 * time.Hour, read: true, errCode: "incomplete", detail: "HANGUP", rate: 7200,
			text: "Price list\n\nPage 1 of 3"},
		{box: 0, direction: "in", status: "failed", remote: "+493023125994", ago: 4 * 24 * time.Hour, errCode: "no_pages", detail: "NO_FAX",
			text: ""},
		{box: 1, direction: "out", status: "sent", remote: "03023125993", name: "Nordlicht Logistik", subj: "Delivery address", ago: 2 * time.Hour, cover: true, letter: true,
			attempts: 1, maxAttempts: 3, rate: 14400, t38: true, sentBy: "e2e_user", station: "+49 30 23125993",
			text: "Fax\n\nTo: Nordlicht Logistik 03023125993\nFrom: Ben Schulz Support\nPages: 2\nSubject: Delivery address\n\nPlease deliver to the side entrance."},
		{box: 1, direction: "out", status: "failed", remote: "03023125995", name: "Hotel am See", subj: "Room booking", ago: 5 * time.Hour, cover: true,
			attempts: 3, maxAttempts: 3, errCode: "busy", detail: "BUSY", sentBy: "e2e_user",
			text: "Fax\n\nTo: Hotel am See 03023125995\nFrom: Ben Schulz Support\nPages: 1\nSubject: Room booking"},
		{box: 1, direction: "out", status: "queued", remote: "03023125990", name: "Caller from Berlin", ago: 3 * time.Minute, letter: true,
			attempts: 1, maxAttempts: 3, errCode: "no_answer", detail: "NO_ANSWER", sentBy: "e2e_user",
			text: "Quote 2026-118\n\nFernhill IT Support"},
		// A fax that waits for its first try, one stopped mid-page, one whose
		// line dropped and one to a number that is no fax machine
		// (docs/fax.md, Progress).
		{box: 1, direction: "out", status: "queued", remote: "03023125997", name: "Stadtwerke", subj: "Meter reading", ago: time.Minute,
			attempts: 0, maxAttempts: 3, sentBy: "e2e_user", text: "Meter reading\n\nFernhill IT, building B"},
		{box: 1, direction: "out", status: "cancelled", remote: "03023125996", name: "Druckerei Weber", subj: "Proof", ago: 7 * time.Hour,
			attempts: 1, maxAttempts: 3, done: 1, rate: 14400, sentBy: "e2e_user", letter: true,
			text: "Proof for the new letterhead\n\nPlease check the colours"},
		{box: 0, direction: "out", status: "failed", remote: "03023125998", name: "Archive service", subj: "Contracts", ago: 30 * time.Hour,
			// Sent by the front desk, who may send from the office box (P107), so Send again goes through
			attempts: 3, maxAttempts: 3, done: 1, rate: 9600, errCode: "line_dropped", detail: "The call dropped prematurely", sentBy: "e2e_receptionist", letter: true,
			text: "Contracts 2026\n\nFernhill IT"},
		{box: 1, direction: "out", status: "failed", remote: "03023125999", name: "Reception", subj: "Visitor list", ago: 2 * 24 * time.Hour,
			attempts: 1, maxAttempts: 3, errCode: "not_a_fax", detail: "Timed out waiting for initial communication", sentBy: "e2e_user",
			text: "Visitor list\n\nMonday 9:00"},
		{box: 2, direction: "in", status: "received", remote: "+493023125992", station: "+49 30 23125992", ago: 50 * time.Minute, letter: true, rate: 14400,
			text: "Invoice 2026-0912\n\nBüro Krause\nAmount due within 14 days"},
	}
	for _, f := range faxes {
		at := s.now.Add(-f.ago).Truncate(time.Second)
		var token string
		var size, pages int
		if f.text != "" {
			// A sent fax that did not go out yet keeps its pages to send.
			pdf, n, tif, err := drawFax(f.text, f.letter, f.direction == "out" && f.status != "sent")
			if err != nil {
				return "", err
			}
			if token, err = writeFaxFile(pdf, tif); err != nil {
				return "", err
			}
			size, pages = len(pdf), n
		}
		done := f.done
		if f.status == "sent" || f.status == "received" {
			done = pages
		}
		var readAt, finished, next any
		if f.read {
			readAt = store.TimeValue(at.Add(time.Hour))
		}
		if f.status != "queued" {
			finished = store.TimeValue(at.Add(90 * time.Second))
		} else {
			next = store.TimeValue(s.now.Add(2 * time.Minute))
		}
		var sentBy any
		if f.sentBy != "" {
			sentBy = accounts[f.sentBy]
		}
		maxAttempts := f.maxAttempts
		if maxAttempts == 0 {
			maxAttempts = 1
		}
		if _, err := tx.Exec(ctx, `INSERT INTO faxes (box_id, department_id, direction, status, remote_number, remote_name, remote_station_id,
			subject, pages, pages_done, rate_bps, ecm, t38, error, detail, call_id, file, file_bytes, cover, attempts, max_attempts, next_attempt_at,
			sent_by, read_at, created_at, started_at, finished_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ids[f.box], boxDepts[f.box], f.direction, f.status, f.remote, f.name, f.station, f.subj, pages, done, f.rate, boolInt(f.t38),
			f.errCode, f.detail, token, size, boolInt(f.cover), f.attempts, maxAttempts, next, sentBy, readAt,
			store.TimeValue(at), store.TimeValue(at), finished); err != nil {
			return "", err
		}
	}
	more, err := seedFaxMore(ctx, s, tx, benBox, benID, accounts["e2e_user"])
	if err != nil {
		return "", fmt.Errorf("more faxes: %w", err)
	}
	var boxes int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM fax_boxes`).Scan(&boxes); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.fax_seeded", TargetType: "fax_box",
		Details: map[string]any{"boxes": boxes, "faxes": len(faxes) + more}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d fax boxes with %d faxes, the office fax number and fax detection on the main number", boxes, len(faxes)+more), nil
}
