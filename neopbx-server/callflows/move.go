package callflows

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/announcements"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/music"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
)

// In multi-company mode a published flow stays inside its company when
// records move (#585), through calling.CheckMove: a flow moves to another
// department only when everything its published version points at lies
// there, and a destination moves only while no published flow of another
// department points at it.
func init() {
	music.RegisterUse(musicUse)
	calling.RegisterMoveCheck(publishedOutside)
	calling.RegisterDestinationRelease(refuseWhilePublished)
	announcements.RegisterUse(func(ctx context.Context, q store.Querier, add func(string, announcements.Use)) error {
		if tx, ok := q.(*store.Tx); ok {
			if err := LockPublishing(ctx, tx); err != nil {
				return err
			}
		}
		flows, _, err := List(ctx, q, access.Scope{All: true}, 1_000_000, 0)
		if err != nil {
			return err
		}
		for _, f := range flows {
			doc, err := published(ctx, q, f.ID)
			if err != nil {
				return err
			}
			for _, r := range References(doc) {
				if r.Announcement != "" {
					add(r.Announcement, announcements.Use{Kind: Kind, ID: strconv.FormatInt(f.ID, 10), Name: f.Name, DepartmentID: f.DepartmentID})
				}
			}
		}
		return nil
	})
}

// Reference is a record a document points at: a destination (the
// fallback, a transfer), an extension (make_call, extension status), a
// queue (queue status), office hours or an announcement.
type Reference struct {
	Destination calling.Destination
	Schedule    string
	// Announcement is the key of an announcement the flow plays.
	Announcement string
	// Music is a music class it plays.
	Music string
}

// References lists the records a document points at, in the order the
// check meets them.
func References(doc Document) []Reference {
	var out []Reference
	Check(doc, Env{
		Destination: func(d calling.Destination) error {
			out = append(out, Reference{Destination: d})
			return nil
		},
		Announcement: func(key string) bool {
			out = append(out, Reference{Announcement: key})
			return true
		},
		Music: func(name string) bool {
			out = append(out, Reference{Music: name})
			return true
		},
		Extension: func(id string) bool {
			out = append(out, Reference{Destination: calling.Destination{Kind: calling.KindExtension, ID: id}})
			return true
		},
		Schedule: func(id string) bool {
			out = append(out, Reference{Schedule: id})
			return true
		},
		Queue: func(id string) bool {
			out = append(out, Reference{Destination: calling.Destination{Kind: queues.Kind, ID: id}})
			return true
		},
		Flow: func(id string) bool {
			out = append(out, Reference{Destination: calling.Destination{Kind: Kind, ID: id}})
			return true
		},
	})
	return out
}

// musicUse names the flows whose published version plays a music class, so it
// is not deleted under them.
func musicUse(ctx context.Context, q store.Querier, class string) ([]string, error) {
	flows, _, err := List(ctx, q, access.Scope{All: true}, 1_000_000, 0)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range flows {
		doc, err := published(ctx, q, f.ID)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(References(doc), func(r Reference) bool { return r.Music == class }) {
			out = append(out, Kind+":"+f.Name)
		}
	}
	return out, nil
}

// referenceDepartment is the department of a referenced record; ok is
// false for one that is gone or is no record of the phone system.
func referenceDepartment(ctx context.Context, q store.Querier, r Reference) (int64, bool, error) {
	if r.Schedule != "" {
		s, err := schedules.GetText(ctx, q, r.Schedule)
		if errors.Is(err, schedules.ErrNotFound) {
			return 0, false, nil
		}
		return s.DepartmentID, err == nil, err
	}
	if r.Music != "" {
		// Music classes belong to no department
		return 0, false, nil
	}
	if r.Announcement != "" {
		id, _ := announcements.ParseKey(r.Announcement)
		a, err := announcements.Get(ctx, q, id)
		if errors.Is(err, announcements.ErrNotFound) {
			return 0, false, nil
		}
		return a.DepartmentID, err == nil, err
	}
	dept, err := calling.DestinationDepartment(ctx, q, r.Destination)
	if errors.Is(err, calling.ErrDestinationInvalid) {
		return 0, false, nil
	}
	return dept, err == nil, err
}

// publishedOutside is the MoveCheck of call flows. For a flow that moves
// to dept it counts what its published version points at outside dept;
// for any destination it counts the published flows outside dept that
// point at it.
func publishedOutside(ctx context.Context, q store.Querier, d calling.Destination, dept int64) (int, error) {
	n := 0
	if id, err := strconv.ParseInt(d.ID, 10, 64); d.Kind == Kind && err == nil {
		doc, err := published(ctx, q, id)
		if err != nil {
			return 0, err
		}
		for _, r := range References(doc) {
			at, known, err := referenceDepartment(ctx, q, r)
			if err != nil {
				return 0, err
			}
			if known && at != dept {
				n++
			}
		}
	}
	others, err := publishedNaming(ctx, q, d, &dept)
	return n + others, err
}

// publishedNaming counts the published flows that point at a destination,
// the flow itself left out; with dept, only flows outside it.
func publishedNaming(ctx context.Context, q store.Querier, d calling.Destination, outside *int64) (int, error) {
	query := `SELECT f.id, v.document FROM call_flows f
		JOIN call_flow_versions v ON v.flow_id = f.id AND v.version = f.published_version`
	var args []any
	if outside != nil {
		query += ` WHERE f.department_id <> ?`
		args = append(args, *outside)
	}
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	type version struct {
		id  int64
		raw string
	}
	var list []version
	for rows.Next() {
		var v version
		if err := rows.Scan(&v.id, &v.raw); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	for _, v := range list {
		if d.Kind == Kind && d.ID == strconv.FormatInt(v.id, 10) {
			continue
		}
		doc, err := readStored(v.raw)
		if err != nil {
			continue
		}
		for _, r := range References(doc) {
			if r.Schedule == "" && r.Announcement == "" && r.Music == "" && r.Destination == d {
				n++
				break
			}
		}
	}
	return n, nil
}

// refuseWhilePublished refuses to delete a destination a published flow
// points at (a transfer, the fallback, a flow it runs, an extension it
// calls or checks, a queue it checks), so no published flow is left pointing at nothing
// (#592). Publishing a version without it, or deleting that flow, lets
// the delete through.
func refuseWhilePublished(ctx context.Context, tx *store.Tx, d calling.Destination) (calling.Released, error) {
	if err := LockPublishing(ctx, tx); err != nil {
		return calling.Released{}, err
	}
	n, err := publishedNaming(ctx, tx, d, nil)
	if err != nil {
		return calling.Released{}, err
	}
	if n > 0 {
		return calling.Released{}, calling.ErrDestinationInUse
	}
	return calling.Released{}, nil
}

// published is a flow's published version, an empty document while it
// has none.
func published(ctx context.Context, q store.Querier, id int64) (Document, error) {
	var raw string
	err := q.QueryRow(ctx, `SELECT v.document FROM call_flows f
		JOIN call_flow_versions v ON v.flow_id = f.id AND v.version = f.published_version WHERE f.id = ?`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Document{}, nil
	}
	if err != nil {
		return Document{}, err
	}
	doc, err := readStored(raw)
	if err != nil {
		return Document{}, nil
	}
	return doc, nil
}
