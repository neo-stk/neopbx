package calling

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// walkSpace is the space as FreeSpace answered it before #373: number by
// number, with the reading per number.
func walkSpace(t *testing.T, f *fixture, db *store.DB, start, end string) Space {
	t.Helper()
	taken := map[string]bool{}
	rows, err := db.Query(f.ctx, `SELECT number FROM numbers`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		taken[s] = true
	}
	rows.Close()
	plan, err := Plan(f.ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	nr, err := newNumberReader(f.ctx, db, plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	sp := Space{Ranges: []FreeRange{}}
	var lo, hi int
	fmt.Sscan(start, &lo)
	fmt.Sscan(end, &hi)
	var run *FreeRange
	for i := lo; i <= hi; i++ {
		s := fmt.Sprintf("%0*d", len(start), i)
		_, emergency := nr.emergency(s)
		_, help := plan.HelpLine(s)
		switch {
		case taken[s]:
			sp.Taken++
		case emergency || help || strings.HasPrefix(s, "0"):
			sp.Reserved++
		default:
			sp.Free++
			if run != nil {
				run.End = s
				run.Count++
				continue
			}
			sp.Ranges = append(sp.Ranges, FreeRange{Start: s, End: s, Count: 1})
			run = &sp.Ranges[len(sp.Ranges)-1]
			continue
		}
		run = nil
	}
	sp.RangesTotal = len(sp.Ranges)
	return sp
}

// The space counts the same as a walk through every number, with outside
// lines that take digits off and put some on, a site in France (its code
// 3651 before an emergency number) and help lines; a range of eight digits
// answers too, with its runs paged (#373).
func TestTheNumberSpaceCountsAsAWalkThroughEveryNumberWould(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.genericTrunk("Carrier A")
		now := store.TimeValue(time.Now())
		for _, r := range []struct {
			prefix  string
			strip   int
			prepend string
		}{{"9", 1, ""}, {"8", 3, "0"}, {"7", 1, "11"}} {
			if _, err := db.Exec(f.ctx, `INSERT INTO outbound_rules (department_id, position, name, prefix, min_length, max_length, extensions,
				strip_digits, prepend, trunk_ids, created_at, updated_at) VALUES (NULL, 0, 'Line', ?, 6, 0, '', ?, ?, ?, ?, ?)`,
				r.prefix, r.strip, r.prepend, `["`+idText(a)+`"]`, now, now); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Exec(f.ctx, `INSERT INTO sites (name, country, created_at, updated_at) VALUES ('Lyon', 'FR', ?, ?)`, now, now); err != nil {
			t.Fatal(err)
		}
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE departments SET number_range_start = '1000', number_range_end = '9999' WHERE id = ?`, f.main)
			return err
		})
		for _, n := range []string{"2000", "2001", "2003", "9999"} {
			f.extension(n, f.main)
		}
		for _, r := range [][2]string{{"0000", "9999"}, {"100", "999"}, {"36500", "36599"}, {"0", "9"}} {
			f.tx(func(tx *store.Tx) error {
				_, err := tx.Exec(f.ctx, `UPDATE departments SET number_range_start = ?, number_range_end = ? WHERE id = ?`, r[0], r[1], f.main)
				return err
			})
			want := walkSpace(t, f, db, r[0], r[1])
			got, err := FreeSpace(f.ctx, db, f.main, 1_000_000, 0)
			if err != nil {
				t.Fatal(err)
			}
			if got.Taken != want.Taken || got.Reserved != want.Reserved || got.Free != want.Free || got.RangesTotal != want.RangesTotal {
				t.Fatalf("%s-%s: taken %d reserved %d free %d runs %d, want %d %d %d %d", r[0], r[1], got.Taken, got.Reserved, got.Free,
					got.RangesTotal, want.Taken, want.Reserved, want.Free, want.RangesTotal)
			}
			for i := range want.Ranges {
				if got.Ranges[i] != want.Ranges[i] {
					t.Fatalf("%s-%s: run %d is %+v, want %+v", r[0], r[1], i, got.Ranges[i], want.Ranges[i])
				}
			}
			if r[0] == "0000" && want.Reserved <= 1000 {
				t.Fatalf("0000-9999 reserves only %d numbers: the lines read no emergency number", want.Reserved)
			}
		}

		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE departments SET number_range_start = '20000000', number_range_end = '99999999' WHERE id = ?`, f.main)
			return err
		})
		start := time.Now()
		got, err := FreeSpace(f.ctx, db, f.main, 2, 1)
		if err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("an eight-digit space took %v", d)
		}
		if got.Taken+got.Reserved+got.Free != 80_000_000 || got.Reserved == 0 || len(got.Ranges) != 2 || got.RangesTotal < 3 {
			t.Fatalf("eight digits: %+v", got)
		}
	})
}
