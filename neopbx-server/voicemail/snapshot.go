package voicemail

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// snapshot is one reading of the boxes, for the engine's loop, which must
// not wait for the database.
type snapshot struct {
	settings Settings
	boxes    map[int64]Box
	// byExtension maps an extension id to its box, byExtNumber an
	// extension's number to it, byNumber a shared box's number to it.
	byExtension map[int64]int64
	byExtNumber map[string]int64
	byNumber    map[string]int64
	// memberOf maps an extension to the shared boxes it listens to.
	memberOf map[int64][]int64
	// names maps an extension to the folder of the name its person
	// recorded.
	names    map[int64]string
	deptLang map[int64]string
	deptZone map[int64]*time.Location
	// multiCompany is set in multi-company mode: the menu then lets a
	// caller into the boxes of the menu's department only.
	multiCompany bool
	// mailboxSig changes when the set of extensions with a lamp changes.
	mailboxSig string
	// boxSig changes when a box comes or goes or changes its number or
	// company: what calling's directory keeps of it.
	boxSig string
}

func loadSnapshot(ctx context.Context, q store.Querier, set Settings) (*snapshot, error) {
	boxes, err := allBoxes(ctx, q)
	if err != nil {
		return nil, err
	}
	snap := &snapshot{settings: set, boxes: map[int64]Box{}, byExtension: map[int64]int64{}, byExtNumber: map[string]int64{},
		byNumber: map[string]int64{}, memberOf: map[int64][]int64{}, deptLang: map[int64]string{}, deptZone: map[int64]*time.Location{}}
	var sig []string
	for _, b := range boxes {
		snap.boxes[b.ID] = b
		sig = append(sig, fmt.Sprint(b.ID, "/", b.DepartmentID, "/", b.Number))
		switch {
		case b.ExtensionID != nil:
			snap.byExtension[*b.ExtensionID] = b.ID
			if b.Number != "" {
				snap.byExtNumber[b.Number] = b.ID
			}
		case b.Kind == BoxShared && b.Number != "":
			snap.byNumber[b.Number] = b.ID
		}
		if b.Kind == BoxShared {
			for _, m := range b.Listeners {
				if id, ok := parseID(m); ok {
					snap.memberOf[id] = append(snap.memberOf[id], b.ID)
				}
			}
		}
	}
	sort.Strings(sig)
	snap.boxSig = strings.Join(sig, ",")
	snap.names = map[int64]string{}
	named, err := q.Query(ctx, `SELECT b.extension_id, g.folder FROM voicemail_greetings g JOIN voicemail_boxes b ON b.id = g.box_id
		WHERE g.kind = ? AND b.extension_id IS NOT NULL`, GreetingName)
	if err != nil {
		return nil, err
	}
	defer named.Close()
	for named.Next() {
		var ext int64
		var folder string
		if err := named.Scan(&ext, &folder); err != nil {
			return nil, err
		}
		if !isWaitingGreeting(folder) {
			snap.names[ext] = folder
		}
	}
	if err := named.Err(); err != nil {
		return nil, err
	}
	named.Close()
	rows, err := q.Query(ctx, `SELECT id, language, time_zone FROM departments`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var lang, zone string
		if err := rows.Scan(&id, &lang, &zone); err != nil {
			return nil, err
		}
		snap.deptLang[id] = lang
		if zone != "" {
			if loc, err := time.LoadLocation(zone); err == nil {
				snap.deptZone[id] = loc
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if snap.multiCompany, err = access.MultiCompany(ctx, q); err != nil {
		return nil, err
	}
	var exts []string
	for ext := range snap.lamps() {
		exts = append(exts, fmt.Sprint(ext))
	}
	sort.Strings(exts)
	snap.mailboxSig = strings.Join(exts, ",")
	return snap, nil
}

// extensionBox returns the box of an extension.
func (s *snapshot) extensionBox(ext int64) (Box, bool) {
	id, ok := s.byExtension[ext]
	if !ok {
		return Box{}, false
	}
	b, ok := s.boxes[id]
	return b, ok
}

// lamps returns the new and heard counts of every extension that has a
// lamp: its own box, if it is on, and the shared boxes it listens to.
func (s *snapshot) lamps() map[int64][2]int {
	out := map[int64][2]int{}
	for ext, id := range s.byExtension {
		b := s.boxes[id]
		if !b.Enabled {
			continue
		}
		out[ext] = [2]int{b.NewMessages, b.TotalMessages - b.NewMessages}
	}
	for ext, ids := range s.memberOf {
		n := out[ext]
		for _, id := range ids {
			b := s.boxes[id]
			if !b.Enabled {
				continue
			}
			n[0] += b.NewMessages
			n[1] += b.TotalMessages - b.NewMessages
		}
		out[ext] = n
	}
	return out
}

// boxByNumber finds the box a caller means by a number: an extension's or
// a shared box's.
func (s *snapshot) boxByNumber(number string) (Box, bool) {
	if id, ok := s.byExtNumber[number]; ok {
		return s.boxes[id], true
	}
	if id, ok := s.byNumber[number]; ok {
		return s.boxes[id], true
	}
	return Box{}, false
}

// zone is the time zone of a department, the server's when it has none.
func (s *snapshot) zone(dept int64) *time.Location {
	if loc := s.deptZone[dept]; loc != nil {
		return loc
	}
	return serverzone.Location()
}
