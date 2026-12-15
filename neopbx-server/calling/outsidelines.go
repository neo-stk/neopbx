package calling

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// No internal number may read as an emergency call (P153): the engine
// reads an emergency number, also behind an outside line an outbound rule
// takes off, before it looks for an extension, so a colleague at 9110
// would turn into a call to the police with an outside-line 9.

// numberReader reads internal numbers as the callers who can dial them
// read them: in multi-company mode a company's callers, through the rules
// for everyone and the company's own; else every caller, through every
// rule.
type numberReader struct {
	plan   *numbering.Plan
	multi  bool
	rules  []engine.OutboundRule
	byDept map[string]func(string) (string, bool)
}

// outsideRules reads the outbound rules that take digits off, as the
// engine's rules for the outside lines.
func outsideRules(ctx context.Context, q store.Querier) ([]engine.OutboundRule, error) {
	rows, err := q.Query(ctx, `SELECT id, department_id, prefix, strip_digits, prepend FROM outbound_rules WHERE strip_digits > 0 ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []engine.OutboundRule
	for rows.Next() {
		var id int64
		var dept *int64
		var r engine.OutboundRule
		if err := rows.Scan(&id, &dept, &r.Prefix, &r.StripDigits, &r.Prepend); err != nil {
			return nil, err
		}
		r.ID = idText(id)
		if dept != nil {
			r.DepartmentID = idText(*dept)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// newNumberReader reads with the plan and the rules given, or the
// server's when nil.
func newNumberReader(ctx context.Context, q store.Querier, plan *numbering.Plan, rules []engine.OutboundRule) (*numberReader, error) {
	var err error
	if plan == nil {
		if plan, err = Plan(ctx, q); err != nil {
			return nil, err
		}
	}
	if rules == nil {
		if rules, err = outsideRules(ctx, q); err != nil {
			return nil, err
		}
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return nil, err
	}
	return &numberReader{plan: plan, multi: multi, rules: rules, byDept: map[string]func(string) (string, bool){}}, nil
}

// emergency reports whether an internal number of a department reads as
// an emergency number for those who can dial it, and which.
func (nr *numberReader) emergency(number string, department int64) (string, bool) {
	key := ""
	if nr.multi {
		key = idText(department)
	}
	read, ok := nr.byDept[key]
	if !ok {
		lines := engine.AllOutsideLines(nr.rules)
		if nr.multi {
			lines = engine.OutsideLines(nr.rules, key)
		}
		read = nr.plan.EmergencyReading(lines)
		nr.byDept[key] = read
	}
	return read(number)
}

// NumberClash is an internal number that reads as an emergency number for
// those who can dial it: saved before such a number was refused, or under
// other rules or another country. Emergency wins: dialling it calls the
// emergency services.
type NumberClash struct {
	Number       string `json:"number"`
	Kind         string `json:"kind"`
	DepartmentID int64  `json:"department_id,string"`
	Emergency    string `json:"emergency"`
}

// clashes lists the internal numbers the reader reads as emergency
// numbers, by number.
func (nr *numberReader) clashes(ctx context.Context, q store.Querier) ([]NumberClash, error) {
	rows, err := q.Query(ctx, `SELECT number, kind, department_id FROM numbers ORDER BY number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NumberClash{}
	for rows.Next() {
		var c NumberClash
		if err := rows.Scan(&c.Number, &c.Kind, &c.DepartmentID); err != nil {
			return nil, err
		}
		if n, ok := nr.emergency(c.Number, c.DepartmentID); ok {
			c.Emergency = n
			out = append(out, c)
		}
	}
	return out, rows.Err()
}

// NumberClashes lists the internal numbers that call the emergency
// services when dialled, with the server's plan and rules.
func NumberClashes(ctx context.Context, q store.Querier) ([]NumberClash, error) {
	nr, err := newNumberReader(ctx, q, nil, nil)
	if err != nil {
		return nil, err
	}
	return nr.clashes(ctx, q)
}

// newClashes refuses a change of the plan or the rules that makes
// internal numbers read as emergency numbers that did not before: the
// refusal names them. A clash the server holds already stays as it is.
func newClashes(ctx context.Context, q store.Querier, before, after *numberReader, refusal string) error {
	was, err := before.clashes(ctx, q)
	if err != nil {
		return err
	}
	now, err := after.clashes(ctx, q)
	if err != nil {
		return err
	}
	old := map[string]bool{}
	for _, c := range was {
		old[c.Number] = true
	}
	var numbers []string
	for _, c := range now {
		if !old[c.Number] {
			numbers = append(numbers, c.Number)
		}
	}
	if len(numbers) == 0 {
		return nil
	}
	return numbersProblem(refusal, numbers)
}

// numbersProblem is a conflict that names internal numbers, at most ten
// of them and how many more.
func numbersProblem(code string, numbers []string) error {
	slices.Sort(numbers)
	shown := numbers
	if len(shown) > 10 {
		shown = append(slices.Clone(shown[:10]), "+"+strconv.Itoa(len(numbers)-10))
	}
	p := conflict(code).(*Problem)
	p.Vars = map[string]string{"numbers": strings.Join(shown, ", ")}
	return p
}

// DialCodeIsEmergency reports whether a dial code reads as an emergency
// number for some caller, also behind an outside line of any rule: no
// caller could run it (P153).
func DialCodeIsEmergency(ctx context.Context, q store.Querier, code string) (bool, error) {
	plan, err := Plan(ctx, q)
	if err != nil {
		return false, err
	}
	rules, err := outsideRules(ctx, q)
	if err != nil {
		return false, err
	}
	_, ok := plan.EmergencyVia(code, engine.AllOutsideLines(rules))
	return ok, nil
}
