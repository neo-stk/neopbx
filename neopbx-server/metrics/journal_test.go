package metrics

import "testing"

type journalCounts struct {
	dropped, refused int64
	pending          int
}

func (j journalCounts) Dropped() int64 { return j.dropped }
func (j journalCounts) Refused() int64 { return j.refused }
func (j journalCounts) Pending() int   { return j.pending }

// The call journal's losses and queue show with the database group, so an
// alert can see a journal that loses calls; with the group off they do not
// (#286).
func TestTheCallJournalsCountsAreMetrics(t *testing.T) {
	c := New(AllOn())
	c.SetJournalSource(journalCounts{dropped: 3, refused: 2, pending: 7})
	got := scrape(t, c)
	for name, want := range map[string]float64{
		"neopbx_call_journal_dropped_total": 3,
		"neopbx_call_journal_refused_total": 2,
		"neopbx_call_journal_pending":       7,
	} {
		f, ok := got[name]
		if !ok {
			t.Errorf("no %s", name)
			continue
		}
		m := f.GetMetric()[0]
		v := m.GetCounter().GetValue()
		if m.GetGauge() != nil {
			v = m.GetGauge().GetValue()
		}
		if v != want {
			t.Errorf("%s = %v, want %v", name, v, want)
		}
	}
	off := AllOn()
	off.DB = false
	c = New(off)
	c.SetJournalSource(journalCounts{dropped: 3})
	if hasPrefix(scrape(t, c), "neopbx_call_journal_") {
		t.Error("the journal's counts show with the database group off")
	}
}
