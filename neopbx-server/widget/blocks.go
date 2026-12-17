package widget

import (
	"context"
	"database/sql"
	"errors"
	"net/netip"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Block is an address blocked from the live chat widgets of one department.
type Block struct {
	ID            string      `json:"id"`
	DepartmentID  string      `json:"department_id"`
	Address       string      `json:"address"`
	Reason        string      `json:"reason"`
	CreatedByID   *string     `json:"created_by_id"`
	CreatedByName string      `json:"created_by_name"`
	CreatedAt     httpx.Time  `json:"created_at"`
	ExpiresAt     *httpx.Time `json:"expires_at"`
}

// NewBlock is what CreateBlock stores.
type NewBlock struct {
	DepartmentID  int64
	Address       string
	Reason        string
	CreatedByID   int64
	CreatedByName string
	ExpiresAt     time.Time
}

// BlockFilter narrows a list of blocks.
type BlockFilter struct {
	DepartmentID int64
}

// BlockAddress normalises an address for a department widget block: IPv4 in
// canonical form, IPv6 as its /64 prefix, matching how widget limits and
// automatic attack-protection blocks group IPv6 hosts.
func BlockAddress(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	if p, err := netip.ParsePrefix(s); err == nil {
		a := p.Addr().Unmap().WithZone("")
		if a.Is6() && p.Bits() == 64 {
			q, _ := a.Prefix(64)
			return q.String(), true
		}
		return "", false
	}
	var a netip.Addr
	if ap, err := netip.ParseAddrPort(s); err == nil {
		a = ap.Addr()
	} else {
		var err error
		a, err = netip.ParseAddr(strings.Trim(s, "[]"))
		if err != nil {
			return "", false
		}
	}
	a = a.Unmap().WithZone("")
	if a.Is4() {
		return a.String(), true
	}
	p, _ := a.Prefix(64)
	return p.String(), true
}

const blockColumns = `id, department_id, address, reason, created_by, created_by_name, created_at, expires_at`

func scanBlock(sc interface{ Scan(...any) error }) (Block, error) {
	var b Block
	var id, dept int64
	var createdBy sql.NullInt64
	var expires httpx.Time
	err := sc.Scan(&id, &dept, &b.Address, &b.Reason, &createdBy, &b.CreatedByName, &b.CreatedAt, &expires)
	if err != nil {
		return b, err
	}
	b.ID, b.DepartmentID = idText(id), idText(dept)
	if createdBy.Valid {
		v := idText(createdBy.Int64)
		b.CreatedByID = &v
	}
	if !expires.IsZero() {
		t := expires
		b.ExpiresAt = &t
	}
	return b, nil
}

// GetBlock reads one department block by id.
func GetBlock(ctx context.Context, q store.Querier, id int64) (Block, error) {
	b, err := scanBlock(q.QueryRow(ctx, `SELECT `+blockColumns+` FROM chat_widget_blocks WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrBlockNotFound
	}
	return b, err
}

// CreateBlock stores a department widget block. An expired block for the same
// department and address is replaced; an active one is refused with
// ErrBlockExists.
func CreateBlock(ctx context.Context, tx *store.Tx, now time.Time, n NewBlock) (Block, error) {
	addr, ok := BlockAddress(n.Address)
	if !ok || n.DepartmentID <= 0 {
		return Block{}, ErrBlockInvalid
	}
	reason := oneLine(n.Reason)
	if runes(reason) > 200 {
		return Block{}, ErrBlockInvalid
	}
	if n.ExpiresAt.IsZero() || !n.ExpiresAt.After(now) {
		return Block{}, ErrBlockInvalid
	}
	existing, err := scanBlock(tx.QueryRow(ctx, `SELECT `+blockColumns+` FROM chat_widget_blocks WHERE department_id = ? AND address = ?`,
		n.DepartmentID, addr))
	if err == nil {
		if existing.ExpiresAt == nil || existing.ExpiresAt.Time.After(now) {
			return Block{}, ErrBlockExists
		}
		eid, _ := ParseID(existing.ID)
		if _, err := tx.Exec(ctx, `DELETE FROM chat_widget_blocks WHERE id = ?`, eid); err != nil {
			return Block{}, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Block{}, err
	}
	var createdBy any
	if n.CreatedByID > 0 {
		createdBy = n.CreatedByID
	}
	id, err := tx.Insert(ctx, `INSERT INTO chat_widget_blocks (department_id, address, reason, created_by, created_by_name, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		n.DepartmentID, addr, reason, createdBy, oneLine(n.CreatedByName), store.TimeValue(now), store.TimeValue(n.ExpiresAt))
	if err != nil {
		return Block{}, err
	}
	return GetBlock(ctx, tx, id)
}

// ListBlocks lists the active (unexpired) department blocks a scope reaches,
// newest first.
func ListBlocks(ctx context.Context, q store.Querier, scope access.Scope, f BlockFilter, now time.Time, limit, offset int) ([]Block, int, error) {
	if scope.None() {
		return []Block{}, 0, nil
	}
	where, args := scope.SQL("department_id")
	where += ` AND (expires_at IS NULL OR expires_at > ?)`
	args = append(args, store.TimeValue(now))
	if f.DepartmentID != 0 {
		where += ` AND department_id = ?`
		args = append(args, f.DepartmentID)
	}
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM chat_widget_blocks WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT `+blockColumns+` FROM chat_widget_blocks WHERE `+where+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Block{}
	for rows.Next() {
		b, err := scanBlock(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, b)
	}
	return out, total, rows.Err()
}

// DeleteBlock removes a department block by id.
func DeleteBlock(ctx context.Context, tx *store.Tx, id int64) error {
	res, err := tx.Exec(ctx, `DELETE FROM chat_widget_blocks WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrBlockNotFound
	}
	return nil
}

// IsBlocked reports whether rawAddress is currently blocked from the live chat
// widgets of departmentID.
func (s *Service) IsBlocked(ctx context.Context, departmentID int64, rawAddress string) (bool, error) {
	addr, ok := BlockAddress(rawAddress)
	if !ok || departmentID <= 0 {
		return false, nil
	}
	var n int
	err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM chat_widget_blocks
		WHERE department_id = ? AND address = ? AND (expires_at IS NULL OR expires_at > ?)`,
		departmentID, addr, store.TimeValue(s.now())).Scan(&n)
	return n > 0, err
}

// EndBlockedAddress ends every active visitor session and active or pending
// guest call grant of rawAddress in departmentID.
func (s *Service) EndBlockedAddress(ctx context.Context, departmentID int64, rawAddress string) {
	s.EndBlockedAddresses(ctx, departmentID, []string{rawAddress})
}

// EndBlockedAddresses is EndBlockedAddress for several addresses, with one
// read of the department's sessions.
func (s *Service) EndBlockedAddresses(ctx context.Context, departmentID int64, rawAddresses []string) {
	if departmentID <= 0 {
		return
	}
	blocked := map[string]bool{}
	for _, raw := range rawAddresses {
		if addr, ok := BlockAddress(raw); ok {
			blocked[addr] = true
		}
	}
	if len(blocked) == 0 {
		return
	}
	cols := "s." + strings.ReplaceAll(sessionColumns, ", ", ", s.")
	rows, err := s.o.DB.Query(ctx, `SELECT `+cols+` FROM chat_widget_sessions s
		JOIN chat_widgets w ON w.id = s.widget_id
		WHERE w.department_id = ? AND s.ended_at IS NULL`, departmentID)
	if err == nil {
		var matches []Session
		for rows.Next() {
			x, scanErr := scanSession(rows)
			if scanErr != nil {
				break
			}
			if key, ok := BlockAddress(x.Address); ok && blocked[key] {
				matches = append(matches, x)
			}
		}
		rows.Close()
		for _, x := range matches {
			_ = s.AgentEnd(ctx, x)
		}
	}
	for addr := range blocked {
		s.calls.endDepartmentAddress(departmentID, addr)
	}
}
