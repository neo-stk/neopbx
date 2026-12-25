package lookup

import (
	"context"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonebook"
)

// EngineNames is the call engine's CallerNames (engine.CallerNames): the
// company phonebook of the call's department first, then the
// department's providers, through Resolve like every other lookup.
func (s *Service) EngineNames() engine.CallerNames { return engineNames{s} }

type engineNames struct{ s *Service }

func (n engineNames) CallerName(ctx context.Context, department, number string, onServer bool) string {
	id, err := strconv.ParseInt(department, 10, 64)
	if err != nil {
		return ""
	}
	r, err := n.s.Resolve(ctx, Query{E164: number, Departments: []int64{id}, Book: n.s.CompanyBook(id), NoProviders: onServer})
	if err != nil {
		n.s.log.Warn("lookup: the name of a call", "err", err)
		return ""
	}
	return r.Name()
}

// CompanyBook is a Query's Book over a department's company phonebook.
func (s *Service) CompanyBook(department int64) func(ctx context.Context, e164 string) (BookMatch, bool, error) {
	return func(ctx context.Context, e164 string) (BookMatch, bool, error) {
		m, found, err := phonebook.CompanyLookup(ctx, s.db, department, e164)
		if err != nil || !found {
			return BookMatch{}, false, err
		}
		return BookMatch{Source: m.Entry.Scope, EntryID: m.Entry.ID, Name: m.Entry.Name(), Company: m.Entry.Company, Kind: m.Kind, LastDigits: m.LastDigits}, true, nil
	}
}
