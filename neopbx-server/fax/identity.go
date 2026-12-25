package fax

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// identity is what a fax goes out as: the caller ID, the station ID of
// the fax protocol and the line printed at the top of each page. A box's
// own values win; the rest is worked out when the fax is sent, so a
// changed number or company name is followed.
type identity struct {
	CallerID, StationID, Header string
	// BoxNumber: CallerID is a number of the box, not the sender's.
	BoxNumber bool
}

// sendIdentity works out what a fax from box b sent by account goes out
// as:
//   - the number: the box's fax number, else the entered number whose
//     faxes land in the box (its destination or its fax detection), else
//     the sender's number: the entered number that leads to their
//     extension, else their extension's outbound caller ID. Empty when
//     none of these is a number, and the engine then sends what the
//     extension's calls send;
//   - the station ID: the box's, else that number;
//   - the header: the box's, else the company's name (companyName).
func sendIdentity(ctx context.Context, q store.Querier, b Box, accountID int64) (identity, error) {
	id := identity{CallerID: b.FaxNumber, StationID: b.StationID, Header: b.Header, BoxNumber: b.FaxNumber != ""}
	if id.CallerID == "" {
		n, err := boxNumber(ctx, q, b.ID)
		if err != nil {
			return id, err
		}
		id.BoxNumber = n != ""
		if n == "" {
			if n, err = personNumber(ctx, q, accountID); err != nil {
				return id, err
			}
		}
		id.CallerID = n
	}
	if id.StationID == "" && reStationID.MatchString(id.CallerID) {
		id.StationID = id.CallerID
	}
	if id.Header == "" {
		name, err := companyName(ctx, q, b.DepartmentID)
		if err != nil {
			return id, err
		}
		id.Header = headerText(name)
	}
	return id, nil
}

// boxNumber is the entered number whose faxes arrive in the box: one that
// points at it, else one whose fax detection sends to it; the lowest
// number of them, "" for none.
func boxNumber(ctx context.Context, q store.Querier, box int64) (string, error) {
	var n string
	err := q.QueryRow(ctx, `SELECT d.number FROM dids d
		WHERE (d.destination_kind = 'fax' AND d.destination_id = ?) OR d.id IN (SELECT x.did_id FROM fax_detection x WHERE x.box_id = ?)
		ORDER BY CASE WHEN d.destination_kind = 'fax' THEN 0 ELSE 1 END, d.number LIMIT 1`, idText(box), box).Scan(&n)
	if isNoRows(err) {
		return "", nil
	}
	return n, err
}

// personNumber is a person's number: the entered number that leads
// straight to their extension (the lowest of them), else the outbound
// caller ID of their extension. "" for a person without an extension or
// either.
func personNumber(ctx context.Context, q store.Querier, accountID int64) (string, error) {
	ext, err := senderExtension(ctx, q, accountID)
	if err != nil {
		if errors.Is(err, ErrNoExtension) {
			return "", nil
		}
		return "", err
	}
	var n string
	err = q.QueryRow(ctx, `SELECT number FROM dids WHERE destination_kind = 'extension' AND destination_id = ? ORDER BY number LIMIT 1`,
		idText(ext.ID)).Scan(&n)
	if err == nil {
		return n, nil
	}
	if !isNoRows(err) {
		return "", err
	}
	if numbering.ValidE164(ext.OutboundCallerID) {
		return ext.OutboundCallerID, nil
	}
	return "", nil
}

// companyName is the name of the company a box belongs to: in
// multi-company mode its department, which is a company there; else the
// default department, which carries the company's name.
func companyName(ctx context.Context, q store.Querier, department int64) (string, error) {
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return "", err
	}
	if !multi {
		if department, err = access.DefaultDepartment(ctx, q); err != nil {
			return "", err
		}
	}
	var name string
	err = q.QueryRow(ctx, `SELECT name FROM departments WHERE id = ?`, department).Scan(&name)
	if isNoRows(err) {
		return "", nil
	}
	return name, err
}

// headerText makes a name fit the page header: plain ASCII letters,
// digits and signs (fax machines print no other), at most 50 of them.
// Letters with marks lose them, a few others are spelled out.
func headerText(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case r >= 0x20 && r <= 0x7e:
			b.WriteRune(r)
		case r == 'ß':
			b.WriteString("ss")
		case r == 'æ', r == 'Æ', r == 'œ', r == 'Œ':
			b.WriteString(map[rune]string{'æ': "ae", 'Æ': "AE", 'œ': "oe", 'Œ': "OE"}[r])
		case r == 'ø':
			b.WriteRune('o')
		case r == 'Ø':
			b.WriteRune('O')
		case unicode.IsSpace(r):
			b.WriteRune(' ')
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if len(out) > 50 {
		out = strings.TrimSpace(out[:50])
	}
	return out
}
