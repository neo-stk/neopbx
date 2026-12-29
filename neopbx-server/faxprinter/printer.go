package faxprinter

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The operations of an IPP Everywhere printer.
const (
	opPrintJob             = 0x0002
	opValidateJob          = 0x0004
	opCreateJob            = 0x0005
	opSendDocument         = 0x0006
	opCancelJob            = 0x0008
	opGetJobAttributes     = 0x0009
	opGetJobs              = 0x000a
	opGetPrinterAttributes = 0x000b
	opCancelMyJobs         = 0x0039
	opCloseJob             = 0x003b
	opIdentifyPrinter      = 0x003c
)

var supportedOps = []int32{opPrintJob, opValidateJob, opCreateJob, opSendDocument, opCancelJob, opGetJobAttributes,
	opGetJobs, opGetPrinterAttributes, opCancelMyJobs, opCloseJob, opIdentifyPrinter}

// anonymousOps tell what the printer is and change nothing: they need no secret.
func anonymousOp(op uint16) bool {
	return op == opGetPrinterAttributes || op == opValidateJob || op == opIdentifyPrinter
}

// Status codes of RFC 8011.
const (
	statusOK                     = 0x0000
	statusOKIgnored              = 0x0001
	statusBadRequest             = 0x0400
	statusNotAuthorized          = 0x0403
	statusNotPossible            = 0x0404
	statusNotFound               = 0x0406
	statusTooLarge               = 0x0408
	statusFormatNotSupported     = 0x040a
	statusAttributesNotSupported = 0x040b
	statusCharsetNotSupported    = 0x040d
	statusCompressionUnsupported = 0x040f
	statusCompressionError       = 0x0410
	statusFormatError            = 0x0411
	statusOperationNotSupported  = 0x0501
	statusVersionNotSupported    = 0x0503
	statusServerBusy             = 0x0507
	statusMultipleDocuments      = 0x0509
)

// Job states of RFC 8011.
const (
	jobPending    = 3
	jobHeld       = 4
	jobProcessing = 5
	jobCanceled   = 7
	jobAborted    = 8
	jobCompleted  = 9
)

// Media the printer takes: a fax page is A4 or Letter. Sizes in hundredths
// of a millimetre.
const (
	MediaA4     = "iso_a4_210x297mm"
	MediaLetter = "na_letter_8.5x11in"
)

var mediaSizes = map[string][2]int32{MediaA4: {21000, 29700}, MediaLetter: {21590, 27940}}

// Margin is the margin a fax page keeps: 1/6 inch, as most printers, so
// programs keep their content where a fax machine prints it.
const Margin = 423

// RasterDPI is the resolution systems draw pages at for the printer.
const RasterDPI = 300

var formats = []string{"application/octet-stream", "image/jpeg", "image/pwg-raster", "image/urf"}

// Document is a finished print job's document.
type Document struct {
	work       *admission
	Name, User string
	Delivery   *Delivery
	// Format is what the data is: image/pwg-raster, image/urf or image/jpeg
	Format      string
	Data        []byte
	Media       string
	Orientation int
}

// PrinterOptions say how the printer answers.
type PrinterOptions struct {
	// Info is the name people see, "NeoPBX Fax".
	Info string
	// UUID is urn:uuid:..., kept per person.
	UUID string
	// MaxBytes is the largest document after decompression.
	MaxBytes int64
	// DefaultMedia is A4, or Letter where people print on it.
	DefaultMedia string
	// IconURI gives the address of an icon of a size.
	IconURI func(size int) string
	// OnDocument gets each finished document.
	OnDocument func(Document)
	Now        func() time.Time
}

type job struct {
	id                              int32
	uuid, name, user, format, media string
	state                           int32
	reasons                         []string
	orientation                     int32
	created, processing, completed  time.Time
	bytes                           int
	documents                       int32
	open                            bool
}

// Printer answers IPP requests. It is safe for concurrent use.
type Printer struct {
	o       PrinterOptions
	mu      sync.Mutex
	jobs    []*job
	nextID  int32
	started time.Time
	changed time.Time
}

// RequestContext is what a request came in on.
type RequestContext struct {
	work     *admission
	Delivery *Delivery
	// PrinterURI is the address the answers name.
	PrinterURI string
	// User is the account the printer is for.
	User string
	// Authorized says the request carried the secret.
	Authorized bool
}

// NewPrinter makes a printer.
func NewPrinter(o PrinterOptions) *Printer {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.DefaultMedia != MediaLetter {
		o.DefaultMedia = MediaA4
	}
	now := o.Now()
	return &Printer{o: o, nextID: 1, started: now, changed: now}
}

const keepJobs = 50

func (p *Printer) upTime(t time.Time) int32 {
	return int32(t.Sub(p.started)/time.Second) + 1
}

// Handle answers one request.
func (p *Printer) Handle(body []byte, ctx RequestContext) []byte {
	m, err := Decode(body)
	if err != nil {
		var id int32
		if len(body) >= 8 {
			id = int32(uint32(body[4])<<24 | uint32(body[5])<<16 | uint32(body[6])<<8 | uint32(body[7]))
		}
		return p.answer(&Message{Major: 2, RequestID: id}, statusBadRequest, "The request does not read.", nil, nil)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dispatch(m, ctx)
}

// Busy answers a request with server-error-busy: CUPS keeps the job and
// tries again, and nothing of it is taken.
func (p *Printer) Busy(raw []byte) []byte {
	m, err := Decode(raw)
	if err != nil {
		m = &Message{Major: 2}
	}
	return p.answer(m, statusServerBusy, "The fax printer waits for the NeoPBX app.", nil, nil)
}

func (p *Printer) answer(req *Message, status uint16, message string, groups []Group, unsupported []Attr) []byte {
	op := []Attr{aCharset("attributes-charset", "utf-8"), aLang("attributes-natural-language", "en")}
	if message != "" {
		op = append(op, aText("status-message", message))
	}
	all := []Group{{Tag: tagOperation, Attrs: op}}
	if len(unsupported) > 0 {
		all = append(all, Group{Tag: tagUnsupported, Attrs: unsupported})
	}
	all = append(all, groups...)
	major, minor := req.Major, byte(0)
	if major != 1 && major != 2 {
		major = 2
	}
	if major == 1 {
		minor = 1
	}
	return Encode(&Message{Major: major, Minor: minor, Code: status, RequestID: req.RequestID, Groups: all})
}

func (p *Printer) dispatch(m *Message, ctx RequestContext) []byte {
	if m.Major != 1 && m.Major != 2 {
		return p.answer(m, statusVersionNotSupported, "Only IPP/1.1 and 2.x.", nil, nil)
	}
	if m.RequestID <= 0 {
		return p.answer(m, statusBadRequest, "The request-id must be above 0.", nil, nil)
	}
	if len(m.Groups) == 0 || m.Groups[0].Tag != tagOperation {
		return p.answer(m, statusBadRequest, "The request has no operation attributes.", nil, nil)
	}
	op := m.Groups[0].Attrs
	if len(op) < 2 || op[0].Name != "attributes-charset" || op[0].Tag != tagCharset ||
		op[1].Name != "attributes-natural-language" || op[1].Tag != tagLanguage {
		return p.answer(m, statusBadRequest, "attributes-charset and attributes-natural-language come first.", nil, nil)
	}
	if cs := op[0].Str(); cs != "utf-8" && cs != "us-ascii" {
		return p.answer(m, statusCharsetNotSupported, "Only utf-8.", nil, nil)
	}
	seen := map[byte]bool{}
	for _, g := range m.Groups {
		if seen[g.Tag] {
			return p.answer(m, statusBadRequest, "A group came twice.", nil, nil)
		}
		seen[g.Tag] = true
	}
	target := m.Find(tagOperation, "printer-uri")
	if target == nil {
		target = m.Find(tagOperation, "job-uri")
	}
	if target == nil || target.Tag != tagURI {
		return p.answer(m, statusBadRequest, "The request names no printer-uri.", nil, nil)
	}
	if !slices.Contains(supportedOps, int32(m.Code)) {
		return p.answer(m, statusOperationNotSupported, "The printer does not do this.", nil, nil)
	}
	if !anonymousOp(m.Code) && !ctx.Authorized {
		return p.answer(m, statusNotAuthorized, "Not this printer's address.", nil, nil)
	}
	switch m.Code {
	case opGetPrinterAttributes:
		return p.getPrinterAttributes(m, ctx)
	case opValidateJob:
		return p.createOrValidate(m, ctx, "validate")
	case opPrintJob:
		return p.createOrValidate(m, ctx, "print")
	case opCreateJob:
		return p.createOrValidate(m, ctx, "create")
	case opSendDocument:
		return p.sendDocument(m, ctx)
	case opCloseJob:
		return p.closeJob(m, ctx)
	case opCancelJob:
		return p.cancelJob(m, ctx)
	case opCancelMyJobs:
		return p.cancelMyJobs(m, ctx)
	case opGetJobAttributes:
		return p.getJobAttributes(m, ctx)
	case opGetJobs:
		return p.getJobs(m, ctx)
	}
	return p.answer(m, statusOK, "", nil, nil)
}

// ---- the printer's attributes

func (p *Printer) state() int32 {
	for _, j := range p.jobs {
		if j.state == jobProcessing {
			return 4
		}
	}
	return 3
}

func mediaCol(name string) []Attr {
	s := mediaSizes[name]
	return []Attr{
		aCol("media-size", []Attr{aInt("x-dimension", s[0]), aInt("y-dimension", s[1])}),
		aInt("media-bottom-margin", Margin), aInt("media-left-margin", Margin),
		aInt("media-right-margin", Margin), aInt("media-top-margin", Margin),
		aKw("media-source", "auto"), aKw("media-type", "stationery"),
	}
}

func (p *Printer) printerAttributes(ctx RequestContext) []Attr {
	now := p.o.Now()
	queued := int32(0)
	for _, j := range p.jobs {
		if j.state < jobCanceled {
			queued++
		}
	}
	media := []string{p.o.DefaultMedia}
	for _, m := range []string{MediaA4, MediaLetter} {
		if m != p.o.DefaultMedia {
			media = append(media, m)
		}
	}
	var cols, sizes [][]Attr
	for _, m := range media {
		cols = append(cols, mediaCol(m))
		s := mediaSizes[m]
		sizes = append(sizes, []Attr{aInt("x-dimension", s[0]), aInt("y-dimension", s[1])})
	}
	uriAuth := "basic"
	if regexp.MustCompile(`/ipp/print/.`).MatchString(ctx.PrinterURI) {
		uriAuth = "none"
	}
	stateMessage := "Ready."
	if p.state() == 4 {
		stateMessage = "Receiving a document."
	}
	maxKB := int32(p.o.MaxBytes / 1024)
	home := p.o.IconURI(0)
	if i := bytes.LastIndexByte([]byte(home), '/'); i >= 0 {
		home = home[:i+1]
	}
	return []Attr{
		aCharset("charset-configured", "utf-8"),
		aCharset("charset-supported", "us-ascii", "utf-8"),
		aBool("color-supported", false),
		aKw("compression-supported", "none", "deflate", "gzip"),
		aInt("copies-default", 1),
		aRange("copies-supported", Range{Lower: 1, Upper: 1}),
		aMime("document-format-default", "application/octet-stream"),
		// What Windows' IPP class driver renders for the printer
		aMime("document-format-preferred", "image/pwg-raster"),
		aMime("document-format-supported", formats...),
		aEnum("finishings-default", 3),
		aEnum("finishings-supported", 3),
		aLang("generated-natural-language-supported", "en"),
		aKw("identify-actions-default", "display"),
		aKw("identify-actions-supported", "display"),
		aKw("ipp-features-supported", "ipp-everywhere"),
		aKw("ipp-versions-supported", "1.1", "2.0"),
		aKw("job-creation-attributes-supported", "copies", "finishings", "ipp-attribute-fidelity", "job-name", "job-priority",
			"media", "media-col", "multiple-document-handling", "orientation-requested", "output-bin", "print-color-mode",
			"print-content-optimize", "print-quality", "print-rendering-intent", "print-scaling", "printer-resolution", "sides"),
		aKw("job-hold-until-default", "no-hold"),
		aKw("job-hold-until-supported", "no-hold"),
		aBool("job-ids-supported", true),
		aRange("job-impressions-supported", Range{Lower: 0, Upper: 1000}),
		aRange("job-k-octets-supported", Range{Lower: 0, Upper: maxKB}),
		aInt("job-priority-default", 50),
		aInt("job-priority-supported", 100),
		aKw("job-sheets-default", "none"),
		aKw("job-sheets-supported", "none"),
		aRange("jpeg-k-octets-supported", Range{Lower: 0, Upper: maxKB}),
		aRange("jpeg-x-dimension-supported", Range{Lower: 1, Upper: 12000}),
		aRange("jpeg-y-dimension-supported", Range{Lower: 1, Upper: 12000}),
		aInt("media-bottom-margin-supported", Margin),
		aCol("media-col-database", cols...),
		aCol("media-col-default", mediaCol(p.o.DefaultMedia)),
		aCol("media-col-ready", cols...),
		aKw("media-col-supported", "media-bottom-margin", "media-left-margin", "media-right-margin", "media-size",
			"media-source", "media-top-margin", "media-type"),
		aKw("media-default", p.o.DefaultMedia),
		aInt("media-left-margin-supported", Margin),
		aKw("media-ready", media...),
		aInt("media-right-margin-supported", Margin),
		aCol("media-size-supported", sizes...),
		aKw("media-source-supported", "auto"),
		aKw("media-supported", media...),
		aInt("media-top-margin-supported", Margin),
		aKw("media-type-supported", "stationery"),
		aKw("multiple-document-handling-supported", "separate-documents-uncollated-copies"),
		aBool("multiple-document-jobs-supported", false),
		aInt("multiple-operation-time-out", 60),
		aKw("multiple-operation-time-out-action", "abort-job"),
		aLang("natural-language-configured", "en"),
		aInt("number-up-default", 1),
		aInt("number-up-supported", 1),
		aEnum("operations-supported", supportedOps...),
		aEnum("orientation-requested-default", 3),
		aEnum("orientation-requested-supported", 3, 4, 5, 6),
		aKw("output-bin-default", "face-down"),
		aKw("output-bin-supported", "face-down"),
		aKw("overrides-supported", "document-number", "pages"),
		aBool("page-ranges-supported", false),
		aInt("pages-per-minute", 20),
		aKw("pdl-override-supported", "attempted"),
		aBool("preferred-attributes-supported", false),
		aKw("print-color-mode-default", "monochrome"),
		aKw("print-color-mode-supported", "auto", "monochrome"),
		aKw("print-content-optimize-default", "auto"),
		aKw("print-content-optimize-supported", "auto", "text", "graphic", "photo", "text-and-graphic"),
		aEnum("print-quality-default", 4),
		aEnum("print-quality-supported", 4),
		aKw("print-rendering-intent-default", "auto"),
		aKw("print-rendering-intent-supported", "auto"),
		aKw("print-scaling-default", "auto"),
		aKw("print-scaling-supported", "auto", "auto-fit", "fill", "fit", "none"),
		aDate("printer-config-change-date-time", p.started),
		aInt("printer-config-change-time", 1),
		aDate("printer-current-time", now),
		aText("printer-device-id", "MFG:NeoPBX;MDL:Fax;CMD:PWGRaster,URF,JPEG;CLS:PRINTER;"),
		aUnknown("printer-geo-location"),
		aKw("printer-get-attributes-supported", "document-format"),
		aURI("printer-icons", p.o.IconURI(48), p.o.IconURI(128), p.o.IconURI(512)),
		aText("printer-info", p.o.Info),
		aBool("printer-is-accepting-jobs", true),
		aKw("printer-kind", "document"),
		aText("printer-location", ""),
		aText("printer-make-and-model", "NeoPBX Fax"),
		aURI("printer-more-info", home),
		aName("printer-name", p.o.Info),
		aText("printer-organization", ""),
		aText("printer-organizational-unit", ""),
		aRes("printer-resolution-default", Resolution{X: RasterDPI, Y: RasterDPI, Units: 3}),
		aRes("printer-resolution-supported", Resolution{X: RasterDPI, Y: RasterDPI, Units: 3}),
		aDate("printer-state-change-date-time", p.changed),
		aInt("printer-state-change-time", p.upTime(p.changed)),
		aEnum("printer-state", p.state()),
		aText("printer-state-message", stateMessage),
		aKw("printer-state-reasons", "none"),
		aOctets("printer-supply", []byte("index=1;class=supplyThatIsConsumed;type=toner;unit=percent;maxcapacity=100;level=100;colorantname=black;")),
		aText("printer-supply-description", "Black"),
		aURI("printer-supply-info-uri", home),
		aInt("printer-up-time", p.upTime(now)),
		// The ipp: address and the same as http:, the form Windows keeps (each with its security and authentication below)
		aURI("printer-uri-supported", ctx.PrinterURI, "http"+strings.TrimPrefix(ctx.PrinterURI, "ipp")),
		aURI("printer-uuid", p.o.UUID),
		aRes("pwg-raster-document-resolution-supported", Resolution{X: RasterDPI, Y: RasterDPI, Units: 3}),
		aKw("pwg-raster-document-sheet-back", "normal"),
		aKw("pwg-raster-document-type-supported", "black_1", "sgray_8", "srgb_8"),
		aInt("queued-job-count", queued),
		aScheme("reference-uri-schemes-supported", "file"),
		aKw("sides-default", "one-sided"),
		aKw("sides-supported", "one-sided"),
		aKw("uri-authentication-supported", uriAuth, uriAuth),
		aKw("uri-security-supported", "none", "none"),
		aKw("urf-supported", "V1.4", "CP1", "W8", "SRGB24", "RS300", "DM1", "IS1", "MT1", "OB10", "PQ4"),
		aKw("which-jobs-supported", "completed", "not-completed", "all"),
	}
}

func requested(m *Message) map[string]bool {
	a := m.Find(tagOperation, "requested-attributes")
	if a == nil {
		return nil
	}
	out := map[string]bool{}
	for _, v := range a.Values {
		if s, ok := v.(string); ok {
			out[s] = true
		}
	}
	return out
}

func isTemplateName(n string) bool {
	for _, s := range []string{"-default", "-supported", "-ready", "-database"} {
		if len(n) > len(s) && n[len(n)-len(s):] == s {
			return true
		}
	}
	return false
}

func (p *Printer) getPrinterAttributes(m *Message, ctx RequestContext) []byte {
	if f := m.Find(tagOperation, "document-format"); f != nil && !slices.Contains(formats, f.Str()) {
		return p.answer(m, statusFormatNotSupported, "Not a document format the printer takes.", nil, nil)
	}
	attrs := p.printerAttributes(ctx)
	if want := requested(m); want != nil && !want["all"] {
		var out []Attr
		for _, a := range attrs {
			tmpl := isTemplateName(a.Name)
			if want[a.Name] || (want["printer-description"] && !tmpl) || (want["job-template"] && tmpl) {
				out = append(out, a)
			}
		}
		attrs = out
	} else if want != nil && !want["media-col-database"] {
		attrs = slices.DeleteFunc(attrs, func(a Attr) bool { return a.Name == "media-col-database" })
	}
	return p.answer(m, statusOK, "", []Group{{Tag: tagPrinter, Attrs: attrs}}, nil)
}

// ---- jobs

func (p *Printer) userOf(m *Message, ctx RequestContext) string {
	if u := m.Find(tagOperation, "requesting-user-name").Str(); u != "" {
		return u
	}
	return ctx.User
}

func one(a Attr) bool { return len(a.Values) == 1 }

func intIs(a Attr, ok func(int32) bool) bool {
	if !one(a) || (a.Tag != tagInteger && a.Tag != tagEnum) {
		return false
	}
	return ok(toInt32(a.Values[0]))
}

func keywordIn(a Attr, ok ...string) bool {
	if !one(a) || (a.Tag != tagKeyword && a.Tag != tagName) {
		return false
	}
	s, _ := a.Values[0].(string)
	return slices.Contains(ok, s)
}

// mediaOfCol finds A4 or Letter in a media-col, portrait or landscape, within a millimetre.
func mediaOfCol(col []Attr) (string, bool) {
	for _, m := range col {
		if m.Name != "media-size" {
			continue
		}
		dims, _ := m.First().([]Attr)
		var x, y int32 = -1, -1
		for _, d := range dims {
			switch d.Name {
			case "x-dimension":
				x = toInt32(d.First())
			case "y-dimension":
				y = toInt32(d.First())
			}
		}
		near := func(a, b int32) bool { return a-b <= 100 && b-a <= 100 }
		for _, name := range []string{MediaA4, MediaLetter} {
			s := mediaSizes[name]
			if (near(s[0], x) && near(s[1], y)) || (near(s[0], y) && near(s[1], x)) {
				return name, true
			}
		}
		return "", false
	}
	return "", true
}

var jobTemplate = map[string]func(Attr) bool{
	"copies":         func(a Attr) bool { return intIs(a, func(n int32) bool { return n == 1 }) },
	"finishings":     func(a Attr) bool { return !slices.ContainsFunc(a.Values, func(v any) bool { return toInt32(v) != 3 }) },
	"job-priority":   func(a Attr) bool { return intIs(a, func(n int32) bool { return n >= 1 && n <= 100 }) },
	"job-sheets":     func(a Attr) bool { return keywordIn(a, "none") },
	"job-hold-until": func(a Attr) bool { return keywordIn(a, "no-hold") },
	"media":          func(a Attr) bool { return keywordIn(a, MediaA4, MediaLetter) },
	"multiple-document-handling": func(a Attr) bool {
		return keywordIn(a, "separate-documents-uncollated-copies", "separate-documents-collated-copies")
	},
	"number-up":              func(a Attr) bool { return intIs(a, func(n int32) bool { return n == 1 }) },
	"orientation-requested":  func(a Attr) bool { return intIs(a, func(n int32) bool { return n >= 3 && n <= 6 }) },
	"output-bin":             func(a Attr) bool { return keywordIn(a, "face-down") },
	"print-color-mode":       func(a Attr) bool { return keywordIn(a, "auto", "monochrome", "color") },
	"print-content-optimize": func(a Attr) bool { return keywordIn(a, "auto", "text", "graphic", "photo", "text-and-graphic") },
	"print-quality":          func(a Attr) bool { return intIs(a, func(n int32) bool { return n >= 3 && n <= 5 }) },
	"print-rendering-intent": func(a Attr) bool { return keywordIn(a, "auto") },
	"print-scaling":          func(a Attr) bool { return keywordIn(a, "auto", "auto-fit", "fill", "fit", "none") },
	"sides":                  func(a Attr) bool { return keywordIn(a, "one-sided") },
	"media-col": func(a Attr) bool {
		col, ok := a.First().([]Attr)
		if !one(a) || a.Tag != tagBegCollection || !ok {
			return false
		}
		_, ok = mediaOfCol(col)
		return ok
	},
	"printer-resolution": func(a Attr) bool {
		r, ok := a.First().(Resolution)
		return one(a) && a.Tag == tagResolution && ok && r == Resolution{X: RasterDPI, Y: RasterDPI, Units: 3}
	},
}

var jobDescription = map[string]bool{"job-name": true, "job-account-id": true, "job-accounting-user-id": true}

func jobGroup(m *Message) []Attr {
	for _, g := range m.Groups {
		if g.Tag == tagJob {
			return g.Attrs
		}
	}
	return nil
}

func (p *Printer) createOrValidate(m *Message, ctx RequestContext, mode string) []byte {
	var unsupported []Attr
	for _, a := range jobGroup(m) {
		if jobDescription[a.Name] {
			continue
		}
		if check := jobTemplate[a.Name]; check == nil || !check(a) {
			unsupported = append(unsupported, a)
		}
	}
	fidelity, _ := m.Find(tagOperation, "ipp-attribute-fidelity").First().(bool)
	if len(unsupported) > 0 && fidelity {
		return p.answer(m, statusAttributesNotSupported, "The printer cannot keep every attribute.", nil, unsupported)
	}
	format := "application/octet-stream"
	if f := m.Find(tagOperation, "document-format"); f != nil {
		format = f.Str()
	}
	if mode != "create" && !slices.Contains(formats, format) {
		return p.answer(m, statusFormatNotSupported, "The printer takes PWG raster, Apple raster and JPEG.", nil, []Attr{aMime("document-format", format)})
	}
	compression := "none"
	if c := m.Find(tagOperation, "compression"); c != nil {
		compression = c.Str()
	}
	if mode != "create" && !slices.Contains([]string{"none", "deflate", "gzip"}, compression) {
		return p.answer(m, statusCompressionUnsupported, "", nil, []Attr{aKw("compression", compression)})
	}
	name := m.Find(tagOperation, "job-name").Str()
	media := p.o.DefaultMedia
	orientation := int32(3)
	for _, a := range jobGroup(m) {
		switch a.Name {
		case "job-name":
			if name == "" {
				name = a.Str()
			}
		case "media":
			if s := a.Str(); s == MediaA4 || s == MediaLetter {
				media = s
			}
		case "media-col":
			if col, ok := a.First().([]Attr); ok {
				if found, ok := mediaOfCol(col); ok && found != "" {
					media = found
				}
			}
		case "orientation-requested":
			if o := toInt32(a.First()); o >= 3 && o <= 6 {
				orientation = o
			}
		}
	}
	if len(name) > 255 {
		name = strings.ToValidUTF8(name[:255], "")
	}
	status := uint16(statusOK)
	if len(unsupported) > 0 {
		status = statusOKIgnored
	}
	if mode == "validate" {
		if len(m.Data) > 0 {
			return p.answer(m, statusBadRequest, "Validate-Job takes no document.", nil, nil)
		}
		return p.answer(m, status, "", nil, unsupported)
	}
	if name == "" {
		name = "Untitled"
	}
	now := p.o.Now()
	j := &job{id: p.nextID, uuid: newUUID(), name: name, user: p.userOf(m, ctx), state: jobPending, reasons: []string{"none"},
		format: format, media: media, orientation: orientation, created: now, open: mode == "create"}
	if mode == "create" {
		j.reasons = []string{"job-incoming"}
		j.format = "application/octet-stream"
	}
	p.nextID++
	p.jobs = append(p.jobs, j)
	p.trim()
	if mode == "print" {
		if st, msg := p.receive(j, m.Data, format, compression, ctx); st != statusOK {
			return p.answer(m, st, msg, []Group{{Tag: tagJob, Attrs: p.jobAttrs(j, ctx, nil)}}, nil)
		}
	}
	only := map[string]bool{"job-id": true, "job-uri": true, "job-state": true, "job-state-reasons": true, "job-state-message": true}
	return p.answer(m, status, "", []Group{{Tag: tagJob, Attrs: p.jobAttrs(j, ctx, only)}}, unsupported)
}

// errTooLarge is a document over the limit.
var errTooLarge = errors.New("faxprinter: the document is too large")

// inflate decompresses under a limit.
func inflate(raw []byte, compression string, limit int64) ([]byte, error) {
	var r io.Reader
	switch compression {
	case "gzip":
		z, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		r = z
	case "deflate":
		r = flate.NewReader(bytes.NewReader(raw))
	default:
		if int64(len(raw)) > limit {
			return nil, errTooLarge
		}
		return raw, nil
	}
	out, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(out)) > limit {
		return nil, errTooLarge
	}
	return out, nil
}

func (p *Printer) receive(j *job, raw []byte, format, compression string, ctx RequestContext) (uint16, string) {
	j.state = jobProcessing
	j.processing = p.o.Now()
	p.changed = j.processing
	data, err := inflate(raw, compression, p.o.MaxBytes)
	if errors.Is(err, errTooLarge) {
		p.finish(j, jobAborted, "job-canceled-at-device")
		return statusTooLarge, "The document is larger than a fax may be."
	}
	if err != nil {
		p.finish(j, jobAborted, "compression-error")
		return statusCompressionError, "The document does not decompress."
	}
	kind := Sniff(data)
	if kind == "" {
		p.finish(j, jobAborted, "document-format-error")
		return statusFormatError, "The document is not PWG raster, Apple raster or JPEG."
	}
	j.bytes = len(data)
	j.documents = 1
	j.format = kind
	if format != "application/octet-stream" {
		j.format = format
	}
	p.finish(j, jobCompleted, "job-completed-successfully")
	if p.o.OnDocument != nil {
		p.o.OnDocument(Document{Name: j.name, User: j.user, Format: kind, Data: data, Media: j.media, Orientation: int(j.orientation), Delivery: ctx.Delivery, work: ctx.work})
	}
	return statusOK, ""
}

func (p *Printer) finish(j *job, state int32, reason string) {
	j.state = state
	j.reasons = []string{reason}
	j.open = false
	j.completed = p.o.Now()
	if j.processing.IsZero() {
		j.processing = j.completed
	}
	p.changed = j.completed
}

func (p *Printer) trim() {
	for len(p.jobs) > keepJobs {
		i := slices.IndexFunc(p.jobs, func(j *job) bool { return j.state >= jobCanceled })
		if i < 0 {
			return
		}
		p.jobs = slices.Delete(p.jobs, i, i+1)
	}
}

// findJob returns the job a request names, or a status when it names none.
func (p *Printer) findJob(m *Message) (*job, uint16) {
	id := int32(-1)
	if a := m.Find(tagOperation, "job-id"); a != nil {
		id = toInt32(a.First())
	} else if a := m.Find(tagOperation, "job-uri"); a != nil {
		if mm := regexp.MustCompile(`/(\d+)$`).FindStringSubmatch(a.Str()); mm != nil {
			n, _ := strconv.Atoi(mm[1])
			id = int32(n)
		}
	}
	if id < 0 {
		return nil, statusBadRequest
	}
	for _, j := range p.jobs {
		if j.id == id {
			return j, statusOK
		}
	}
	return nil, statusNotFound
}

func (p *Printer) jobOf(m *Message, ctx RequestContext, owner bool) (*job, []byte) {
	j, st := p.findJob(m)
	switch {
	case st == statusBadRequest:
		return nil, p.answer(m, st, "The request names no job.", nil, nil)
	case st == statusNotFound:
		return nil, p.answer(m, st, "No such job.", nil, nil)
	case owner && j.user != p.userOf(m, ctx):
		return nil, p.answer(m, statusNotAuthorized, "Not your job.", nil, nil)
	}
	return j, nil
}

func (p *Printer) sendDocument(m *Message, ctx RequestContext) []byte {
	j, fail := p.jobOf(m, ctx, true)
	if fail != nil {
		return fail
	}
	if !j.open {
		if j.documents > 0 {
			return p.answer(m, statusMultipleDocuments, "One document a job.", nil, nil)
		}
		return p.answer(m, statusNotPossible, "The job is over.", nil, nil)
	}
	last := m.Find(tagOperation, "last-document")
	if last == nil || last.Tag != tagBoolean {
		return p.answer(m, statusBadRequest, "last-document is missing.", nil, nil)
	}
	isLast, _ := last.First().(bool)
	format := "application/octet-stream"
	if f := m.Find(tagOperation, "document-format"); f != nil {
		format = f.Str()
	}
	if !slices.Contains(formats, format) {
		return p.answer(m, statusFormatNotSupported, "", nil, []Attr{aMime("document-format", format)})
	}
	compression := "none"
	if c := m.Find(tagOperation, "compression"); c != nil {
		compression = c.Str()
	}
	if !slices.Contains([]string{"none", "deflate", "gzip"}, compression) {
		return p.answer(m, statusCompressionUnsupported, "", nil, []Attr{aKw("compression", compression)})
	}
	reply := func() []byte {
		return p.answer(m, statusOK, "", []Group{{Tag: tagJob, Attrs: p.jobAttrs(j, ctx, nil)}}, nil)
	}
	if len(m.Data) == 0 {
		if isLast {
			p.finish(j, jobAborted, "document-format-error")
		}
		return reply()
	}
	if st, msg := p.receive(j, m.Data, format, compression, ctx); st != statusOK {
		return p.answer(m, st, msg, []Group{{Tag: tagJob, Attrs: p.jobAttrs(j, ctx, nil)}}, nil)
	}
	return reply()
}

func (p *Printer) closeJob(m *Message, ctx RequestContext) []byte {
	j, fail := p.jobOf(m, ctx, true)
	if fail != nil {
		return fail
	}
	if j.open {
		if j.documents > 0 {
			p.finish(j, jobCompleted, "job-completed-successfully")
		} else {
			p.finish(j, jobAborted, "job-completed-with-errors")
		}
	}
	return p.answer(m, statusOK, "", []Group{{Tag: tagJob, Attrs: p.jobAttrs(j, ctx, nil)}}, nil)
}

func (p *Printer) cancelJob(m *Message, ctx RequestContext) []byte {
	j, fail := p.jobOf(m, ctx, true)
	if fail != nil {
		return fail
	}
	if j.state >= jobCanceled {
		return p.answer(m, statusNotPossible, "The job is over.", nil, nil)
	}
	p.finish(j, jobCanceled, "job-canceled-by-user")
	return p.answer(m, statusOK, "", nil, nil)
}

func (p *Printer) cancelMyJobs(m *Message, ctx RequestContext) []byte {
	user := p.userOf(m, ctx)
	var groups []Group
	for _, j := range p.jobs {
		if j.user == user && j.state < jobCanceled {
			p.finish(j, jobCanceled, "job-canceled-by-user")
			groups = append(groups, Group{Tag: tagJob, Attrs: []Attr{aInt("job-id", j.id), aURI("job-uri", fmt.Sprintf("%s/%d", ctx.PrinterURI, j.id))}})
		}
	}
	return p.answer(m, statusOK, "", groups, nil)
}

var stateMessages = map[int32]string{3: "Waiting for the document.", 5: "Receiving the document.", 7: "Cancelled.", 8: "Not received.", 9: "Handed to the fax window."}

func (p *Printer) jobAttrs(j *job, ctx RequestContext, only map[string]bool) []Attr {
	date := func(n string, t time.Time) Attr {
		if t.IsZero() {
			return aNoValue(n)
		}
		return aDate(n, t)
	}
	tm := func(n string, t time.Time) Attr {
		if t.IsZero() {
			return aNoValue(n)
		}
		return aInt(n, p.upTime(t))
	}
	kb := int32((j.bytes + 1023) / 1024)
	done := int32(0)
	if j.state == jobCompleted {
		done = kb
	}
	all := []Attr{
		aInt("copies", 1),
		date("date-time-at-completed", j.completed),
		aDate("date-time-at-creation", j.created),
		date("date-time-at-processing", j.processing),
		aMime("document-format", j.format),
		aEnum("finishings", 3),
		aKw("job-hold-until", "no-hold"),
		aInt("job-id", j.id),
		aInt("job-impressions", 0),
		aInt("job-impressions-completed", 0),
		aInt("job-k-octets", kb),
		aInt("job-k-octets-processed", done),
		aName("job-name", j.name),
		aName("job-originating-user-name", j.user),
		aInt("job-printer-up-time", p.upTime(p.o.Now())),
		aURI("job-printer-uri", ctx.PrinterURI),
		aInt("job-priority", 50),
		aKw("job-sheets", "none"),
		aEnum("job-state", j.state),
		aText("job-state-message", stateMessages[j.state]),
		aKw("job-state-reasons", j.reasons...),
		aURI("job-uri", fmt.Sprintf("%s/%d", ctx.PrinterURI, j.id)),
		aURI("job-uuid", j.uuid),
		aKw("media", j.media),
		aInt("number-of-documents", j.documents),
		aInt("number-of-intervening-jobs", 0),
		aInt("number-up", 1),
		aEnum("orientation-requested", j.orientation),
		aEnum("print-quality", 4),
		aRes("printer-resolution", Resolution{X: RasterDPI, Y: RasterDPI, Units: 3}),
		aKw("sides", "one-sided"),
		tm("time-at-completed", j.completed),
		aInt("time-at-creation", p.upTime(j.created)),
		tm("time-at-processing", j.processing),
	}
	if only == nil {
		return all
	}
	return slices.DeleteFunc(all, func(a Attr) bool { return !only[a.Name] })
}

func jobAttrsWanted(m *Message, fallback []string) map[string]bool {
	want := requested(m)
	if want == nil {
		if fallback == nil {
			return nil
		}
		out := map[string]bool{}
		for _, f := range fallback {
			out[f] = true
		}
		return out
	}
	if want["all"] || want["job-description"] || want["job-template"] {
		return nil
	}
	return want
}

func (p *Printer) getJobAttributes(m *Message, ctx RequestContext) []byte {
	j, fail := p.jobOf(m, ctx, false)
	if fail != nil {
		return fail
	}
	return p.answer(m, statusOK, "", []Group{{Tag: tagJob, Attrs: p.jobAttrs(j, ctx, jobAttrsWanted(m, nil))}}, nil)
}

func (p *Printer) getJobs(m *Message, ctx RequestContext) []byte {
	which := "not-completed"
	if a := m.Find(tagOperation, "which-jobs"); a != nil {
		which = a.Str()
	}
	if !slices.Contains([]string{"completed", "not-completed", "all"}, which) {
		return p.answer(m, statusAttributesNotSupported, "", nil, []Attr{aKw("which-jobs", which)})
	}
	limit := len(p.jobs)
	if a := m.Find(tagOperation, "limit"); a != nil && toInt32(a.First()) > 0 {
		limit = int(toInt32(a.First()))
	}
	mine, _ := m.Find(tagOperation, "my-jobs").First().(bool)
	user := p.userOf(m, ctx)
	ids := m.Find(tagOperation, "job-ids")
	only := jobAttrsWanted(m, []string{"job-id", "job-uri"})
	var groups []Group
	for i := len(p.jobs) - 1; i >= 0 && len(groups) < limit; i-- {
		j := p.jobs[i]
		switch {
		case ids != nil && !slices.ContainsFunc(ids.Values, func(v any) bool { return toInt32(v) == j.id }):
			continue
		case ids == nil && which == "completed" && j.state < jobCanceled:
			continue
		case ids == nil && which == "not-completed" && j.state >= jobCanceled:
			continue
		case mine && j.user != user:
			continue
		}
		groups = append(groups, Group{Tag: tagJob, Attrs: p.jobAttrs(j, ctx, only)})
	}
	return p.answer(m, statusOK, "", groups, nil)
}

// ExpireOpenJobs ends jobs that waited for their document longer than the
// multiple-operation-time-out.
func (p *Printer) ExpireOpenJobs() {
	p.mu.Lock()
	defer p.mu.Unlock()
	cutoff := p.o.Now().Add(-time.Minute)
	for _, j := range p.jobs {
		if j.open && j.created.Before(cutoff) {
			p.finish(j, jobAborted, "aborted-by-system")
		}
	}
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("urn:uuid:%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
