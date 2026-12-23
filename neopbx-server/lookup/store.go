package lookup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The tables: lookup_providers holds a provider with its mapping as JSON
// and its secret sealed; lookup_provider_departments says which
// departments use it, lookup_provider_oauth how the server signs in with
// OAuth 2 (oauth.go).

// Store errors.
var (
	ErrNotFound    = errors.New("lookup: no such provider")
	ErrNameTaken   = errors.New("lookup: another provider has this name")
	ErrDepartments = errors.New("lookup: a department does not exist")
	ErrOrder       = errors.New("lookup: the order must name every provider once")
)

const providerColumns = `id, name, template, enabled, position, base_url, auth_kind, auth_header, auth_query, auth_username,
	secret, allowed_networks, timeout_ms, cache_seconds, log_calls, mapping, created_at, updated_at, search_limit, send_sentiment`

func scanProvider(s interface{ Scan(...any) error }) (Provider, error) {
	var p Provider
	var nets, mapping string
	var enabled, logCalls, sentiment int
	err := s.Scan(&p.ID, &p.Name, &p.Template, &enabled, &p.Position, &p.BaseURL, &p.AuthKind, &p.AuthHeader, &p.AuthQuery,
		&p.AuthUsername, &p.SealedSecret, &nets, &p.TimeoutMS, &p.CacheSeconds, &logCalls, &mapping, &p.CreatedAt, &p.UpdatedAt, &p.SearchLimit, &sentiment)
	if err != nil {
		return p, err
	}
	p.Enabled, p.LogCalls, p.SendSentiment = enabled != 0, logCalls != 0, sentiment != 0
	p.AllowedNetworks = []string{}
	if nets != "" {
		p.AllowedNetworks = strings.Split(nets, ",")
	}
	if err := json.Unmarshal([]byte(mapping), &p.Mapping); err != nil {
		return p, fmt.Errorf("lookup: provider %d: mapping: %w", p.ID, err)
	}
	if p.Mapping.Contact.Numbers == nil && p.Template == TemplateNeoDesk {
		// Stored before contacts had numbers: NeoDesk always sent one
		p.Mapping.Contact.Numbers = []string{"phone"}
	}
	return p, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// List lists the providers in their order.
func List(ctx context.Context, q store.Querier, limit, offset int) ([]Provider, int, error) {
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM lookup_providers`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT `+providerColumns+` FROM lookup_providers ORDER BY position, id LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	var out []Provider
	for rows.Next() {
		p, err := scanProvider(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if err := loadOAuth(ctx, q, out); err != nil {
		return nil, 0, err
	}
	return out, total, loadDepartments(ctx, q, out)
}

// All lists every provider in its order.
func All(ctx context.Context, q store.Querier) ([]Provider, error) {
	list, _, err := List(ctx, q, 10000, 0)
	return list, err
}

func loadDepartments(ctx context.Context, q store.Querier, list []Provider) error {
	if len(list) == 0 {
		return nil
	}
	index := map[int64]int{}
	for i := range list {
		index[list[i].ID] = i
		list[i].Departments = []int64{}
	}
	rows, err := q.Query(ctx, `SELECT provider_id, department_id FROM lookup_provider_departments ORDER BY provider_id, department_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p, d int64
		if err := rows.Scan(&p, &d); err != nil {
			return err
		}
		if i, ok := index[p]; ok {
			list[i].Departments = append(list[i].Departments, d)
		}
	}
	return rows.Err()
}

// Get reads one provider.
func Get(ctx context.Context, q store.Querier, id int64) (Provider, error) {
	p, err := scanProvider(q.QueryRow(ctx, `SELECT `+providerColumns+` FROM lookup_providers WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Provider{}, ErrNotFound
	}
	if err != nil {
		return Provider{}, err
	}
	list := []Provider{p}
	if err := loadOAuth(ctx, q, list); err != nil {
		return Provider{}, err
	}
	if err := loadDepartments(ctx, q, list); err != nil {
		return Provider{}, err
	}
	return list[0], nil
}

func checkName(ctx context.Context, tx *store.Tx, name string, id int64) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM lookup_providers WHERE lower(name) = lower(?) AND id <> ?`, name, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrNameTaken
	}
	return nil
}

func init() {
	// A provider that names no department serves every one, so the last one
	// it names switches it off as it goes: nobody chose to send it the
	// numbers, or the mood scores, of the others.
	access.RegisterDepartmentCleanup(func(ctx context.Context, tx *store.Tx, department int64) error {
		rows, err := tx.Query(ctx, `SELECT p.id, p.name FROM lookup_providers p JOIN lookup_provider_departments d ON d.provider_id = p.id
			WHERE p.enabled = 1 AND d.department_id = ?
			AND NOT EXISTS (SELECT 1 FROM lookup_provider_departments o WHERE o.provider_id = p.id AND o.department_id <> d.department_id) ORDER BY p.id`, department)
		if err != nil {
			return err
		}
		names := map[int64]string{}
		for rows.Next() {
			var id int64
			var name string
			if err := rows.Scan(&id, &name); err != nil {
				rows.Close()
				return err
			}
			names[id] = name
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range slices.Sorted(maps.Keys(names)) {
			if _, err := tx.Exec(ctx, `UPDATE lookup_providers SET enabled = 0 WHERE id = ?`, id); err != nil {
				return err
			}
			if err := auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "lookup_provider.updated",
				TargetType: "lookup_provider", TargetID: strconv.FormatInt(id, 10),
				Details: map[string]any{"name": names[id], "changed": []string{"department_ids", "enabled"}, "reason": "last_department_deleted"}}); err != nil {
				return err
			}
		}
		return nil
	})
}

func setDepartments(ctx context.Context, tx *store.Tx, id int64, depts []int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM lookup_provider_departments WHERE provider_id = ?`, id); err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, d := range depts {
		if seen[d] {
			continue
		}
		seen[d] = true
		var n int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM departments WHERE id = ?`, d).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrDepartments
		}
		if _, err := tx.Exec(ctx, `INSERT INTO lookup_provider_departments (provider_id, department_id) VALUES (?, ?)`, id, d); err != nil {
			return err
		}
	}
	return nil
}

// Create adds a provider at the end of the order.
func Create(ctx context.Context, tx *store.Tx, p Provider, now time.Time) (int64, error) {
	p.Name = strings.TrimSpace(p.Name)
	if err := checkName(ctx, tx, p.Name, 0); err != nil {
		return 0, err
	}
	mapping, err := json.Marshal(p.Mapping)
	if err != nil {
		return 0, err
	}
	if p.SearchLimit == 0 {
		p.SearchLimit = DefaultSearchLimit
	}
	var last sql.NullInt64
	if err := tx.QueryRow(ctx, `SELECT MAX(position) FROM lookup_providers`).Scan(&last); err != nil {
		return 0, err
	}
	pos := 0
	if last.Valid {
		pos = int(last.Int64) + 1
	}
	id, err := tx.Insert(ctx, `INSERT INTO lookup_providers (name, template, enabled, position, base_url, auth_kind, auth_header,
		auth_query, auth_username, secret, allowed_networks, timeout_ms, cache_seconds, log_calls, mapping, created_at, updated_at, search_limit, send_sentiment)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, p.Template, boolInt(p.Enabled), pos, strings.TrimSpace(p.BaseURL), p.AuthKind, p.AuthHeader, p.AuthQuery,
		p.AuthUsername, p.SealedSecret, strings.Join(p.AllowedNetworks, ","), p.TimeoutMS, p.CacheSeconds, boolInt(p.LogCalls),
		string(mapping), store.TimeValue(now), store.TimeValue(now), p.SearchLimit, boolInt(p.SendSentiment))
	if err != nil {
		return 0, err
	}
	p.ID = id
	if err := saveOAuth(ctx, tx, Provider{}, p, now); err != nil {
		return 0, err
	}
	return id, setDepartments(ctx, tx, id, p.Departments)
}

// Update saves a provider's settings, its secret and its departments. It
// answers the sign-in the change ends, for Revoke once the transaction is
// through.
func Update(ctx context.Context, tx *store.Tx, p Provider, now time.Time) (Ended, error) {
	p.Name = strings.TrimSpace(p.Name)
	if err := checkName(ctx, tx, p.Name, p.ID); err != nil {
		return Ended{}, err
	}
	mapping, err := json.Marshal(p.Mapping)
	if err != nil {
		return Ended{}, err
	}
	if err := lockOAuth(ctx, tx, p.ID); err != nil {
		return Ended{}, err
	}
	old, err := Get(ctx, tx, p.ID)
	if err != nil {
		return Ended{}, err
	}
	if err := saveOAuth(ctx, tx, old, p, now); err != nil {
		return Ended{}, err
	}
	res, err := tx.Exec(ctx, `UPDATE lookup_providers SET name = ?, template = ?, enabled = ?, base_url = ?, auth_kind = ?,
		auth_header = ?, auth_query = ?, auth_username = ?, secret = ?, allowed_networks = ?, timeout_ms = ?, cache_seconds = ?,
		log_calls = ?, mapping = ?, search_limit = ?, send_sentiment = ?, updated_at = ? WHERE id = ?`,
		p.Name, p.Template, boolInt(p.Enabled), strings.TrimSpace(p.BaseURL), p.AuthKind, p.AuthHeader, p.AuthQuery,
		p.AuthUsername, p.SealedSecret, strings.Join(p.AllowedNetworks, ","), p.TimeoutMS, p.CacheSeconds, boolInt(p.LogCalls),
		string(mapping), p.SearchLimit, boolInt(p.SendSentiment), store.TimeValue(now), p.ID)
	if err != nil {
		return Ended{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Ended{}, ErrNotFound
	}
	return endOf(old, p), setDepartments(ctx, tx, p.ID, p.Departments)
}

// Delete removes a provider and answers the sign-in that ends with it, for
// Revoke.
func Delete(ctx context.Context, tx *store.Tx, id int64) (Ended, error) {
	if err := lockOAuth(ctx, tx, id); err != nil {
		return Ended{}, err
	}
	old, err := Get(ctx, tx, id)
	if err != nil {
		return Ended{}, err
	}
	return endOf(old, Provider{}), remove(ctx, tx, id)
}

func remove(ctx context.Context, tx *store.Tx, id int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM lookup_provider_oauth WHERE provider_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM lookup_provider_departments WHERE provider_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.Exec(ctx, `DELETE FROM lookup_providers WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetOrder puts the providers in the order of ids, which must name each
// provider once.
func SetOrder(ctx context.Context, tx *store.Tx, ids []int64, now time.Time) error {
	var have []int64
	rows, err := tx.Query(ctx, `SELECT id FROM lookup_providers ORDER BY id`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		have = append(have, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	want := slices.Clone(ids)
	slices.Sort(want)
	if !slices.Equal(want, have) {
		return ErrOrder
	}
	for i, id := range ids {
		if _, err := tx.Exec(ctx, `UPDATE lookup_providers SET position = ?, updated_at = ? WHERE id = ?`, i, store.TimeValue(now), id); err != nil {
			return err
		}
	}
	return nil
}
