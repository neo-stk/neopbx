package calling

import (
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
)

// The call log's own routes: the names its filters offer and the CSV
// export. Both see what GET /api/calls sees: one's own calls, and the
// departments call.view reaches.
func (h *handlers) registerCallLog() {
	d := h.d
	d.Router.Get("/api/calls/export", h.exportCalls, d.RequireAuth)
	d.Router.Get("/api/calls/filters", h.callFilters, d.RequireAuth)
}

// ExportMax is the most calls one export holds.
const ExportMax = 100_000

// exportBatch is how many calls the export reads at once.
const exportBatch = 1000

// exportColumns are the CSV's columns, in order.
var exportColumns = []string{
	"id", "started_at", "answered_at", "ended_at", "direction", "department_id", "from_number", "from_name",
	"from_extension_id", "to_number", "to_name", "to_extension_id", "answered_extension_id", "trunk_id", "did",
	"caller_id_presented", "anonymous", "emergency", "ring_ms", "talk_ms", "outcome", "ended_by", "cause", "help_line",
}

func boolCell(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// exportCalls answers the journal as a CSV file, newest first, with the
// filters of GET /api/calls and at most ExportMax calls. The export is
// written to the audit log.
func (h *handlers) exportCalls(w http.ResponseWriter, r *http.Request) {
	f, ok := h.CallFilter(w, r)
	if !ok {
		return
	}
	acc, err := h.callNameAccess(r)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	allowedQueue, err := h.queueFilterAllowed(r, f.QueueID, acc)
	if err != nil {
		routeutil.Internal(w, r, "queue filter", err)
		return
	}
	scope := authn.Grants(r).Scope("call.view")
	ctx := r.Context()
	var rows [][]string
	total := 0
	// One state of the journal for every batch: a call written meanwhile
	// would move the later ones
	err = h.d.Store.InSnapshot(ctx, func(tx *store.Tx) error {
		for offset := 0; allowedQueue && offset < ExportMax; offset += exportBatch {
			batch, n, err := calling.ListCalls(ctx, tx, scope, f, min(exportBatch, ExportMax-offset), offset)
			if err != nil {
				return err
			}
			total = n
			for _, c := range batch {
				answered, ended := "", ""
				if c.AnsweredAt != nil {
					answered = exportfile.Time(c.AnsweredAt.Time)
				}
				if c.EndedAt != nil {
					ended = exportfile.Time(c.EndedAt.Time)
				}
				rows = append(rows, []string{
					c.ID, exportfile.Time(c.StartedAt.Time), answered, ended, c.Direction, c.DepartmentID,
					exportfile.Text(c.FromNumber), exportfile.Text(c.FromName), c.FromExtensionID, exportfile.Text(c.ToNumber),
					exportfile.Text(c.ToName), c.ToExtensionID, c.AnsweredExtensionID, c.TrunkID, exportfile.Text(c.DID),
					exportfile.Text(c.CallerIDPresented), boolCell(c.Anonymous), boolCell(c.Emergency), exportfile.Int(c.RingMS),
					exportfile.Int(c.TalkMS), c.Outcome, c.EndedBy, exportfile.Int(int64(c.Cause)), boolCell(c.HelpLine),
				})
			}
			if len(batch) < exportBatch {
				break
			}
		}
		return nil
	})
	if err != nil {
		routeutil.Internal(w, r, "export", err)
		return
	}
	body, err := exportfile.CSV(exportColumns, rows)
	if err != nil {
		routeutil.Internal(w, r, "export", err)
		return
	}
	_ = auditlog.Write(ctx, h.d.Store, authn.Actor(r), auditlog.Entry{Action: "call.exported", TargetType: "call",
		Details: map[string]any{"rows": len(rows), "matching": total, "filters": filterDetails(f)}})
	name := exportfile.Name("calls", "csv", time.Now())
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

// filterDetails are the filters an export used, for its audit entry.
func filterDetails(f calling.CallFilter) map[string]string {
	out := map[string]string{}
	for k, v := range map[string]string{
		"extension_id": f.ExtensionID, "direction": f.Direction, "outcome": f.Outcome, "trunk_id": f.TrunkID,
		"number": f.Number, "q": f.Query, "queue_id": f.QueueID, "department_id": f.DepartmentID, "ended_by": f.EndedBy,
		"tag": f.Tag,
	} {
		if v != "" {
			out[k] = v
		}
	}
	if f.Missed {
		out["missed"] = "true"
	}
	if f.Recorded {
		out["recorded"] = "true"
	}
	if f.OnlyOwn {
		out["own"] = "true"
	}
	if !f.From.IsZero() {
		out["from"] = exportfile.Time(f.From)
	}
	if !f.To.IsZero() {
		out["to"] = exportfile.Time(f.To)
	}
	return out
}

// choice is one entry of a filter: an id and what people read.
type choice struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Number string `json:"number"`
}

type callFilters struct {
	Departments []choice `json:"departments"`
	Extensions  []choice `json:"extensions"`
	Trunks      []choice `json:"trunks"`
	Queues      []choice `json:"queues"`
}

// filterMax bounds each list of choices.
const filterMax = 1000

// callFilters answers the departments, extensions, trunks and queues the call log
// can filter by and names in its rows: those of the departments call.view
// reaches, one's own extension, the trunks for anyone who sees calls of a
// department, and the queues the person may see.
func (h *handlers) callFilters(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope := authn.Grants(r).Scope("call.view")
	acc, err := h.callNameAccess(r)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	out := callFilters{Departments: []choice{}, Extensions: []choice{}, Trunks: []choice{}, Queues: []choice{}}
	if !scope.None() {
		deps, _, err := access.ListDepartments(ctx, h.d.Store, scope, filterMax, 0)
		if err != nil {
			routeutil.Internal(w, r, "filters", err)
			return
		}
		for _, d := range deps {
			out.Departments = append(out.Departments, choice{ID: idText(d.ID), Name: d.Name})
		}
		trunks, _, err := calling.ListTrunks(ctx, h.d.Store, acc.TrunkScope, filterMax, 0)
		if err != nil {
			routeutil.Internal(w, r, "filters", err)
			return
		}
		for _, t := range trunks {
			out.Trunks = append(out.Trunks, choice{ID: idText(t.ID), Name: t.Name})
		}
	}
	exts, _, err := calling.ListExtensions(ctx, h.d.Store, scope, calling.ExtensionFilter{}, filterMax, 0)
	if err != nil {
		routeutil.Internal(w, r, "filters", err)
		return
	}
	seen := map[string]bool{}
	for _, x := range exts {
		seen[idText(x.ID)] = true
		out.Extensions = append(out.Extensions, choice{ID: idText(x.ID), Name: x.Name, Number: x.Number})
	}
	if own, ok := h.ownExtension(r); ok && !seen[idText(own.ID)] {
		out.Extensions = append([]choice{{ID: idText(own.ID), Name: own.Name, Number: own.Number}}, out.Extensions...)
	}
	queues, err := calling.ListVisibleQueues(ctx, h.d.Store, acc.OwnExtensionID, acc.MaySeeQueue)
	if err != nil {
		routeutil.Internal(w, r, "queues", err)
		return
	}
	for _, q := range queues {
		if len(out.Queues) >= filterMax {
			break
		}
		out.Queues = append(out.Queues, choice{ID: idText(q.ID), Name: q.Name, Number: q.Number})
	}
	kit.OK(w, r, out)
}
