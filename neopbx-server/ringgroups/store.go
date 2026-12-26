package ringgroups

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
)

// Store reads and writes ring groups, paging groups and the intercom
// settings. Writes take the route's transaction, so the audit entry goes
// in with the change; the route then calls the calling store's Changed,
// which also empties this store's cache for the engine.
type Store struct {
	calls *calling.Store
	now   func() time.Time

	// cache is the groups and the intercom settings, read again in the
	// background after each change (Run), so the engine never waits for
	// the database (#383).
	cache *refresh.Cache[*snapshot]
}

// storeKey is the key of this part's store in calling.Store.Shared.
type storeKey struct{}

// For returns the store that belongs to a calling store; the routes and
// the call engine share it.
func For(c *calling.Store) *Store {
	return c.Shared(storeKey{}, func() any {
		s := &Store{calls: c, now: time.Now}
		s.cache = refresh.New("ringgroups", s.load)
		c.OnChange(s.Invalidate)
		return s
	}).(*Store)
}

// Calls is the calling store this store belongs to.
func (s *Store) Calls() *calling.Store { return s.calls }

// Invalidate says the groups changed: Run reads them again in the
// background, or without Run the next question does.
func (s *Store) Invalidate() { s.cache.Invalidate() }

// Run keeps the engine's reading of the groups current until ctx ends;
// the server runs it as a job.
func (s *Store) Run(ctx context.Context) { s.cache.Run(ctx) }

// Behind is since when the engine's reading lacks a change, and why.
func (s *Store) Behind() (since time.Time, err error) { return s.cache.Behind() }

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func parseID(v string) (int64, bool) {
	id, err := strconv.ParseInt(v, 10, 64)
	return id, err == nil && id > 0
}

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Members.

// readMembers reads the members of groups from table (ring_group_members,
// paging_group_members, paging_group_senders) with their extensions, by
// group and position.
func readMembers(ctx context.Context, q store.Querier, table, groupColumn string, ids []int64) (map[int64][]Member, error) {
	out := map[int64][]Member{}
	if len(ids) == 0 {
		return out, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	order := "m.position"
	if table == "paging_group_senders" {
		order = "length(e.number), e.number"
	}
	rows, err := q.Query(ctx, `SELECT m.`+groupColumn+`, e.id, e.number, e.name, e.department_id FROM `+table+` m
		JOIN extensions e ON e.id = m.extension_id WHERE m.`+groupColumn+` IN (`+marks+`) ORDER BY m.`+groupColumn+`, `+order, args...)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var group int64
		var m Member
		if err := rows.Scan(&group, &m.ExtensionID, &m.Number, &m.Name, &m.DepartmentID); err != nil {
			return nil, err
		}
		out[group] = append(out[group], m)
	}
	return out, rows.Err()
}

// writeMembers replaces the members of a group.
func writeMembers(ctx context.Context, tx *store.Tx, table, groupColumn string, group int64, ids []int64, ordered bool) error {
	if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE `+groupColumn+` = ?`, group); err != nil {
		return err
	}
	for i, id := range ids {
		var err error
		if ordered {
			_, err = tx.Exec(ctx, `INSERT INTO `+table+` (`+groupColumn+`, extension_id, position) VALUES (?, ?, ?)`, group, id, i)
		} else {
			_, err = tx.Exec(ctx, `INSERT INTO `+table+` (`+groupColumn+`, extension_id) VALUES (?, ?)`, group, id)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// checkMembers checks a list of extension ids: no more than MaxMembers,
// none twice, each an extension, and in multi-company mode each of the
// group's department. It returns their departments, for the route's
// permission check.
func checkMembers(ctx context.Context, q store.Querier, ids []int64, department int64) ([]int64, error) {
	if len(ids) > MaxMembers {
		return nil, ErrMembersInvalid
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	var depts []int64
	for _, id := range ids {
		if seen[id] {
			return nil, ErrMembersInvalid
		}
		seen[id] = true
		x, err := calling.GetExtension(ctx, q, id)
		if errors.Is(err, calling.ErrExtensionNotFound) {
			return nil, ErrMembersInvalid
		}
		if err != nil {
			return nil, err
		}
		if multi && x.DepartmentID != department {
			return nil, ErrMembersInvalid
		}
		if !slices.Contains(depts, x.DepartmentID) {
			depts = append(depts, x.DepartmentID)
		}
	}
	return depts, nil
}

// MemberDepartments returns the departments of extensions, for the
// route's permission check; an id that is no extension is left out (the
// store refuses it later).
func MemberDepartments(ctx context.Context, q store.Querier, ids []int64) ([]int64, error) {
	var out []int64
	for _, id := range ids {
		x, err := calling.GetExtension(ctx, q, id)
		if errors.Is(err, calling.ErrExtensionNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, x.DepartmentID) {
			out = append(out, x.DepartmentID)
		}
	}
	return out, nil
}

// checkNumber checks a group's internal number and that it is free or
// already the group's own.
func checkNumber(ctx context.Context, q store.Querier, number, kind string, id, department int64) error {
	if err := calling.CheckInternalNumber(ctx, q, number, department); err != nil {
		return err
	}
	e, taken, err := calling.Lookup(ctx, q, number)
	if err != nil {
		return err
	}
	if taken && (e.Kind != kind || e.OwnerID != idText(id)) {
		return calling.ErrNumberTaken
	}
	return nil
}

func checkDepartment(ctx context.Context, q store.Querier, id int64) error {
	_, found, err := access.GetDepartment(ctx, q, id)
	if err != nil {
		return err
	}
	if !found {
		return calling.ErrDepartmentInvalid
	}
	return nil
}

// departmentOf reads the department of a group of a table, for the
// destination registry.
func departmentOf(table string) func(ctx context.Context, q store.Querier, id int64) (int64, error) {
	return func(ctx context.Context, q store.Querier, id int64) (int64, error) {
		var dept int64
		err := q.QueryRow(ctx, `SELECT department_id FROM `+table+` WHERE id = ?`, id).Scan(&dept)
		if isNoRows(err) {
			return 0, calling.ErrDestinationInvalid
		}
		return dept, err
	}
}

// Ring groups.

var ringGroupColumns = `g.id, g.department_id, g.number, g.name, g.strategy, g.ring_seconds, g.no_answer_destination_kind, g.no_answer_destination_id, ` +
	calling.HoursColumns("g") + `, g.created_at, g.updated_at`

func scanRingGroup(sc interface{ Scan(...any) error }) (RingGroup, error) {
	var g RingGroup
	var kind, id string
	var h calling.ScanHours
	err := sc.Scan(append(append([]any{&g.ID, &g.DepartmentID, &g.Number, &g.Name, &g.Strategy, &g.RingSeconds, &kind, &id},
		h.Targets()...), &g.CreatedAt, &g.UpdatedAt)...)
	if kind != "" {
		g.NoAnswer = &calling.Destination{Kind: kind, ID: id}
	}
	g.OfficeHours = h.Hours()
	g.Members = []Member{}
	return g, err
}

// Filter narrows a list of groups.
type Filter struct {
	// Search matches the number or the name.
	Search       string
	DepartmentID int64
}

func (f Filter) sql(scope access.Scope) (string, []any) {
	cond, args := scope.SQL("g.department_id")
	if f.Search != "" {
		cond += ` AND (g.number LIKE ? ESCAPE '\' OR ` + store.LowerFor("g.name", f.Search) + ` LIKE ? ESCAPE '\')`
		like := "%" + store.EscapeLike(strings.ToLower(f.Search)) + "%"
		args = append(args, like, like)
	}
	if f.DepartmentID != 0 {
		cond += ` AND g.department_id = ?`
		args = append(args, f.DepartmentID)
	}
	return cond, args
}

// ListRingGroups lists the ring groups in scope by number, with their
// members.
func ListRingGroups(ctx context.Context, q store.Querier, scope access.Scope, f Filter, limit, offset int) ([]RingGroup, int, error) {
	cond, args := f.sql(scope)
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM ring_groups g WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count ring groups: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+ringGroupColumns+` FROM ring_groups g WHERE `+cond+
		` ORDER BY length(g.number), g.number LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list ring groups: %w", err)
	}
	out := []RingGroup{}
	var ids []int64
	for rows.Next() {
		g, err := scanRingGroup(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, g)
		ids = append(ids, g.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	members, err := readMembers(ctx, q, "ring_group_members", "ring_group_id", ids)
	if err != nil {
		return nil, 0, err
	}
	for i := range out {
		if m := members[out[i].ID]; m != nil {
			out[i].Members = m
		}
	}
	return out, total, nil
}

// GetRingGroup reads one ring group with its members.
func GetRingGroup(ctx context.Context, q store.Querier, id int64) (RingGroup, error) {
	g, err := scanRingGroup(q.QueryRow(ctx, `SELECT `+ringGroupColumns+` FROM ring_groups g WHERE g.id = ?`, id))
	if isNoRows(err) {
		return g, ErrRingGroupNotFound
	}
	if err != nil {
		return g, err
	}
	members, err := readMembers(ctx, q, "ring_group_members", "ring_group_id", []int64{id})
	if err != nil {
		return g, err
	}
	if m := members[id]; m != nil {
		g.Members = m
	}
	return g, nil
}

// MemberIDs returns the extension ids of members.
func MemberIDs(list []Member) []int64 {
	out := make([]int64, len(list))
	for i, m := range list {
		out[i] = m.ExtensionID
	}
	return out
}

// checkRingGroup checks every field of a ring group and returns the
// departments of its members.
func checkRingGroup(ctx context.Context, q store.Querier, g RingGroup) ([]int64, error) {
	if err := calling.CheckName(g.Name); err != nil {
		return nil, err
	}
	if err := checkDepartment(ctx, q, g.DepartmentID); err != nil {
		return nil, err
	}
	if err := checkNumber(ctx, q, g.Number, KindRingGroup, g.ID, g.DepartmentID); err != nil {
		return nil, err
	}
	if !slices.Contains(Strategies, g.Strategy) {
		return nil, ErrStrategyInvalid
	}
	if g.RingSeconds < MinRingSeconds || g.RingSeconds > MaxRingSeconds {
		return nil, ErrRingSecondsInvalid
	}
	if g.NoAnswer != nil && g.NoAnswer.Kind == KindRingGroup && g.NoAnswer.ID == idText(g.ID) && g.ID != 0 {
		return nil, ErrDestinationLoop
	}
	if err := g.OfficeHours.Check(ctx, q, g.DepartmentID); err != nil {
		return nil, err
	}
	for _, d := range []*calling.Destination{g.ClosedDestination, g.BreakDestination, g.HolidayDestination} {
		if d != nil && d.Kind == KindRingGroup && d.ID == idText(g.ID) && g.ID != 0 {
			return nil, ErrDestinationLoop
		}
	}
	if err := calling.CheckDestination(ctx, q, g.NoAnswer, g.DepartmentID); err != nil {
		return nil, err
	}
	if g.ID != 0 && g.NoAnswer != nil && g.NoAnswer.Kind == KindRingGroup {
		if err := checkChain(ctx, q, g.ID, g.NoAnswer.ID); err != nil {
			return nil, err
		}
	}
	return checkMembers(ctx, q, MemberIDs(g.Members), g.DepartmentID)
}

// checkChain follows the no-answer destinations of ring groups from next
// and refuses a chain that leads back to the group itself.
func checkChain(ctx context.Context, q store.Querier, self int64, next string) error {
	seen := map[string]bool{}
	for i := 0; i < 64 && next != ""; i++ {
		if next == idText(self) {
			return ErrDestinationLoop
		}
		if seen[next] {
			return nil
		}
		seen[next] = true
		var kind, id string
		err := q.QueryRow(ctx, `SELECT no_answer_destination_kind, no_answer_destination_id FROM ring_groups WHERE id = ?`, next).Scan(&kind, &id)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if kind != KindRingGroup {
			return nil
		}
		next = id
	}
	return nil
}

func noAnswerColumns(d *calling.Destination) (string, string) {
	if d == nil {
		return "", ""
	}
	return d.Kind, d.ID
}

// CreateRingGroup adds a ring group and reserves its number.
func (s *Store) CreateRingGroup(ctx context.Context, tx *store.Tx, g RingGroup) (int64, error) {
	if g.Strategy == "" {
		g.Strategy = StrategyRingAll
	}
	if g.RingSeconds == 0 {
		g.RingSeconds = DefaultRingSeconds
	}
	g.ID = 0
	if _, err := checkRingGroup(ctx, tx, g); err != nil {
		return 0, err
	}
	now := s.now()
	kind, dest := noAnswerColumns(g.NoAnswer)
	id, err := tx.Insert(ctx, `INSERT INTO ring_groups (department_id, number, name, strategy, ring_seconds, no_answer_destination_kind,
		no_answer_destination_id, schedule_id, closed_kind, closed_id, break_kind, break_id, holiday_kind, holiday_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		append(append([]any{g.DepartmentID, g.Number, g.Name, g.Strategy, g.RingSeconds, kind, dest}, g.OfficeHours.Values()...),
			store.TimeValue(now), store.TimeValue(now))...)
	if err != nil {
		return 0, err
	}
	if err := calling.Reserve(ctx, tx, g.Number, KindRingGroup, id, g.DepartmentID, s.now); err != nil {
		return 0, err
	}
	return id, writeMembers(ctx, tx, "ring_group_members", "ring_group_id", id, MemberIDs(g.Members), true)
}

// UpdateRingGroup saves a ring group and moves its number with it.
func (s *Store) UpdateRingGroup(ctx context.Context, tx *store.Tx, g RingGroup) error {
	if _, err := checkRingGroup(ctx, tx, g); err != nil {
		return err
	}
	if err := calling.Move(ctx, tx, KindRingGroup, g.ID, g.Number, g.DepartmentID); err != nil {
		return err
	}
	kind, dest := noAnswerColumns(g.NoAnswer)
	res, err := tx.Exec(ctx, `UPDATE ring_groups SET department_id = ?, number = ?, name = ?, strategy = ?, ring_seconds = ?,
		no_answer_destination_kind = ?, no_answer_destination_id = ?, schedule_id = ?, closed_kind = ?, closed_id = ?, break_kind = ?,
		break_id = ?, holiday_kind = ?, holiday_id = ?, updated_at = ? WHERE id = ?`,
		append(append([]any{g.DepartmentID, g.Number, g.Name, g.Strategy, g.RingSeconds, kind, dest}, g.OfficeHours.Values()...),
			store.TimeValue(s.now()), g.ID)...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrRingGroupNotFound
	}
	return writeMembers(ctx, tx, "ring_group_members", "ring_group_id", g.ID, MemberIDs(g.Members), true)
}

// DeleteRingGroup removes a ring group and frees its number. DIDs, rules
// and other groups that point at it lose their destination.
func (s *Store) DeleteRingGroup(ctx context.Context, tx *store.Tx, id int64) error {
	if _, err := calling.ReleaseDestination(ctx, tx, calling.Destination{Kind: KindRingGroup, ID: idText(id)}); err != nil {
		return err
	}
	if err := calling.Release(ctx, tx, KindRingGroup, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM ring_group_members WHERE ring_group_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.Exec(ctx, `DELETE FROM ring_groups WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrRingGroupNotFound
	}
	return nil
}

// Paging groups.

const pagingGroupColumns = `g.id, g.department_id, g.number, g.name, g.senders, g.include_busy, g.max_seconds, g.created_at, g.updated_at`

func scanPagingGroup(sc interface{ Scan(...any) error }) (PagingGroup, error) {
	var g PagingGroup
	var busy int
	err := sc.Scan(&g.ID, &g.DepartmentID, &g.Number, &g.Name, &g.Senders, &busy, &g.MaxSeconds, &g.CreatedAt, &g.UpdatedAt)
	g.IncludeBusy = busy == 1
	g.Members, g.SenderList = []Member{}, []Member{}
	return g, err
}

func fillPaging(ctx context.Context, q store.Querier, list []PagingGroup) error {
	ids := make([]int64, len(list))
	for i, g := range list {
		ids[i] = g.ID
	}
	members, err := readMembers(ctx, q, "paging_group_members", "paging_group_id", ids)
	if err != nil {
		return err
	}
	senders, err := readMembers(ctx, q, "paging_group_senders", "paging_group_id", ids)
	if err != nil {
		return err
	}
	for i := range list {
		if m := members[list[i].ID]; m != nil {
			list[i].Members = m
		}
		if m := senders[list[i].ID]; m != nil {
			list[i].SenderList = m
		}
	}
	return nil
}

// ListPagingGroups lists the paging groups in scope by number.
func ListPagingGroups(ctx context.Context, q store.Querier, scope access.Scope, f Filter, limit, offset int) ([]PagingGroup, int, error) {
	cond, args := f.sql(scope)
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM paging_groups g WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count paging groups: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+pagingGroupColumns+` FROM paging_groups g WHERE `+cond+
		` ORDER BY length(g.number), g.number LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list paging groups: %w", err)
	}
	out := []PagingGroup{}
	for rows.Next() {
		g, err := scanPagingGroup(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, fillPaging(ctx, q, out)
}

// GetPagingGroup reads one paging group.
func GetPagingGroup(ctx context.Context, q store.Querier, id int64) (PagingGroup, error) {
	g, err := scanPagingGroup(q.QueryRow(ctx, `SELECT `+pagingGroupColumns+` FROM paging_groups g WHERE g.id = ?`, id))
	if isNoRows(err) {
		return g, ErrPagingGroupNotFound
	}
	if err != nil {
		return g, err
	}
	list := []PagingGroup{g}
	if err := fillPaging(ctx, q, list); err != nil {
		return g, err
	}
	return list[0], nil
}

func checkPagingGroup(ctx context.Context, q store.Querier, g PagingGroup) error {
	if err := calling.CheckName(g.Name); err != nil {
		return err
	}
	if err := checkDepartment(ctx, q, g.DepartmentID); err != nil {
		return err
	}
	if err := checkNumber(ctx, q, g.Number, KindPagingGroup, g.ID, g.DepartmentID); err != nil {
		return err
	}
	if !slices.Contains(SenderModes, g.Senders) {
		return ErrSendersInvalid
	}
	if g.Senders != SendersListed && len(g.SenderList) > 0 {
		return ErrSendersInvalid
	}
	if g.MaxSeconds < 0 || g.MaxSeconds > MaxPageSeconds || (g.MaxSeconds > 0 && g.MaxSeconds < MinRingSeconds) {
		return ErrMaxSecondsInvalid
	}
	if _, err := checkMembers(ctx, q, MemberIDs(g.Members), g.DepartmentID); err != nil {
		return err
	}
	if _, err := checkMembers(ctx, q, MemberIDs(g.SenderList), g.DepartmentID); err != nil {
		if err == ErrMembersInvalid {
			return ErrSendersInvalid
		}
		return err
	}
	return nil
}

// CreatePagingGroup adds a paging group and reserves its number.
func (s *Store) CreatePagingGroup(ctx context.Context, tx *store.Tx, g PagingGroup) (int64, error) {
	if g.Senders == "" {
		g.Senders = SendersDepartment
	}
	g.ID = 0
	if err := checkPagingGroup(ctx, tx, g); err != nil {
		return 0, err
	}
	now := s.now()
	id, err := tx.Insert(ctx, `INSERT INTO paging_groups (department_id, number, name, senders, include_busy, max_seconds,
		created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		g.DepartmentID, g.Number, g.Name, g.Senders, boolInt(g.IncludeBusy), g.MaxSeconds, store.TimeValue(now), store.TimeValue(now))
	if err != nil {
		return 0, err
	}
	if err := calling.Reserve(ctx, tx, g.Number, KindPagingGroup, id, g.DepartmentID, s.now); err != nil {
		return 0, err
	}
	if err := writeMembers(ctx, tx, "paging_group_members", "paging_group_id", id, MemberIDs(g.Members), true); err != nil {
		return 0, err
	}
	return id, writeMembers(ctx, tx, "paging_group_senders", "paging_group_id", id, MemberIDs(g.SenderList), false)
}

// UpdatePagingGroup saves a paging group and moves its number with it.
func (s *Store) UpdatePagingGroup(ctx context.Context, tx *store.Tx, g PagingGroup) error {
	if g.Senders != SendersListed {
		g.SenderList = nil
	}
	if err := checkPagingGroup(ctx, tx, g); err != nil {
		return err
	}
	if err := calling.Move(ctx, tx, KindPagingGroup, g.ID, g.Number, g.DepartmentID); err != nil {
		return err
	}
	res, err := tx.Exec(ctx, `UPDATE paging_groups SET department_id = ?, number = ?, name = ?, senders = ?, include_busy = ?,
		max_seconds = ?, updated_at = ? WHERE id = ?`,
		g.DepartmentID, g.Number, g.Name, g.Senders, boolInt(g.IncludeBusy), g.MaxSeconds, store.TimeValue(s.now()), g.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPagingGroupNotFound
	}
	if err := writeMembers(ctx, tx, "paging_group_members", "paging_group_id", g.ID, MemberIDs(g.Members), true); err != nil {
		return err
	}
	return writeMembers(ctx, tx, "paging_group_senders", "paging_group_id", g.ID, MemberIDs(g.SenderList), false)
}

// DeletePagingGroup removes a paging group and frees its number.
func (s *Store) DeletePagingGroup(ctx context.Context, tx *store.Tx, id int64) error {
	if _, err := calling.ReleaseDestination(ctx, tx, calling.Destination{Kind: KindPagingGroup, ID: idText(id)}); err != nil {
		return err
	}
	if err := calling.Release(ctx, tx, KindPagingGroup, id); err != nil {
		return err
	}
	for _, table := range []string{"paging_group_members", "paging_group_senders"} {
		if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE paging_group_id = ?`, id); err != nil {
			return err
		}
	}
	res, err := tx.Exec(ctx, `DELETE FROM paging_groups WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPagingGroupNotFound
	}
	return nil
}

// Intercom settings.

var reCode = regexp.MustCompile(`^[*#][0-9]{1,3}$`)

// GetIntercom reads the intercom settings, with their defaults: the code
// from the dial code table, the scope from the server's settings.
func GetIntercom(ctx context.Context, q store.Querier) (IntercomSettings, error) {
	out := IntercomSettings{Code: DefaultIntercomCode, Scope: IntercomDepartment}
	code, on, found, err := forwarding.FeatureCodeOf(ctx, q, FeatureIntercom)
	if err != nil {
		return out, err
	}
	if found {
		out.Code, out.Off = code, !on
	}
	var scope string
	err = q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, KeyIntercomScope).Scan(&scope)
	switch {
	case err == nil:
		out.Scope = scope
	case !errors.Is(err, sql.ErrNoRows):
		return out, err
	}
	return out, nil
}

// SetIntercom saves the intercom settings.
func (s *Store) SetIntercom(ctx context.Context, tx *store.Tx, set IntercomSettings) error {
	// A code that did not change keeps its row as it is, on or off, also
	// one saved on the Dial codes page or by migration 0104 (#90#) that
	// this page would not take as new.
	code, _, found, err := forwarding.FeatureCodeOf(ctx, tx, FeatureIntercom)
	if err != nil {
		return err
	}
	same := found && code == set.Code
	if !same && !reCode.MatchString(set.Code) {
		return ErrIntercomCodeInvalid
	}
	if !slices.Contains(IntercomScopes, set.Scope) {
		return ErrIntercomScopeInvalid
	}
	if err := store.PutConfig(ctx, tx, KeyIntercomScope, set.Scope, s.now()); err != nil {
		return err
	}
	if same {
		return nil
	}
	// A new code is checked against every other dial code there (#395).
	return forwarding.SetFeatureCodeOf(ctx, tx, FeatureIntercom, set.Code, s.now())
}
