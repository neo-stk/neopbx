package console

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/livepush"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// livePushCheckEvery overrides how often an open socket checks its
// holder, for tests; 0 is the service's default.
var livePushCheckEvery time.Duration

// startLivePush adds the console's events socket and the jobs that send
// live state, status changes and chat online changes to it, and answers
// the service (nil without sockets).
func startLivePush(d *kit.Deps, a *authn.Service) *livepush.Service {
	if d.Sockets == nil {
		return nil
	}
	push := livepush.New(livepush.Options{
		Bus: d.Bus, Auth: a, CheckEvery: livePushCheckEvery,
		Extension: func(ctx context.Context, accountID int64) (string, error) {
			x, found, err := calling.ExtensionOfAccount(ctx, d.Store, accountID)
			if err != nil || !found {
				return "", err
			}
			return strconv.FormatInt(x.ID, 10), nil
		},
		OnOnlineBatch: func(transitions map[int64]bool) {
			publishChatOnlineBatch(d, transitions)
		},
		Dropped: func() int64 {
			n := d.Live.Dropped()
			if d.Bus != nil {
				n += d.Bus.Dropped()
			}
			return n
		},
	})
	push.Register(d.Sockets)
	if d.Jobs != nil {
		d.Jobs.Add("live push", push.Run)
		if d.Bus != nil && d.Store != nil {
			d.Jobs.Add("live status", func(ctx context.Context) {
				runStatusLivePush(ctx, d)
			})
		}
	}
	return push
}

// runStatusLivePush forwards user-selected status changes
// (forwarding.EventStatusChanged) onto /ws/console-events as
// extension.status for every account that may read that extension's
// status over HTTP.
func runStatusLivePush(ctx context.Context, d *kit.Deps) {
	sub := d.Bus.SubscribeBuffered(forwarding.EventStatusChanged, 256)
	defer d.Bus.Unsubscribe(sub)
	batch := make([]map[string]string, 0, 16)
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-sub.Ch:
			if !ok {
				return
			}
			batch = append(batch[:0], ev.Data)
			for len(batch) < 64 {
				select {
				case next, ok := <-sub.Ch:
					if !ok {
						publishExtensionStatusBatch(ctx, d, batch)
						return
					}
					batch = append(batch, next.Data)
				default:
					goto flush
				}
			}
		flush:
			publishExtensionStatusBatch(ctx, d, batch)
		}
	}
}

func publishExtensionStatus(parent context.Context, d *kit.Deps, data map[string]string) {
	publishExtensionStatusBatch(parent, d, []map[string]string{data})
}

func publishExtensionStatusBatch(parent context.Context, d *kit.Deps, items []map[string]string) {
	if d.Bus == nil || d.Store == nil || len(items) == 0 {
		return
	}
	type pending struct {
		extID  int64
		deptID int64
		extNum string
		data   map[string]string
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	resolved := make([]pending, 0, len(items))
	deptSet := map[int64]bool{}
	for _, data := range items {
		if len(data) == 0 {
			continue
		}
		extID, err := strconv.ParseInt(data["extension_id"], 10, 64)
		if err != nil || extID <= 0 {
			continue
		}
		deptID, _ := strconv.ParseInt(data["department_id"], 10, 64)
		extNum := data["extension"]
		if extNum == "" || deptID <= 0 {
			if x, err := calling.GetExtension(ctx, d.Store, extID); err == nil {
				extNum = x.Number
				deptID = x.DepartmentID
			}
		}
		if deptID > 0 {
			deptSet[deptID] = true
		}
		resolved = append(resolved, pending{extID: extID, deptID: deptID, extNum: extNum, data: data})
	}
	if len(resolved) == 0 {
		return
	}
	var multi bool
	var published []int64
	sharesByDept := map[int64][]int64{}
	if len(deptSet) > 0 {
		var err error
		multi, err = access.MultiCompany(ctx, d.Store)
		if err != nil {
			logging.Logf("livepush", "WARN: status audience multi-company: %v", err)
			return
		}
		published, err = access.PublishedDepartments(ctx, d.Store)
		if err != nil {
			logging.Logf("livepush", "WARN: status audience published departments: %v", err)
			return
		}
		if !multi {
			deptArgs := make([]any, 0, len(deptSet))
			for id := range deptSet {
				deptArgs = append(deptArgs, id)
			}
			ph := strings.TrimSuffix(strings.Repeat("?,", len(deptArgs)), ",")
			rows, err := d.Store.Query(ctx,
				`SELECT department_id, viewer_department_id FROM presence_shares WHERE department_id IN (`+ph+`) ORDER BY department_id, viewer_department_id`,
				deptArgs...)
			if err != nil {
				logging.Logf("livepush", "WARN: status audience presence shares: %v", err)
				return
			}
			for rows.Next() {
				var dept, viewer int64
				if err := rows.Scan(&dept, &viewer); err != nil {
					rows.Close()
					logging.Logf("livepush", "WARN: status audience scan share: %v", err)
					return
				}
				sharesByDept[dept] = append(sharesByDept[dept], viewer)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				logging.Logf("livepush", "WARN: status audience shares rows: %v", err)
				return
			}
		}
	}
	now := httpx.TimeOf(time.Now())
	for _, item := range resolved {
		aud := buildStatusAudience(item.extID, item.deptID, multi, published, sharesByDept[item.deptID])
		var until *httpx.Time
		if raw := item.data["until"]; raw != "" {
			if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
				u := httpx.TimeOf(t)
				until = &u
			}
		}
		deptText := ""
		if item.deptID > 0 {
			deptText = strconv.FormatInt(item.deptID, 10)
		}
		d.Bus.Publish(events.Event{Type: live.BusType, Payload: &live.Message{
			Type: live.TypeStatus,
			At:   now,
			Status: &live.ExtensionStatus{
				ExtensionID:  strconv.FormatInt(item.extID, 10),
				Extension:    item.extNum,
				DepartmentID: deptText,
				Status:       item.data["status"],
				Message:      item.data["message"],
				Until:        until,
			},
			Audience: aud,
		}})
	}
}

// statusAudience returns the exact set of accounts that may read the
// extension's status over HTTP (GET /api/me/status, GET /api/presence,
// GET /api/extensions/{id}/status).
func statusAudience(ctx context.Context, db *store.DB, extID, deptID int64) (live.Audience, error) {
	if deptID <= 0 {
		return buildStatusAudience(extID, deptID, false, nil, nil), nil
	}
	multi, err := access.MultiCompany(ctx, db)
	if err != nil {
		return live.Audience{}, err
	}
	published, err := access.PublishedDepartments(ctx, db)
	if err != nil {
		return live.Audience{}, err
	}
	var shares []int64
	if !multi {
		shares, err = queryInt64s(ctx, db, `SELECT viewer_department_id FROM presence_shares WHERE department_id = ? ORDER BY viewer_department_id`, deptID)
		if err != nil {
			return live.Audience{}, err
		}
	}
	return buildStatusAudience(extID, deptID, multi, published, shares), nil
}

func buildStatusAudience(extID, deptID int64, multi bool, published, shares []int64) live.Audience {
	aud := live.Audience{
		Permission:  "presence.view",
		Permissions: []string{"extension.view", "status.edit", "extension.edit"},
		Department:  deptID,
		Extensions:  []string{strconv.FormatInt(extID, 10)},
	}
	if deptID <= 0 {
		return aud
	}
	members := []int64{deptID}
	if !multi {
		if slices.Contains(published, deptID) {
			aud.PublishedDepartment = true
		}
		for _, v := range shares {
			if !slices.Contains(members, v) {
				members = append(members, v)
			}
		}
	}
	aud.MemberDepartments = members
	return aud
}

// publishChatOnline publishes chat.online when an account's active
// console-events socket count transitions between zero and one.
func publishChatOnline(d *kit.Deps, accountID int64, online bool) {
	if accountID <= 0 {
		return
	}
	publishChatOnlineBatch(d, map[int64]bool{accountID: online})
}

// publishChatOnlineBatch computes audiences for a batch of 0 <-> 1 online
// transitions in one query pass so sign-in storms do not run O(N) SQL
// round-trips. Only accounts that may see the person in GET /api/chat/people
// or share an in-company (or host-admin) chat_members conversation receive it.
func publishChatOnlineBatch(d *kit.Deps, transitions map[int64]bool) {
	if d.Bus == nil || d.Store == nil || len(transitions) == 0 {
		return
	}
	ids := make([]int64, 0, len(transitions))
	for id := range transitions {
		if id > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	slices.Sort(ids)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	audiences, err := chatOnlineAudiences(ctx, d.Store, ids)
	if err != nil {
		logging.Logf("livepush", "WARN: chat online audiences: %v", err)
		return
	}
	now := httpx.TimeOf(time.Now())
	for _, id := range ids {
		state := transitions[id]
		d.Bus.Publish(events.Event{Type: live.BusType, Payload: &live.Message{
			Type: live.TypeChatOnline,
			At:   now,
			Chat: &live.Chat{
				AccountID: strconv.FormatInt(id, 10),
				Online:    &state,
			},
			Audience: audiences[id],
		}})
	}
}

func chatOnlineAudience(ctx context.Context, db *store.DB, accountID int64) (live.Audience, error) {
	m, err := chatOnlineAudiences(ctx, db, []int64{accountID})
	if err != nil {
		return live.Audience{}, err
	}
	return m[accountID], nil
}

func chatOnlineAudiences(ctx context.Context, db *store.DB, accountIDs []int64) (map[int64]live.Audience, error) {
	multi, err := access.MultiCompany(ctx, db)
	if err != nil {
		return nil, err
	}
	published, err := access.PublishedDepartments(ctx, db)
	if err != nil {
		return nil, err
	}
	args := make([]any, 0, len(accountIDs))
	for _, id := range accountIDs {
		args = append(args, id)
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")

	deptsByAccount := make(map[int64][]int64, len(accountIDs))
	mRows, err := db.Query(ctx,
		`SELECT account_id, department_id FROM memberships WHERE account_id IN (`+ph+`) ORDER BY account_id, department_id`,
		args...)
	if err != nil {
		return nil, err
	}
	for mRows.Next() {
		var accID, deptID int64
		if err := mRows.Scan(&accID, &deptID); err != nil {
			mRows.Close()
			return nil, err
		}
		deptsByAccount[accID] = append(deptsByAccount[accID], deptID)
	}
	mRows.Close()
	if err := mRows.Err(); err != nil {
		return nil, err
	}

	peersByAccount := make(map[int64][]int64, len(accountIDs))
	multiFlag := 0
	if multi {
		multiFlag = 1
	}
	pArgs := append(append([]any{}, args...), multiFlag)
	pRows, err := db.Query(ctx,
		`SELECT DISTINCT m1.account_id, m2.account_id
		FROM chat_members m1
		JOIN chat_members m2 ON m2.conversation_id = m1.conversation_id AND m2.account_id <> m1.account_id
		JOIN accounts a1 ON a1.id = m1.account_id
		JOIN accounts a2 ON a2.id = m2.account_id
		WHERE m1.account_id IN (`+ph+`)
		  AND (? = 0 OR a1.system_role <> '' OR a2.system_role <> ''
		       OR EXISTS (
		           SELECT 1 FROM memberships pm1
		           JOIN memberships pm2 ON pm2.department_id = pm1.department_id
		           WHERE pm1.account_id = m1.account_id AND pm2.account_id = m2.account_id
		       ))
		ORDER BY m1.account_id, m2.account_id`,
		pArgs...)
	if err != nil {
		return nil, err
	}
	for pRows.Next() {
		var accID, peerID int64
		if err := pRows.Scan(&accID, &peerID); err != nil {
			pRows.Close()
			return nil, err
		}
		peersByAccount[accID] = append(peersByAccount[accID], peerID)
	}
	pRows.Close()
	if err := pRows.Err(); err != nil {
		return nil, err
	}

	out := make(map[int64]live.Audience, len(accountIDs))
	for _, id := range accountIDs {
		aud := live.Audience{
			Accounts:       peersByAccount[id],
			ExcludeAccount: id,
		}
		depts := deptsByAccount[id]
		if len(depts) > 0 {
			aud.Permission = "presence.view"
			aud.Departments = depts
			aud.MemberDepartments = depts
			if !multi {
				for _, dept := range depts {
					if slices.Contains(published, dept) {
						aud.PublishedDepartment = true
						break
					}
				}
			}
		}
		out[id] = aud
	}
	return out, nil
}

func queryInt64s(ctx context.Context, db *store.DB, query string, args ...any) ([]int64, error) {
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// publishPicturesChanged tells the people who may see an account that its
// picture changed (#1102). The message names nobody, so on one company it
// goes to everyone signed in; with several companies to the account's
// departments, the account itself and the system roles. Whoever it misses
// sees the picture with the app's next read of the list.
func publishPicturesChanged(d *kit.Deps, accountID int64) {
	if d.Bus == nil || d.Store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	multi, err := access.MultiCompany(ctx, d.Store)
	if err != nil {
		logging.Logf("livepush", "WARN: pictures changed: %v", err)
		return
	}
	aud := live.Audience{}
	if multi {
		rows, err := d.Store.Query(ctx, `SELECT department_id FROM memberships WHERE account_id = ? ORDER BY department_id`, accountID)
		if err != nil {
			logging.Logf("livepush", "WARN: pictures changed: %v", err)
			return
		}
		var depts []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				logging.Logf("livepush", "WARN: pictures changed: %v", err)
				return
			}
			depts = append(depts, id)
		}
		rows.Close()
		aud = live.Audience{Permission: "account.view", MemberDepartments: depts, Accounts: []int64{accountID}}
	}
	live.PublishPicturesChanged(d.Bus, aud)
}
