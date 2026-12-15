package calling

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// No internal number may read as an emergency call (P153): the engine
// reads an emergency number, also behind an outside line an outbound rule
// takes off, before it looks for an extension, so a colleague at 9110
// would turn into a call to the police with an outside-line 9.

// numberReader reads internal numbers through the outside lines of every
// company's rules (P153a): the failsafe reads them so for every caller,
// because with the server down nothing knows the caller's company.
type numberReader struct {
	plan  *numbering.Plan
	rules []engine.OutboundRule
	read  func(string) (string, bool)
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
	return &numberReader{plan: plan, rules: rules, read: plan.EmergencyReading(engine.AllOutsideLines(rules))}, nil
}

// emergency reports whether an internal number reads as an emergency
// number, and which.
func (nr *numberReader) emergency(number string) (string, bool) { return nr.read(number) }

// lockNumbering makes the saves that can make an internal number read as
// an emergency number wait for each other until the end of the
// transaction on PostgreSQL: a number, a rule's outside line, a dial code
// and the country (P153). Each checks after taking it. SQLite has one
// writer, so it takes nothing there.
func lockNumbering(ctx context.Context, tx *store.Tx) error {
	return LockNumbering(ctx, tx)
}

// LockNumbering is lockNumbering for the parts that save dial codes.
func LockNumbering(ctx context.Context, tx *store.Tx) error {
	if tx.Pick("", "postgres") == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(?, 0)`, numberingLockClass)
	return err
}

// numberingLockClass is the class of lockNumbering's transaction lock.
const numberingLockClass = 1314153153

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
		if n, ok := nr.emergency(c.Number); ok {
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
// internal numbers or dial codes read as emergency numbers that did not
// before: the refusal names them, as far as the saver may see them (a
// department's own numbers, when only its numbers are named; else only
// that a number on this server would). A clash the server holds already
// stays as it is.
func newClashes(ctx context.Context, q store.Querier, before, after *numberReader, refusal string, own *int64, codes bool) error {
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
	elsewhere := false
	for _, c := range now {
		if old[c.Number] {
			continue
		}
		if own != nil && c.DepartmentID != *own {
			elsewhere = true
			continue
		}
		numbers = append(numbers, c.Number)
	}
	if codes {
		codesBefore, err := featureCodeClashes(ctx, q, before.plan, before.rules)
		if err != nil {
			return err
		}
		codesAfter, err := featureCodeClashes(ctx, q, after.plan, after.rules)
		if err != nil {
			return err
		}
		for _, c := range codesAfter {
			if !slices.Contains(codesBefore, c) {
				numbers = append(numbers, c.Code)
			}
		}
	}
	switch {
	case len(numbers) > 0:
		return numbersProblem(refusal, numbers)
	case elsewhere:
		return ErrServerNumbersEmergency
	}
	return nil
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

// featureCodeClashes lists the saved dial codes that clash with the plan's
// emergency numbers (numbering.Plan.CodeClash), also behind the outside
// lines of every company's rules, by feature.
func featureCodeClashes(ctx context.Context, q store.Querier, plan *numbering.Plan, rules []engine.OutboundRule) ([]DialCodeClash, error) {
	via := plan.EmergencyReading(engine.AllOutsideLines(rules))
	rows, err := q.Query(ctx, `SELECT feature, code FROM feature_codes WHERE code <> '' ORDER BY feature`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DialCodeClash{}
	for rows.Next() {
		var c DialCodeClash
		if err := rows.Scan(&c.Feature, &c.Code); err != nil {
			return nil, err
		}
		if _, emergency := via(c.Code); emergency || plan.CodeClash(c.Code, FeatureTakesDigits(c.Feature)) {
			out = append(out, c)
		}
	}
	return out, rows.Err()
}

// outsideLineCount is how many different outside lines rules make: a
// prefix, the digits a rule takes off and what it puts in front. The
// failsafe writes each of them once (P153b), so this is the number the
// cap, the refusal and the docs speak of.
func outsideLineCount(rules []engine.OutboundRule) int {
	return len(engine.AllOutsideLines(rules))
}

// EmergencyNumberFor reports whether a number a caller of the department
// dials reads as an emergency number, also behind the outside lines of
// the rules that apply to them, as the engine reads it (engine.Decide).
func EmergencyNumberFor(ctx context.Context, q store.Querier, number string, department int64) (bool, error) {
	plan, err := Plan(ctx, q)
	if err != nil {
		return false, err
	}
	rules, err := outsideRules(ctx, q)
	if err != nil {
		return false, err
	}
	_, ok := plan.EmergencyVia(number, engine.OutsideLines(rules, idText(department)))
	return ok, nil
}
