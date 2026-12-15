package calling

import (
	"context"
	"database/sql"
	"errors"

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
	ErrSiteCountryMixed      = conflict("site_country_mixed")
)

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

// CheckSiteCountry checks the country a site is saved with (siteID 0 for a
// new one) and returns it as it is stored: "" for the server's. Another
// country than the server's needs a department with an emergency line of
// its own, the same country on every other site of that department, and
// no internal number or dial code that would read as one of its
// emergency numbers (the refusal names them). The sites of a department
// share one country, because they share its emergency line.
func CheckSiteCountry(ctx context.Context, tx *store.Tx, siteID int64, department *int64, country string) (string, error) {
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
	if department != nil {
		var n int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM sites WHERE department_id = ? AND id <> ? AND country <> ?`,
			*department, siteID, country).Scan(&n); err != nil {
			return "", err
		}
		if n > 0 {
			return "", ErrSiteCountryMixed
		}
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
	if err := lockNumbering(ctx, tx); err != nil {
		return "", err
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
}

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
		e.Numbers = []string{}
		if p, err := numbering.Get(e.Country); err == nil {
			e.Numbers = append(e.Numbers, p.EmergencyPlan.Numbers...)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
