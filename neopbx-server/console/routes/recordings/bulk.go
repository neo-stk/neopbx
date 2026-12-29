package recordings

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
	"github.com/neodeskapp/neopbx/neopbx-server/humanize"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// Actions on several recordings (#415). Each recording is held against
// the same rules as alone, and each writes its own audit entry.
//
// A delete goes through the recordings one by one and answers what became
// of each, so a recording the person may not delete never stops the
// others and never goes unsaid. A download is all or nothing: a ZIP file
// that quietly lacks a call helps nobody.

// bulkMax is the most recordings one request names or takes.
const bulkMax = 200

// zipMaxBytes is the most audio one ZIP file holds. A variable so tests
// can lower it.
var zipMaxBytes int64 = 2 << 30

// bulkTime is how long a delete works before it answers with what is left;
// removing files from an archive elsewhere takes its time.
const bulkTime = 20 * time.Second

// removeTime is how long the deletion of one recording may take.
const removeTime = 2 * time.Minute

// What became of a recording in a delete.
const (
	resultDeleted   = "deleted"
	resultNotFound  = "not_found"
	resultForbidden = "forbidden"
	resultNotReady  = "not_ready"
	resultFailed    = "failed"
	resultPending   = "pending"
)

type bulkItem struct {
	ID     string `json:"id"`
	Result string `json:"result"`
}

type bulkAnswer struct {
	// Matched is how many recordings the request is about.
	Matched int `json:"matched"`
	Deleted int `json:"deleted"`
	// Remaining still wait: the same request again goes on with them.
	Remaining int        `json:"remaining"`
	Items     []bulkItem `json:"items"`
}

// checkIDs refuses no ids, too many and one given twice.
func checkIDs(w http.ResponseWriter, r *http.Request, ids []string) bool {
	seen := map[string]bool{}
	ok := len(ids) > 0 && len(ids) <= bulkMax
	for _, id := range ids {
		ok = ok && id != "" && !seen[id]
		seen[id] = true
	}
	if !ok {
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.recordings_choice_invalid", kit.Vars{"max": bulkMax}), "recordings_choice_invalid")
	}
	return ok
}

// mayDelete reports whether recording.delete reaches the recording's
// department; a recording of no department needs it from a system role.
func mayDelete(r *http.Request, row recording.Row) bool {
	g := authn.Grants(r)
	if n, ok := routeutil.ParseID(row.DepartmentID); ok {
		return g.HasIn("recording.delete", n)
	}
	return g.Scope("recording.delete").All
}

// remove deletes one recording in run with its audit entries, which are
// written with it or it stays. The second one names a copy that was left on
// its target, which it returns. A deletion that fails has an entry too: the
// server tries it again later, in the name of who asked.
func (h *handlers) remove(r *http.Request, run *recording.Removal, row recording.Row) (*recording.Copy, error) {
	// Asked for once, it goes on when the person leaves the page
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), removeTime)
	defer cancel()
	r = r.WithContext(ctx)
	dept := deptOf(row.DepartmentID)
	details := map[string]any{"call_id": row.CallID, "started_at": row.StartedAt}
	var left *recording.Copy
	run.Deleted = func(tx *store.Tx, _ recording.Row, c *recording.Copy) error {
		if err := h.audit(r, tx, auditlog.Entry{Action: "recording.deleted", TargetType: "recording", TargetID: row.ID, DepartmentID: dept, Details: details}); err != nil || c == nil {
			return err
		}
		left = c
		return h.audit(r, tx, auditlog.Entry{Action: "recording.archive_copy_left", TargetType: "recording", TargetID: row.ID, DepartmentID: dept,
			Details: map[string]any{"recording_id": row.ID, "call_id": row.CallID, "target_id": c.TargetID, "target": c.Target, "place": c.Place, "file": c.File}})
	}
	err := run.Remove(ctx, row)
	if err != nil && !errors.Is(err, recording.ErrRecordingNotFound) {
		if aerr := h.audit(r, h.d.Store, auditlog.Entry{Action: "recording.delete_failed", TargetType: "recording", TargetID: row.ID, DepartmentID: dept, Details: details}); aerr != nil {
			log.Printf("WARN: recordings: audit entry recording.delete_failed: %v", aerr)
		}
	}
	return left, err
}

// deleteMany answers POST /api/recordings/delete: the recordings ids
// names, or those the filters match that the person may delete. Filters
// need to, the moment the person looked: a recording that started after it,
// or whose call ended after it, stays. dry_run deletes nothing and names the
// matches. Only a delete by these ids is exact: the same filters also match a
// recording that was still being saved at the dry run and is finished by now.
func (h *handlers) deleteMany(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs         []string    `json:"ids"`
		Number      string      `json:"number"`
		Direction   string      `json:"direction"`
		State       string      `json:"state"`
		ExtensionID string      `json:"extension_id"`
		From        *httpx.Time `json:"from"`
		To          *httpx.Time `json:"to"`
		DryRun      bool        `json:"dry_run"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	filters := in.Number != "" || in.Direction != "" || in.State != "" || in.ExtensionID != "" || in.From != nil || in.To != nil
	if filters && in.IDs != nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.recordings_ids_or_filter", "recordings_ids_or_filter")
		return
	}
	out := bulkAnswer{Items: []bulkItem{}}
	var rows []recording.Row
	if !filters {
		if !checkIDs(w, r, in.IDs) {
			return
		}
		out.Matched = len(in.IDs)
		for _, id := range in.IDs {
			row, err := h.visible(r, id)
			result := ""
			switch {
			case errors.Is(err, recording.ErrRecordingNotFound):
				result = resultNotFound
			case err != nil:
				routeutil.Internal(w, r, "read recordings", err)
				return
			case !mayDelete(r, row):
				result = resultForbidden
			case !finished(row):
				result = resultNotReady
			}
			if result != "" {
				out.Items = append(out.Items, bulkItem{id, result})
				continue
			}
			rows = append(rows, row)
		}
	} else {
		if in.To == nil {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.recordings_to_required", "recordings_to_required")
			return
		}
		if !directionKnown(in.Direction) {
			routeutil.BadFilter(w, r, "direction")
			return
		}
		f := h.filter(r)
		f.Number, f.Direction, f.State, f.ExtensionID, f.To, f.Limit = in.Number, in.Direction, in.State, in.ExtensionID, in.To.Time, bulkMax
		f.FailedLast = true
		if in.From != nil {
			f.From = in.From.Time
		}
		// Only what may go is matched, so the count is the one to confirm
		cond, args := authn.Grants(r).Scope("recording.delete").SQL("r.department_id")
		// A call that is known to have ended after to was not there to see
		// either. When a recording was finished is not kept, so one that was
		// being saved at to matches now (the ids of a dry run do not have it)
		f.Also = "(" + cond + ") AND r.state IN (?, ?) AND (r.ended_at IS NULL OR r.ended_at < ?)"
		f.AlsoArgs = append(args, recording.StateReady, recording.StateFailed, store.TimeValue(in.To.Time))
		if in.DryRun {
			ids, err := recording.MatchingIDs(ctx, h.d.Store, f)
			if err != nil {
				routeutil.Internal(w, r, "preview recordings", err)
				return
			}
			for _, id := range ids {
				out.Items = append(out.Items, bulkItem{id, resultPending})
			}
			out.Matched, out.Remaining = len(ids), len(ids)
			kit.OK(w, r, out)
			return
		}
		var err error
		if rows, out.Matched, err = recording.List(ctx, h.d.Store, f); err != nil {
			routeutil.Internal(w, r, "list recordings", err)
			return
		}
	}
	if in.DryRun {
		out.Remaining = len(rows)
		kit.OK(w, r, out)
		return
	}
	until := h.now().Add(bulkTime)
	left := 0
	run := h.svc.NewRemoval()
	for _, row := range rows {
		item := bulkItem{row.ID, resultDeleted}
		if h.now().After(until) || ctx.Err() != nil {
			item.Result = resultPending
			left++
		} else if _, err := h.remove(r, run, row); errors.Is(err, recording.ErrRecordingNotFound) {
			// Somebody else deleted it a moment ago
			item.Result = resultNotFound
		} else if err != nil {
			log.Printf("WARN: recordings: delete %s: %v", row.ID, err)
			item.Result = resultFailed
		} else {
			out.Deleted++
		}
		out.Items = append(out.Items, item)
	}
	out.Remaining = left
	if filters {
		out.Remaining += out.Matched - len(rows)
	}
	kit.OK(w, r, out)
}

func finished(row recording.Row) bool {
	return row.State == recording.StateReady || row.State == recording.StateFailed
}

func directionKnown(v string) bool {
	switch v {
	case "", "internal", "inbound", "outbound", "emergency":
		return true
	}
	return false
}

// filter is the list's filter with the recordings the person may see.
func (h *handlers) filter(r *http.Request) recording.Filter {
	cond, args := authn.Grants(r).Scope("recording.view").SQL("r.department_id")
	f := recording.Filter{Scope: cond, ScopeArgs: args}
	f.Own = h.own(r)
	return f
}

// downloadMany answers GET /api/recordings/download?ids=a,b: the
// recordings as one ZIP file, built while it goes out. Nothing is sent
// unless every one of them exists for the person, is ready and all fit
// zipMaxBytes; each writes its audit entry before the first byte. A file
// that cannot be read later on breaks the download off, so it never looks
// complete.
func (h *handlers) downloadMany(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var ids []string
	if v := r.URL.Query().Get("ids"); v != "" {
		ids = strings.Split(v, ",")
	}
	if !checkIDs(w, r, ids) {
		return
	}
	var rows []recording.Row
	var missing, notReady []string
	var size int64
	for _, id := range ids {
		row, err := h.visible(r, id)
		if errors.Is(err, recording.ErrRecordingNotFound) {
			missing = append(missing, id)
			continue
		}
		if err != nil {
			routeutil.Internal(w, r, "read recordings", err)
			return
		}
		if row.State != recording.StateReady {
			notReady = append(notReady, id)
			continue
		}
		size += row.SizeBytes
		rows = append(rows, row)
	}
	x := humanize.ForAccount(humanize.Account{Language: kit.Lang(r), AcceptLanguage: r.Header.Get("Accept-Language")})
	refuse := func(status int, code string, vars kit.Vars) {
		kit.FailCode(w, r, status, kit.T(r, "api_errors."+code, vars), code)
	}
	switch {
	case len(missing) > 0:
		refuse(http.StatusNotFound, "recordings_not_found", kit.Vars{"ids": strings.Join(missing, ", ")})
		return
	case len(notReady) > 0:
		refuse(http.StatusConflict, "recordings_not_ready", kit.Vars{"ids": strings.Join(notReady, ", ")})
		return
	case size > zipMaxBytes:
		refuse(http.StatusRequestEntityTooLarge, "recordings_too_large", kit.Vars{"size": x.Bytes(size), "max": x.Bytes(zipMaxBytes)})
		return
	}
	if r.Method == http.MethodGet {
		err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
			for _, row := range rows {
				if err := h.audit(r, tx, auditlog.Entry{Action: "recording.downloaded", TargetType: "recording", TargetID: row.ID,
					DepartmentID: deptOf(row.DepartmentID), Details: map[string]any{"call_id": row.CallID, "together_with": len(rows) - 1}}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			routeutil.Internal(w, r, "audit", err)
			return
		}
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+exportfile.Name("recordings", "zip", h.now())+`"`)
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodGet {
		return
	}
	// Many calls take a while, but a client that stops reading holds nothing
	out := kit.NewDownload(w)
	defer out.Done()
	z := zip.NewWriter(out)
	for _, row := range rows {
		if err := h.addToZip(ctx, z, row); err != nil {
			log.Printf("WARN: recordings: the ZIP file broke off at recording %s: %v", row.ID, err)
			panic(http.ErrAbortHandler)
		}
	}
	if err := z.Close(); err != nil {
		panic(http.ErrAbortHandler)
	}
}

// addToZip writes one recording into the ZIP file, as it is: audio does
// not get smaller. Its name is the one a download alone gets in the
// console, with the time to sort by.
func (h *handlers) addToZip(ctx context.Context, z *zip.Writer, row recording.Row) error {
	rs, _, err := h.svc.Open(ctx, row)
	if err != nil {
		return err
	}
	defer rs.Close()
	name := "recording-" + row.StartedAt.Time.UTC().Format("20060102-150405") + "-" + row.ID + ".wav"
	f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: row.StartedAt.Time.UTC()})
	if err != nil {
		return err
	}
	_, err = io.Copy(f, rs)
	return err
}
