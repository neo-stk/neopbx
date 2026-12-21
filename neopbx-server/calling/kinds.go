package calling

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Helpers for the parts that own internal numbers and destinations of
// their own (ring groups, queues, ...), next to RegisterDestinationKind.

func init() {
	// A ring group whose no-answer destination goes ends its unanswered
	// calls instead (package ringgroups). The columns are registered here,
	// with the tables of core calling, because they exist in every store
	// whether or not the package is linked in.
	RegisterDestinationColumns(DestinationColumns{Table: "ring_groups",
		KindColumn: "no_answer_destination_kind", IDColumn: "no_answer_destination_id", OnRelease: ReleaseClear,
		Department: "department_id", Owner: "ring_group"})
	// A ring group's office hours let their destinations go the same way
	// (#316).
	for _, c := range []string{"closed", "break", "holiday"} {
		RegisterDestinationColumns(DestinationColumns{Table: "ring_groups", KindColumn: c + "_kind", IDColumn: c + "_id",
			OnRelease: ReleaseClear, Department: "department_id", Owner: "ring_group"})
	}
	// A route point whose fallback goes ends the calls nobody routed
	// (package routepoints).
	RegisterDestinationColumns(DestinationColumns{Table: "route_points",
		KindColumn: "fallback_destination_kind", IDColumn: "fallback_destination_id", OnRelease: ReleaseClear,
		Department: "department_id", Owner: "route_point"})
	// A live chat widget whose chat or call destination goes shows its
	// offline form and offers no call (package widget).
	for _, c := range []string{"destination", "call_destination"} {
		RegisterDestinationColumns(DestinationColumns{Table: "chat_widgets", KindColumn: c + "_kind", IDColumn: c + "_id",
			OnRelease: ReleaseClear, Department: "department_id"})
	}
	// The chat's SMS numbers and the external conversations that wait for
	// a destination (package chat): a destination that goes clears them,
	// and their messages reach the chat's supervisors only.
	for _, table := range []string{"chat_sms_numbers", "chat_conversations"} {
		RegisterDestinationColumns(DestinationColumns{Table: table, KindColumn: "destination_kind", IDColumn: "destination_id",
			OnRelease: ReleaseClear, Department: "department_id"})
	}
	// An SMS number's closed destination goes the same way: outside its
	// office hours new conversations then wait for its destination (#517).
	RegisterDestinationColumns(DestinationColumns{Table: "chat_sms_numbers", KindColumn: "closed_kind", IDColumn: "closed_id",
		OnRelease: ReleaseClear, Department: "department_id"})
}

var numberNames = struct {
	sync.RWMutex
	tables map[string]string
}{tables: map[string]string{}}

// RegisterNumberNames names the table of a kind that takes internal
// numbers, a table with the columns id and name, so the number space
// (ListNumbers, Lookup) shows the name of what owns a number. A package
// calls it from init.
func RegisterNumberNames(kind, table string) {
	numberNames.Lock()
	defer numberNames.Unlock()
	numberNames.tables[kind] = `(SELECT x.name FROM ` + table + ` x WHERE x.id = n.owner_id)`
}

// RegisterNumberNameSQL names what owns a number of kind with a
// subquery of its own, for a kind whose name is not one column: it reads
// the owner's id from n.owner_id. A package calls it from init.
func RegisterNumberNameSQL(kind, subquery string) {
	numberNames.Lock()
	defer numberNames.Unlock()
	numberNames.tables[kind] = subquery
}

// unnumbered are the subqueries of destinations that take no internal
// number, by kind.
var unnumbered = struct {
	sync.RWMutex
	queries map[string]string
}{queries: map[string]string{}}

// RegisterUnnumberedDestinations adds the destinations of a kind that have
// no row in the number space to the ones people pick (ListDestinations):
// a subquery with the columns kind, owner_id, number (what people know it
// by, or ”) and department_id. A package calls it from init.
func RegisterUnnumberedDestinations(kind, subquery string) {
	unnumbered.Lock()
	defer unnumbered.Unlock()
	unnumbered.queries[kind] = subquery
}

// destinationsSQL is every destination people can pick: the number space
// and the destinations without a number of their own.
func destinationsSQL() string {
	unnumbered.RLock()
	defer unnumbered.RUnlock()
	sql := `SELECT kind, owner_id, number, department_id FROM numbers`
	for _, k := range slices.Sorted(maps.Keys(unnumbered.queries)) {
		sql += ` UNION ALL ` + unnumbered.queries[k]
	}
	return sql
}

// numberNameSQL is the expression ListNumbers and Lookup use for the name
// of a number's owner.
func numberNameSQL() string {
	numberNames.RLock()
	defer numberNames.RUnlock()
	if len(numberNames.tables) == 0 {
		return `COALESCE(e.name, '')`
	}
	kinds := make([]string, 0, len(numberNames.tables))
	for k := range numberNames.tables {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	expr := `CASE`
	for _, k := range kinds {
		expr += ` WHEN n.kind = '` + k + `' THEN ` + numberNames.tables[k]
	}
	return `COALESCE(` + expr + ` ELSE e.name END, '')`
}

// CheckDestination checks a destination a later feature stores: its kind
// exists, the record exists, and in multi-company mode it lies in the
// department. A nil destination passes.
func CheckDestination(ctx context.Context, q store.Querier, d *Destination, departmentID int64) error {
	return checkDestinationIn(ctx, q, d, departmentID)
}

// CheckName checks a name people give a record, as every record of core
// calling does.
func CheckName(name string) error { return checkName(name) }
