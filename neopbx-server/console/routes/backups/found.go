package backups

import (
	"context"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/ivrmenus"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/music"
)

// maxFound is how many files one request takes in or removes: a recording's
// copy is read from its target for it.
const maxFound = 50

// foundTime is how long one request works.
const foundTime = 10 * time.Minute

// registerFound adds the files without an entry (package found): what the
// server has and a restored database does not know. To look needs
// backup.view; to take them in or remove them backup.restore, a signed-in
// person and the step-up, as for the restore they come from.
func (h *handlers) registerFound(d *kit.Deps, view, restore kit.Middleware) {
	var sources []found.Source
	if d.Voicemail != nil {
		sources = append(sources, d.Voicemail.Found())
	}
	if d.Fax != nil {
		sources = append(sources, d.Fax.Found())
	}
	if d.Recording != nil {
		sources = append(sources, d.Recording.Found())
	}
	if d.Media != nil {
		sources = append(sources, d.Media.Found(), music.New(d.Store, d.Media).Found())
	}
	if d.Config != nil && d.Config.MediaDir != "" {
		sources = append(sources, chat.FoundFiles(d.Store, filepath.Join(d.Config.MediaDir, chat.FilesFolder)), ivr.Found(d.Store, &ivr.Recordings{Dir: ivrmenus.GreetingsDir(d.Config)}))
	}
	sources = append(sources, d.FoundSources...)
	d.Found = found.New(found.Options{DB: d.Store, Now: h.a.Now, Sources: sources, Targets: func(ctx context.Context) ([]found.TargetRef, error) {
		list, err := h.svc.Targets(ctx)
		var out []found.TargetRef
		for _, t := range list {
			if t.Enabled {
				out = append(out, found.TargetRef{ID: t.ID, Name: t.Name})
			}
		}
		return out, err
	}})
	signedIn := routeutil.RestoreNeedsConsole(h.a, "api_errors.found_files_need_console", "found_files_need_console")
	d.Router.Get("/api/backups/found-files", h.foundFiles, view)
	d.Router.Post("/api/backups/found-files/adopt", h.adoptFound, restore, signedIn)
	d.Router.Post("/api/backups/found-files/remove", h.removeFound, restore, signedIn)
	if d.Jobs != nil {
		d.Job("files without an entry", d.Found.Run)
		d.Job("database mark", func(ctx context.Context) {
			id, err := bridges.ServerID(ctx, d.Store)
			if err != nil {
				logging.Logf("backup", "ERROR: read the server's id: %v; a database that is put back by hand is not noticed", err)
				return
			}
			found.Run(ctx, d.Store, d.Config.DataDir, id)
		})
	}
}

// foundPage is GET /api/backups/found-files.
type foundPage struct {
	Items  []found.Item `json:"items"`
	Total  int          `json:"total"`
	Limit  int          `json:"limit"`
	Offset int          `json:"offset"`
	// DatabaseFrom is the moment the restored database is from, NoticedAt
	// when the server saw it, KeptUntil until when it deletes none of the
	// files by itself; all null when no restore left any.
	DatabaseFrom *httpx.Time `json:"database_from"`
	NoticedAt    *httpx.Time `json:"noticed_at"`
	KeptUntil    *httpx.Time `json:"kept_until"`
	// LookedAt is the last look, null before the first.
	LookedAt *httpx.Time `json:"looked_at"`
	// NotLookedAt are the places that did not answer.
	NotLookedAt []found.NotLooked `json:"not_looked_at"`
}

func (h *handlers) foundFiles(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	last := h.d.Found.Last()
	out := foundPage{Items: []found.Item{}, Total: len(last.Items), Limit: limit, Offset: offset, NotLookedAt: []found.NotLooked{},
		LookedAt: routeutil.TimeOrNil(last.LookedAt)}
	out.NotLookedAt = append(out.NotLookedAt, last.NotLooked...)
	for i := offset; i < len(last.Items) && i < offset+limit; i++ {
		out.Items = append(out.Items, last.Items[i])
	}
	if g := last.Gap; g != nil {
		out.DatabaseFrom, out.NoticedAt, out.KeptUntil = routeutil.TimeOrNil(g.From), routeutil.TimeOrNil(g.SeenAt), routeutil.TimeOrNil(g.Until)
	}
	kit.OK(w, r, out)
}

// foundFailure is a file that stayed as it was.
type foundFailure struct {
	ID    string `json:"id"`
	Code  string `json:"code"`
	Error string `json:"error"`
}

func (h *handlers) adoptFound(w http.ResponseWriter, r *http.Request) {
	h.changeFound(w, r, h.d.Found.Adopt, nil)
}

func (h *handlers) removeFound(w http.ResponseWriter, r *http.Request) {
	h.changeFound(w, r, h.d.Found.Remove, mayRemove)
}

// mayRemove: a recording of a call or a meeting is deleted with
// recording.delete, also one without an entry.
func mayRemove(r *http.Request, ids []string) bool {
	return authn.Grants(r).HasSystem("recording.delete") || !slices.ContainsFunc(ids, func(id string) bool {
		return strings.HasPrefix(id, found.KindRecording+":") || strings.HasPrefix(id, found.KindMeetingRecording+":")
	})
}

func (h *handlers) changeFound(w http.ResponseWriter, r *http.Request, do func(context.Context, []string, auditlog.Actor) (int, []found.Failure, error), may func(*http.Request, []string) bool) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if len(in.IDs) == 0 || len(in.IDs) > maxFound {
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.found_files_count", kit.Vars{"max": strconv.Itoa(maxFound)}), "found_files_count")
		return
	}
	if may != nil && !may(r, in.IDs) {
		routeutil.ForbiddenServer(w, r, "recording.delete")
		return
	}
	// Once asked for it is finished, also when the browser goes away
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), foundTime)
	defer cancel()
	n, failed, err := do(ctx, in.IDs, authn.Actor(r))
	if err != nil {
		routeutil.Internal(w, r, "files without an entry", err)
		return
	}
	out := struct {
		Done   int            `json:"done"`
		Failed []foundFailure `json:"failed"`
	}{n, []foundFailure{}}
	for _, f := range failed {
		code := found.Code(f.Err)
		out.Failed = append(out.Failed, foundFailure{ID: f.ID, Code: code, Error: kit.T(r, "api_errors."+code, nil)})
	}
	kit.OK(w, r, out)
}
