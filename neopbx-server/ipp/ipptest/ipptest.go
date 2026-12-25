// Package ipptest is a printer for tests that does what a test tells it: it
// refuses PDF, runs out of paper, loses an answer or forgets its jobs.
package ipptest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
)

// Job is a job the printer got.
type Job struct {
	ID         int32
	Name       string
	Attributes []ipp.Attr
	Format     string
	Document   []byte
	// State is the IPP job state, Reasons why, Sheets how many came out.
	State   int32
	Reasons []string
	Sheets  int32
	// Began is whether the printer ever worked on it.
	Began bool
}

// Printer is the scripted printer. Change its fields inside Set.
type Printer struct {
	mu sync.Mutex

	Formats []string
	// Claims are the formats it says it takes, when they are not Formats.
	Claims   []string
	Ready    []string
	State    int32
	Reasons  []string
	UpTime   int32
	NoCreate bool
	Extra    []ipp.Attr
	// Jobs are the jobs it knows, Printed the documents it put on paper, also
	// of jobs it forgot.
	Jobs    []*Job
	Printed [][]byte
	// Finish prints a document at once; off leaves the job processing.
	Finish bool
	// Hold leaves a document in the queue, not begun.
	Hold bool
	// Lose drops the connection after an operation was done.
	Lose map[uint16]bool
	// Refuse answers an operation with a status.
	Refuse map[uint16]uint16
	// Handler answers instead of the printer when it reports true.
	Handler func(w http.ResponseWriter, r *http.Request) bool
	// Asked are the operations in order.
	Asked []uint16

	next   int32
	Server *httptest.Server
}

// New starts a printer that takes PDF and prints at once.
func New(t *testing.T, tls bool) *Printer {
	t.Helper()
	ipp.AllowLocalPortsForTest(true)
	p := &Printer{Formats: []string{ipp.FormatPDF, ipp.FormatPWG}, Ready: []string{ipp.A4.Name}, State: 3, UpTime: 100_000, Finish: true,
		Lose: map[uint16]bool{}, Refuse: map[uint16]uint16{}}
	p.Server = httptest.NewUnstartedServer(p)
	p.Server.Config.ErrorLog = nil
	if tls {
		p.Server.StartTLS()
	} else {
		p.Server.Start()
	}
	t.Cleanup(p.Server.Close)
	return p
}

// Address is what an administrator types for the printer.
func (p *Printer) Address() string { return p.Server.Listener.Addr().String() }

// Set changes the printer between two requests.
func (p *Printer) Set(f func(p *Printer)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f(p)
}

// Count is how many documents came out.
func (p *Printer) Count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.Printed)
}

// Print finishes a job on paper; call it inside Set.
func (p *Printer) Print(j *Job) {
	j.State, j.Sheets, j.Reasons = 9, 1, []string{"job-completed-successfully"}
	j.Began = true
	p.Printed = append(p.Printed, j.Document)
}

func (p *Printer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Handler != nil && p.Handler(w, r) {
		return
	}
	if r.URL.Path != "/ipp/print" {
		http.NotFound(w, r)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	m, err := ipp.Decode(raw)
	if err != nil {
		http.Error(w, "no IPP", http.StatusBadRequest)
		return
	}
	p.Asked = append(p.Asked, m.Code)
	out := &ipp.Message{Major: 2, RequestID: m.RequestID, Groups: []ipp.Group{{Tag: ipp.TagOperation, Attrs: []ipp.Attr{
		ipp.ACharset("attributes-charset", "utf-8"), ipp.ALang("attributes-natural-language", "en")}}}}
	if code := p.Refuse[m.Code]; code != 0 {
		out.Code = code
	} else {
		p.answer(m, out)
	}
	if p.Lose[m.Code] {
		panic(http.ErrAbortHandler)
	}
	w.Header().Set("Content-Type", "application/ipp")
	_, _ = w.Write(ipp.Encode(out))
}

func (p *Printer) job(m *ipp.Message) *Job {
	id := ipp.ToInt32(m.Find(ipp.TagOperation, "job-id").First())
	for _, j := range p.Jobs {
		if j.ID == id {
			return j
		}
	}
	return nil
}

func (p *Printer) answer(m, out *ipp.Message) {
	add := func(j *Job) {
		why := j.Reasons
		if len(why) == 0 {
			why = []string{"none"}
		}
		at := ipp.ANoValue("time-at-processing")
		if j.Began {
			at = ipp.AInt("time-at-processing", 1)
		}
		out.Groups = append(out.Groups, ipp.Group{Tag: ipp.TagJob, Attrs: []ipp.Attr{at, ipp.AInt("job-id", j.ID), ipp.AName("job-name", j.Name),
			ipp.AEnum("job-state", j.State), ipp.AKw("job-state-reasons", why...), ipp.AInt("job-impressions-completed", j.Sheets)}})
	}
	create := func() *Job {
		p.next++
		j := &Job{ID: p.next, Name: m.Find(ipp.TagOperation, "job-name").Str(), State: 4, Reasons: []string{"job-incoming"}}
		for _, g := range m.Groups {
			if g.Tag == ipp.TagJob {
				j.Attributes = g.Attrs
			}
		}
		p.Jobs = append(p.Jobs, j)
		return j
	}
	take := func(j *Job) bool {
		j.Format = m.Find(ipp.TagOperation, "document-format").Str()
		if !slices.Contains(p.Formats, j.Format) {
			out.Code = 0x040a
			return false
		}
		j.Document, j.State, j.Reasons, j.Began = m.Data, 5, nil, true
		if p.Hold {
			j.State, j.Reasons, j.Began = 4, []string{"job-hold-until-specified"}, false
			return true
		}
		if p.Finish {
			p.Print(j)
		}
		return true
	}
	switch m.Code {
	case ipp.OpGetPrinterAttributes:
		why := p.Reasons
		if len(why) == 0 {
			why = []string{"none"}
		}
		formats := p.Formats
		if p.Claims != nil {
			formats = p.Claims
		}
		ops := []int32{ipp.OpPrintJob, ipp.OpCancelJob, ipp.OpGetJobAttributes, ipp.OpGetJobs, ipp.OpGetPrinterAttributes}
		if !p.NoCreate {
			ops = append(ops, ipp.OpCreateJob, ipp.OpSendDocument)
		}
		out.Groups = append(out.Groups, ipp.Group{Tag: ipp.TagPrinter, Attrs: append([]ipp.Attr{
			ipp.AText("printer-make-and-model", "Fernhill LaserPage 20"), ipp.AMime("document-format-supported", formats...), ipp.AEnum("operations-supported", ops...),
			ipp.AKw("media-ready", p.Ready...), ipp.AKw("media-default", ipp.A4.Name), ipp.AKw("sides-supported", "one-sided", "two-sided-long-edge"),
			ipp.ARange("copies-supported", ipp.Range{Lower: 1, Upper: 99}), ipp.ABool("printer-is-accepting-jobs", true), ipp.AEnum("printer-state", p.State),
			ipp.AKw("printer-state-reasons", why...), ipp.AInt("printer-up-time", p.UpTime),
			ipp.ARes("pwg-raster-document-resolution-supported", ipp.Resolution{X: 300, Y: 300, Units: 3}, ipp.Resolution{X: 600, Y: 600, Units: 3}),
			ipp.AKw("pwg-raster-document-type-supported", "black_1", "sgray_8"), ipp.AKw("urf-supported", "V1.4", "W8", "RS300-600", "DM3")}, p.Extra...)})
	case ipp.OpCreateJob:
		add(create())
	case ipp.OpPrintJob:
		if j := create(); take(j) {
			add(j)
		} else {
			p.Jobs = p.Jobs[:len(p.Jobs)-1]
		}
	case ipp.OpSendDocument, ipp.OpGetJobAttributes, ipp.OpCancelJob:
		j := p.job(m)
		if j == nil {
			out.Code = 0x0406
			return
		}
		if m.Code == ipp.OpCancelJob {
			j.State = 7
			return
		}
		if m.Code == ipp.OpGetJobAttributes || take(j) {
			add(j)
		}
	case ipp.OpGetJobs:
		done := strings.HasPrefix(m.Find(ipp.TagOperation, "which-jobs").Str(), "completed")
		for _, j := range p.Jobs {
			if (j.State >= 7) == done {
				add(j)
			}
		}
	default:
		out.Code = 0x0501
	}
}
