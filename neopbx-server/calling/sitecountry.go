package calling

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// A site can have its own country (P156): the emergency numbers of that
// country, in all their forms, are emergency numbers for the site's
// devices, and its phones play that country's tones. The rest of the
// number plan stays the server's. The site's emergency calls leave
// through its department's own emergency line, so a site gets another
// country only when its department has one; the line has to reach that
// country's emergency services.

// The refusals of a site's country.
var (
	ErrSiteCountryUnknown    = invalid("site_country_unknown")
	ErrSiteCountryDepartment = conflict("site_country_department")
	// ErrSiteCountryMove: a site moved into a department takes the
	// country of that department's sites; another one is set in a save
	// of its own (P156b).
	ErrSiteCountryMove = conflict("site_country_move")
)

// SiteCountryOf is a site's country as it is saved: the code in capitals,
// "" for the server's own (P156).
func SiteCountryOf(ctx context.Context, q store.Querier, country string) (string, error) {
	server, err := Plan(ctx, q)
	if err != nil {
		return "", err
	}
	if country == "" || strings.EqualFold(country, server.Country) {
		return "", nil
	}
	plan, err := numbering.Get(country)
	if err != nil {
		return "", ErrSiteCountryUnknown
	}
	return plan.Country, nil
}

// EmergencyNumbersLost lists the emergency numbers a site's phones no
// longer have when its country changes from one to the other ("" is the
// server's): the old country's numbers the new one lacks.
func EmergencyNumbersLost(ctx context.Context, q store.Querier, from, to string) ([]string, error) {
	numbers := func(c string) ([]string, error) {
		if c == "" {
			p, err := Plan(ctx, q)
			if err != nil {
				return nil, err
			}
			return p.EmergencyPlan.Numbers, nil
		}
		p, err := numbering.Get(c)
		if err != nil {
			return nil, err
		}
		return p.EmergencyPlan.Numbers, nil
	}
	before, err := numbers(from)
	if err != nil {
		return nil, err
	}
	after, err := numbers(to)
	if err != nil {
		return nil, err
	}
	lost := []string{}
	for _, n := range before {
		if !slices.Contains(after, n) {
			lost = append(lost, n)
		}
	}
	return lost, nil
}

// SiteCountries lists the countries of the sites that have their own, by
// code. The server's can be among them.
func SiteCountries(ctx context.Context, q store.Querier) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT country FROM sites WHERE country <> '' ORDER BY country`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CheckSiteCountry checks the country the sites of a department are saved
// with and returns it as it is stored: "" for the server's. Every site of
// a department has its department's country or none, because they share
// its emergency line (P156a): the save sets them together. Another
// country than the server's needs a department with an emergency line of
// its own and no internal number or dial code that would read as one of
// its emergency numbers (the refusal names them). The checks run under
// the numbering lock.
func CheckSiteCountry(ctx context.Context, tx *store.Tx, department *int64, country string) (string, error) {
	if err := lockNumbering(ctx, tx); err != nil {
		return "", err
	}
	server, err := Plan(ctx, tx)
	if err != nil {
		return "", err
	}
	if country == server.Country {
		country = ""
	}
	if country != "" {
		plan, err := numbering.Get(country)
		if err != nil {
			return "", ErrSiteCountryUnknown
		}
		country = plan.Country
	}
	if country == "" {
		return "", nil
	}
	if department == nil {
		return "", ErrSiteCountryDepartment
	}
	var trunk sql.NullInt64
	err = tx.QueryRow(ctx, `SELECT trunk_id FROM department_emergency WHERE department_id = ?`, *department).Scan(&trunk)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if !trunk.Valid {
		return "", ErrSiteCountryDepartment
	}
	before, err := newNumberReader(ctx, tx, server, nil)
	if err != nil {
		return "", err
	}
	after, err := numberReaderFor(server, append(countriesOf(before.plans), country), before.rules)
	if err != nil {
		return "", err
	}
	if err := newClashes(ctx, tx, before, after, "site_country_numbers_taken", nil, true); err != nil {
		return "", err
	}
	return country, nil
}

// DepartmentSiteCountry is the country the sites of a department have,
// "" for none or the server's.
func DepartmentSiteCountry(ctx context.Context, q store.Querier, department int64) (string, error) {
	var c string
	err := q.QueryRow(ctx, `SELECT COALESCE(MAX(country), '') FROM sites WHERE department_id = ?`, department).Scan(&c)
	return c, err
}

// SiteEmergency is a site with its own country (P156): its emergency
// numbers and the emergency line of its department.
type SiteEmergency struct {
	SiteID       int64    `json:"site_id,string"`
	Name         string   `json:"name"`
	Country      string   `json:"country"`
	Numbers      []string `json:"numbers"`
	DepartmentID *int64   `json:"department_id,string"`
	// TrunkID is the department's own emergency line, "" when it has none
	// any more: the site's emergency calls then take the server's lines,
	// which may not reach its country's emergency services.
	TrunkID string `json:"trunk_id"`
	// Unreached are the site's emergency numbers the server's country
	// does not share: without the department's line they reach nobody.
	Unreached []string `json:"unreached"`
	// Line is whether the department's line carries the site's emergency
	// calls: ok, none (it has none), off (off or no outside calls) or
	// down (its sign-in fails); lines.Reader.SiteLines fills it.
	Line string `json:"line"`
}

// The states of a site's emergency line (SiteEmergency.Line).
const (
	SiteLineOK   = "ok"
	SiteLineNone = "none"
	SiteLineOff  = "off"
	SiteLineDown = "down"
)

// SiteEmergencies lists the sites with another country than the server's,
// by name.
func SiteEmergencies(ctx context.Context, q store.Querier) ([]SiteEmergency, error) {
	server, err := Plan(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT s.id, s.name, s.country, s.department_id, de.trunk_id FROM sites s
		LEFT JOIN department_emergency de ON de.department_id = s.department_id
		WHERE s.country <> '' AND s.country <> ? ORDER BY lower(s.name), s.id`, server.Country)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SiteEmergency{}
	for rows.Next() {
		var e SiteEmergency
		var dept, trunk sql.NullInt64
		if err := rows.Scan(&e.SiteID, &e.Name, &e.Country, &dept, &trunk); err != nil {
			return nil, err
		}
		if dept.Valid {
			v := dept.Int64
			e.DepartmentID = &v
		}
		if trunk.Valid {
			e.TrunkID = idText(trunk.Int64)
		}
		e.Numbers, e.Unreached = []string{}, []string{}
		if p, err := numbering.Get(e.Country); err == nil {
			e.Numbers = append(e.Numbers, p.EmergencyPlan.Numbers...)
		}
		for _, n := range e.Numbers {
			if !slices.Contains(server.EmergencyPlan.Numbers, n) {
				e.Unreached = append(e.Unreached, n)
			}
		}
		e.Line = SiteLineOK
		if e.TrunkID == "" {
			e.Line = SiteLineNone
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
