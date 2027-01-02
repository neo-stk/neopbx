// Package phonebook keeps the personal and the company phonebooks: people
// and companies outside the phone system with their numbers in E.164. The
// web caller searches them as people type, shows their names on incoming
// calls and imports and exports them as CSV and vCard. docs/phonebook.md
// describes the model and the API.
//
// A personal entry belongs to one account and nobody else sees it. A
// company entry belongs to a department (decision P14) and is seen by the
// accounts phonebook.view reaches there, and outside multi-company mode by
// everyone with phonebook.view when the department is published.
package phonebook

import (
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/numbering"
)

// The two books.
const (
	ScopePersonal = "personal"
	ScopeCompany  = "company"
)

// The kinds of a number. An entry has at most one number of each kind.
var Kinds = []string{"work", "mobile", "home", "fax", "other"}

// Limits of an entry and of an import.
const (
	MaxNameRunes    = 80
	MaxCompanyRunes = 120
	MaxEmailBytes   = 254
	MaxImportBytes  = 2 << 20
	// MaxImportEntries is how many entries one import may hold; 3CX takes
	// the same.
	MaxImportEntries = 1000
)

// Number is one number of an entry.
type Number struct {
	Kind string `json:"kind"`
	// Number is E.164: "+493023125000".
	Number string `json:"number"`
}

// Entry is one person or company in a book.
type Entry struct {
	ID           int64      `json:"id,string"`
	Scope        string     `json:"scope"`
	DepartmentID *int64     `json:"department_id,string"`
	FirstName    string     `json:"first_name"`
	LastName     string     `json:"last_name"`
	Company      string     `json:"company"`
	Email        string     `json:"email"`
	Numbers      []Number   `json:"numbers"`
	DisplayName  string     `json:"display_name"`
	CanEdit      bool       `json:"can_edit"`
	CreatedAt    httpx.Time `json:"created_at"`
	UpdatedAt    httpx.Time `json:"updated_at"`

	accountID *int64
}

// Name is what people see of an entry: first and last name, else the
// company.
func (e Entry) Name() string {
	n := strings.TrimSpace(e.FirstName + " " + e.LastName)
	if n == "" {
		return e.Company
	}
	return n
}

// Problem is a refusal with its HTTP status and code; each code has the
// text api_errors.<code> in every language file.
type Problem struct {
	Status int
	Code   string
}

func (p *Problem) Error() string { return "phonebook: " + p.Code }

// AsProblem returns the Problem in err, if there is one.
func AsProblem(err error) (*Problem, bool) {
	var p *Problem
	ok := errors.As(err, &p)
	return p, ok
}

func invalid(code string) error { return &Problem{Status: http.StatusBadRequest, Code: code} }

// The refusals of the package.
var (
	ErrNotFound          = &Problem{Status: http.StatusNotFound, Code: "phonebook_entry_not_found"}
	ErrScopeInvalid      = invalid("phonebook_scope_invalid")
	ErrDepartmentMissing = invalid("phonebook_department_missing")
	ErrNameMissing       = invalid("phonebook_name_missing")
	ErrTextTooLong       = invalid("phonebook_text_too_long")
	ErrEmailInvalid      = invalid("phonebook_email_invalid")
	ErrNumberInvalid     = invalid("phonebook_number_invalid")
	ErrNumberKind        = invalid("phonebook_number_kind_invalid")
	ErrNumbersMissing    = invalid("phonebook_numbers_missing")
	ErrImportInvalid     = invalid("phonebook_import_invalid")
	ErrImportTooMany     = invalid("phonebook_import_too_many")
	ErrImportTooLarge    = &Problem{Status: http.StatusRequestEntityTooLarge, Code: "phonebook_import_too_large"}
	ErrDuplicate         = &Problem{Status: http.StatusConflict, Code: "phonebook_duplicate"}
)

// Input is an entry as people give it: numbers in any form a person dials.
type Input struct {
	FirstName string   `json:"first_name"`
	LastName  string   `json:"last_name"`
	Company   string   `json:"company"`
	Email     string   `json:"email"`
	Numbers   []Number `json:"numbers"`
}

func validKind(k string) bool {
	for _, x := range Kinds {
		if x == k {
			return true
		}
	}
	return false
}

func cleanText(s string, max int) (string, error) {
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > max || strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", ErrTextTooLong
	}
	return s, nil
}

// Check turns an input into an entry: names trimmed, numbers in E.164
// through the server's number plan (areaCode completes a local number),
// at most one number per kind. An entry needs a name or a company and at
// least one number.
func Check(in Input, plan *numbering.Plan, areaCode string) (Entry, error) {
	var e Entry
	var err error
	if e.FirstName, err = cleanText(in.FirstName, MaxNameRunes); err != nil {
		return e, err
	}
	if e.LastName, err = cleanText(in.LastName, MaxNameRunes); err != nil {
		return e, err
	}
	if e.Company, err = cleanText(in.Company, MaxCompanyRunes); err != nil {
		return e, err
	}
	if e.FirstName == "" && e.LastName == "" && e.Company == "" {
		return e, ErrNameMissing
	}
	e.Email = strings.TrimSpace(in.Email)
	if e.Email != "" {
		a, perr := mail.ParseAddress(e.Email)
		if perr != nil || a.Address != e.Email || len(e.Email) > MaxEmailBytes {
			return e, ErrEmailInvalid
		}
	}
	seen := map[string]bool{}
	for _, n := range in.Numbers {
		if strings.TrimSpace(n.Number) == "" {
			continue
		}
		if !validKind(n.Kind) || seen[n.Kind] {
			return e, ErrNumberKind
		}
		seen[n.Kind] = true
		e164, derr := plan.Dialled(n.Number, areaCode)
		if derr != nil {
			return e, ErrNumberInvalid
		}
		e.Numbers = append(e.Numbers, Number{Kind: n.Kind, Number: e164})
	}
	if len(e.Numbers) == 0 {
		return e, ErrNumbersMissing
	}
	sortNumbers(e.Numbers)
	e.DisplayName = e.Name()
	return e, nil
}

// sortNumbers puts numbers in the order of Kinds.
func sortNumbers(ns []Number) {
	rank := func(k string) int {
		for i, x := range Kinds {
			if x == k {
				return i
			}
		}
		return len(Kinds)
	}
	for i := 1; i < len(ns); i++ {
		for j := i; j > 0 && rank(ns[j].Kind) < rank(ns[j-1].Kind); j-- {
			ns[j], ns[j-1] = ns[j-1], ns[j]
		}
	}
}
