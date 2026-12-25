package routeutil

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/csvfile"
	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
)

// The one shape of a CSV import (extensions, numbers, accounts): the form
// field file, and in the query check=true to make nothing and
// good_rows=true to make the rows that check out when others are refused.
// Without good_rows one refused row keeps the whole file out (422
// import_refused). The answer lists every row, and every refused cell with
// its row and column.

// ImportUpload caps the body of an import route.
func ImportUpload() kit.Middleware { return kit.Upload(csvfile.MaxBytes + 64<<10) }

// ImportCell is a cell an import refused, or left out of its row.
type ImportCell struct {
	// Row is the line of the file the row starts on, the header being 1.
	Row    int    `json:"row"`
	Column string `json:"column"`
	Code   string `json:"code"`
	Error  string `json:"error"`
}

// ImportAnswer answers an import. T is the row as the import shows it.
type ImportAnswer[T any] struct {
	Read    int `json:"read"`
	Valid   int `json:"valid"`
	Created int `json:"created"`
	Rows    []T `json:"rows"`
	// Refused are the cells that keep their row out.
	Refused []ImportCell `json:"refused"`
	// LeftOut are cells whose row goes in without them.
	LeftOut []ImportCell `json:"left_out"`
	// IgnoredColumns are the file's columns nothing reads.
	IgnoredColumns []string `json:"ignored_columns"`
	// Warnings are what would refuse the import as a whole, in a check.
	Warnings []ImportWarning `json:"warnings"`
	// RefusedFile is a CSV with the file's header and its refused rows as
	// they came, and why each was refused in a last column, to correct and
	// import; "" when none was.
	RefusedFile string `json:"refused_file"`
}

// ImportWarning is a reason the import itself would be refused.
type ImportWarning struct {
	Code  string `json:"code"`
	Error string `json:"error"`
}

// ImportFile is an uploaded file with the request's choices.
type ImportFile struct {
	*csvfile.File
	Check, GoodRows bool
	// Warnings go into the answer of a check.
	Warnings []ImportWarning
	ignored  []string
}

// ReadImport reads the file of an import. required names the fields whose
// column must be there. It answers a refusal itself.
func ReadImport(w http.ResponseWriter, r *http.Request, columns []csvfile.Column, required ...string) (*ImportFile, bool) {
	in := &ImportFile{}
	for name, into := range map[string]*bool{"check": &in.Check, "good_rows": &in.GoodRows} {
		if v := r.URL.Query().Get(name); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				BadFilter(w, r, name)
				return nil, false
			}
			*into = b
		}
	}
	data, err := uploaded(r)
	if err == nil {
		in.File, err = csvfile.Read(data, csvfile.MaxRows)
	}
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge) || errors.Is(err, csvfile.ErrTooLarge):
		Fail(w, r, http.StatusRequestEntityTooLarge, "api_errors.import_too_large", "import_too_large")
		return nil, false
	case errors.Is(err, csvfile.ErrTooManyRows):
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.import_too_many", kit.Vars{"max": csvfile.MaxRows}), "import_too_many")
		return nil, false
	case err != nil || len(in.Rows) == 0:
		Fail(w, r, http.StatusBadRequest, "api_errors.import_invalid", "import_invalid")
		return nil, false
	}
	in.ignored = in.Bind(columns)
	for _, field := range required {
		if !in.Has(field) {
			kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.import_column_missing", kit.Vars{"column": columnName(columns, field)}), "import_column_missing")
			return nil, false
		}
	}
	return in, true
}

func columnName(columns []csvfile.Column, field string) string {
	for _, c := range columns {
		if c.Field == field && len(c.Names) > 0 {
			return c.Names[0]
		}
	}
	return field
}

// uploaded reads the form field file.
func uploaded(r *http.Request) ([]byte, error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	for {
		part, err := mr.NextPart()
		if err != nil {
			return nil, err
		}
		if part.FormName() == "file" {
			return io.ReadAll(io.LimitReader(part, csvfile.MaxBytes+1))
		}
	}
}

// LeaveOut notes a cell the row goes in without.
type LeaveOut func(*Refusal)

// Cell is a refusal of a field's cell.
func Cell(field, code string, vars kit.Vars) *Refusal {
	return &Refusal{Status: http.StatusBadRequest, Code: code, Column: field, Vars: vars}
}

// Import runs make for each row, in the file's order in one transaction,
// so a row that repeats an earlier one is refused as in the database.
// make returns the row's view, also of a refused one, and as its error a
// *Refusal or anything else for a fault; done sets the row's place and
// verdict on the view. A file with refused rows is tried and rolled back;
// with good_rows a second transaction then makes the others, all or none.
// before starts each of those transactions. It reports whether rows were
// made; the caller then tells the rest of the server and answers with OK.
func Import[T any](w http.ResponseWriter, r *http.Request, db *store.DB, in *ImportFile, before func(),
	make func(ctx context.Context, tx *store.Tx, row csvfile.Row, leaveOut LeaveOut) (T, error), done func(view *T, line int, ok bool)) (*ImportAnswer[T], bool) {
	ctx := r.Context()
	out := &ImportAnswer[T]{Read: len(in.Rows), IgnoredColumns: in.ignored, Warnings: append([]ImportWarning{}, in.Warnings...)}
	good := map[int]bool{}
	run := func(tx *store.Tx, only map[int]bool) error {
		out.Valid = 0
		out.Rows, out.LeftOut = []T{}, []ImportCell{}
		if only == nil {
			out.Refused = []ImportCell{}
		}
		before()
		for _, row := range in.Rows {
			if only != nil && !only[row.Line] {
				continue
			}
			cell := func(e *Refusal) ImportCell {
				return ImportCell{Row: row.Line, Column: row.Column(e.Column), Code: e.Code, Error: e.text(r)}
			}
			view, err := make(ctx, tx, row, func(e *Refusal) { out.LeftOut = append(out.LeftOut, cell(e)) })
			var no *Refusal
			if err != nil && !errors.As(err, &no) {
				return err
			}
			if no != nil && only != nil {
				// Somebody took the row's place between the two transactions
				return ErrChangedMeanwhile
			}
			if no != nil {
				out.Refused = append(out.Refused, cell(no))
			} else {
				out.Valid++
				good[row.Line] = true
			}
			done(&view, row.Line, no == nil)
			out.Rows = append(out.Rows, view)
		}
		if only == nil && (in.Check || len(out.Refused) > 0) {
			return errCheckOnly
		}
		return nil
	}
	err := db.InTx(ctx, func(tx *store.Tx) error { return run(tx, nil) })
	if errors.Is(err, errCheckOnly) {
		out.RefusedFile = refusedFile(in.File, out.Refused)
		switch {
		case in.Check:
			kit.OK(w, r, out)
			return out, false
		case !in.GoodRows || out.Valid == 0:
			httpx.WriteJSON(w, r, http.StatusUnprocessableEntity, struct {
				Success bool             `json:"success"`
				Error   string           `json:"error"`
				Code    string           `json:"code"`
				Data    *ImportAnswer[T] `json:"data"`
			}{false, kit.T(r, "api_errors.import_refused", kit.Vars{"count": len(out.Refused)}), "import_refused", out})
			return out, false
		}
		err = db.InTx(ctx, func(tx *store.Tx) error { return run(tx, good) })
	}
	if err != nil {
		Internal(w, r, "import", err)
		return out, false
	}
	out.Created = out.Valid
	return out, true
}

// refusedFile writes the refused rows of a file as a CSV with their
// reasons.
func refusedFile(f *csvfile.File, refused []ImportCell) string {
	if len(refused) == 0 {
		return ""
	}
	why := map[int]string{}
	for _, c := range refused {
		why[c.Row] = c.Column + ": " + c.Error
	}
	rows := [][]string{}
	for _, row := range f.Rows {
		reason, ok := why[row.Line]
		if !ok {
			continue
		}
		cells := make([]string, len(f.Header)+1)
		copy(cells, row.Cells[:min(len(row.Cells), len(f.Header))])
		cells[len(f.Header)] = reason
		for i := range cells {
			cells[i] = exportfile.Text(cells[i])
		}
		rows = append(rows, cells)
	}
	header := make([]string, 0, len(f.Header)+1)
	for _, h := range append(append(header, f.Header...), "error") {
		header = append(header, exportfile.Text(h))
	}
	data, err := exportfile.CSV(header, rows)
	if err != nil {
		return ""
	}
	return string(data)
}
