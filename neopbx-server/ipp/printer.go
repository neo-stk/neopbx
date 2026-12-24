package ipp

import (
	"cmp"
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Media is a paper size as IPP names it, in inches.
type Media struct {
	Name          string
	Width, Height float64
}

// The two sizes of an office.
var (
	A4     = Media{"iso_a4_210x297mm", 210 / 25.4, 297 / 25.4}
	Letter = Media{"na_letter_8.5x11in", 8.5, 11}
)

// The formats the server prints in, best first.
const (
	FormatPDF = "application/pdf"
	FormatPWG = "image/pwg-raster"
	FormatURF = "image/urf"
)

// Info is what a printer says about itself.
type Info struct {
	// Model is its make and model, Name the name it was given.
	Model, Name string
	Formats     []string
	Operations  []int32
	// Ready is the paper that is loaded, Default the paper it takes without
	// being told; both may be missing.
	Ready   []Media
	Default Media
	// MarginX and MarginY are the edges it cannot print on, in inches.
	MarginX, MarginY float64
	TwoSided         bool
	Copies           int
	// PWG are its resolutions in PWG raster in dots per inch and its page
	// types, URF its abilities in Apple raster.
	PWG      []Resolution
	PWGTypes []string
	URF      []string
	// SheetBack is how the back of a sheet has to be turned in PWG raster.
	SheetBack string

	// Accepting and Stopped are its state now, Reasons why
	// (printer-state-reasons), Message its own words.
	Accepting, Stopped bool
	Reasons            []string
	Message            string
	// UpTime is how long it runs, zero when it does not say.
	UpTime time.Duration
}

// Does reports whether the printer knows an operation. One that lists none
// counts as knowing the required ones.
func (i Info) Does(op int32) bool {
	if len(i.Operations) == 0 {
		return op != OpCreateJob && op != OpSendDocument
	}
	return slices.Contains(i.Operations, op)
}

// Format is the best format the printer takes, "" for none the server writes.
func (i Info) Format() string {
	for _, f := range []string{FormatPDF, FormatPWG, FormatURF} {
		if slices.Contains(i.Formats, f) {
			return f
		}
	}
	return ""
}

var infoAttributes = []string{"printer-make-and-model", "printer-info", "printer-name", "document-format-supported", "operations-supported",
	"media-ready", "media-default", "media-supported", "media-left-margin-supported", "media-right-margin-supported", "media-top-margin-supported",
	"media-bottom-margin-supported", "sides-supported", "copies-supported", "pwg-raster-document-resolution-supported",
	"pwg-raster-document-type-supported", "pwg-raster-document-sheet-back", "urf-supported", "printer-is-accepting-jobs", "printer-state", "printer-state-reasons",
	"printer-state-message", "printer-up-time"}

// Info asks the printer about itself.
func (c *Client) Info(ctx context.Context) (Info, error) {
	m, _, err := c.do(ctx, c.request(OpGetPrinterAttributes, AKw("requested-attributes", infoAttributes...)), nil)
	if err != nil {
		return Info{}, err
	}
	i := Info{Copies: 1, Accepting: true}
	get := func(n string) *Attr { return m.Find(TagPrinter, n) }
	i.Model = Clean(get("printer-make-and-model").Str(), 120)
	if i.Name = Clean(get("printer-info").Str(), 80); i.Name == "" {
		i.Name = Clean(get("printer-name").Str(), 80)
	}
	i.Formats = texts(get("document-format-supported"))
	if a := get("operations-supported"); a != nil {
		for _, v := range a.Values {
			i.Operations = append(i.Operations, ToInt32(v))
		}
	}
	for _, n := range texts(get("media-ready")) {
		if md, ok := ParseMedia(n); ok {
			i.Ready = append(i.Ready, md)
		}
	}
	i.Default, _ = ParseMedia(get("media-default").Str())
	i.MarginX = max(margin(get("media-left-margin-supported")), margin(get("media-right-margin-supported")))
	i.MarginY = max(margin(get("media-top-margin-supported")), margin(get("media-bottom-margin-supported")))
	i.TwoSided = slices.Contains(texts(get("sides-supported")), "two-sided-long-edge")
	switch v := get("copies-supported").First().(type) {
	case Range:
		i.Copies = max(1, int(v.Upper))
	case int32:
		i.Copies = max(1, int(v))
	}
	if a := get("pwg-raster-document-resolution-supported"); a != nil {
		for _, v := range a.Values {
			if r, ok := v.(Resolution); ok && r.Units == 3 && r.X >= 150 && r.X <= 1200 && r.Y >= 150 && r.Y <= 1200 {
				i.PWG = append(i.PWG, r)
			}
		}
	}
	i.PWGTypes = texts(get("pwg-raster-document-type-supported"))
	i.URF = texts(get("urf-supported"))
	i.SheetBack = get("pwg-raster-document-sheet-back").Str()
	if v, ok := get("printer-is-accepting-jobs").First().(bool); ok {
		i.Accepting = v
	}
	i.Stopped = ToInt32(get("printer-state").First()) == 5
	i.Reasons = reasons(get("printer-state-reasons"))
	i.Message = Clean(get("printer-state-message").Str(), 200)
	if up := ToInt32(get("printer-up-time").First()); up > 0 {
		i.UpTime = time.Duration(up) * time.Second
	}
	if len(i.Formats) == 0 {
		return i, ErrNotPrinter
	}
	return i, nil
}

func texts(a *Attr) []string {
	if a == nil {
		return nil
	}
	var out []string
	for _, v := range a.Values {
		if s, ok := v.(string); ok {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

// margin is the smallest edge above zero: zero stands for printing without a
// border, which only photo paper takes. The values are hundredths of a
// millimetre.
func margin(a *Attr) float64 {
	least := int32(0)
	if a != nil {
		for _, v := range a.Values {
			if n := ToInt32(v); n > 0 && n <= 2540 && (least == 0 || n < least) {
				least = n
			}
		}
	}
	return float64(least) / 2540
}

func reasons(a *Attr) []string {
	var out []string
	for _, s := range texts(a) {
		if s = strings.ToLower(s); s != "" && s != "none" && len(s) <= 100 {
			out = append(out, s)
		}
	}
	return out
}

var reMedia = regexp.MustCompile(`_([0-9]{1,5}(?:\.[0-9]{1,4})?)x([0-9]{1,5}(?:\.[0-9]{1,4})?)(mm|in)$`)

// ParseMedia reads a size from its self-describing name (PWG 5101.1), such as
// iso_a4_210x297mm.
func ParseMedia(name string) (Media, bool) {
	m := reMedia.FindStringSubmatch(name)
	if m == nil || len(name) > 120 {
		return Media{}, false
	}
	w, _ := strconv.ParseFloat(m[1], 64)
	h, _ := strconv.ParseFloat(m[2], 64)
	if m[3] == "mm" {
		w, h = w/25.4, h/25.4
	}
	if w < 2 || h < 2 || w > 40 || h > 40 {
		return Media{}, false
	}
	return Media{name, w, h}, true
}

func same(a, b Media) bool {
	const near = 0.05
	return a.Width-b.Width < near && b.Width-a.Width < near && a.Height-b.Height < near && b.Height-a.Height < near
}

// Paper is the paper for a page of a height in inches: of A4 and Letter the
// one that is loaded, with both the one the page fits on; else what the
// printer takes by itself, and A4 when it does not say.
func (i Info) Paper(height float64) Media {
	var a4, letter *Media
	for n := range i.Ready {
		switch {
		case same(i.Ready[n], A4):
			a4 = &i.Ready[n]
		case same(i.Ready[n], Letter):
			letter = &i.Ready[n]
		}
	}
	switch {
	case a4 != nil && (letter == nil || height > Letter.Height+0.1):
		return *a4
	case letter != nil:
		return *letter
	case i.Default.Name != "" && i.Default.Width >= 5:
		return i.Default
	case len(i.Ready) > 0:
		return i.Ready[0]
	}
	return A4
}

// ErrInvalid is an address that does not read.
var ErrInvalid = errors.New("ipp: the address does not read")

// paths are where printers answer, the usual one first.
var paths = []string{"/ipp/print", "/ipp/printer", "/ipp", "/ipp/port1", "/ipp/lp", "/"}

// Candidates are the addresses to try for what an administrator typed: a name
// or IP address, with a port or a path when they know it, or a whole address
// (ipp, ipps, http, https). TLS comes first.
func Candidates(typed string) ([]Address, error) {
	typed = strings.TrimSpace(typed)
	if typed == "" || len(typed) > 512 {
		return nil, ErrInvalid
	}
	scheme, rest, ok := strings.Cut(typed, "://")
	if !ok {
		scheme, rest = "", typed
		if ip, err := netip.ParseAddr(typed); err == nil && ip.Is6() {
			rest = "[" + typed + "]"
		}
	}
	u, err := url.Parse("ipp://" + rest)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !validHost(u.Hostname()) {
		return nil, ErrInvalid
	}
	port := 0
	if p := u.Port(); p != "" {
		if port, err = strconv.Atoi(p); err != nil || port < 1 || port > 65535 {
			return nil, ErrInvalid
		}
	}
	type way struct {
		port int
		tls  bool
	}
	var ways []way
	switch strings.ToLower(scheme) {
	case "":
		if ways = []way{{631, true}, {631, false}, {443, true}, {80, false}}; port != 0 {
			ways = []way{{port, true}, {port, false}}
		}
	case "ipps":
		ways = []way{{cmp.Or(port, 631), true}}
	case "https":
		ways = []way{{cmp.Or(port, 443), true}}
	case "ipp":
		ways = []way{{cmp.Or(port, 631), false}}
	case "http":
		ways = []way{{cmp.Or(port, 80), false}}
	default:
		return nil, ErrInvalid
	}
	list := paths
	if u.Path != "" && u.Path != "/" {
		list = []string{u.Path}
	}
	var out []Address
	for _, w := range ways {
		for _, p := range list {
			out = append(out, Address{Host: strings.ToLower(u.Hostname()), Port: w.port, Path: p, TLS: w.tls, Plain: !w.tls && scheme != ""})
		}
	}
	return out, nil
}

func validHost(h string) bool {
	if ip, err := netip.ParseAddr(h); err == nil {
		return ip.Zone() == "" && !neverPrinter(ip)
	}
	if h == "" || len(h) > 253 || net.ParseIP(h) != nil {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(h, "."), ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return false
			}
		}
	}
	return true
}

// Find looks for the printer at what was typed and answers where it is, with
// its certificate pinned, and what it says about itself.
func Find(ctx context.Context, typed, user, password string) (Address, Info, error) {
	list, err := Candidates(typed)
	if err != nil {
		return Address{}, Info{}, err
	}
	worst := error(ErrUnreachable)
	type port struct {
		n   int
		tls bool
	}
	dead := map[port]bool{}
	for _, a := range list {
		at := port{a.Port, a.TLS}
		if dead[at] {
			continue
		}
		a.User, a.Password = user, password
		var leaf *x509.Certificate
		c := &Client{Address: a, Wait: 8 * time.Second, Seen: func(x *x509.Certificate) { leaf = x }}
		info, err := c.Info(ctx)
		if err == nil {
			if leaf != nil {
				a.Pin = PinOf(leaf)
			}
			return a, info, nil
		}
		if ctx.Err() != nil {
			return Address{}, Info{}, ctx.Err()
		}
		switch {
		case errors.Is(err, ErrUnreachable):
			dead[at] = true
		case errors.Is(err, ErrAddress), errors.Is(err, ErrLogin), errors.Is(err, ErrPlainLogin), errors.Is(err, ErrLocalPort):
			// A login the printer refuses is not tried on every path
			return Address{}, Info{}, err
		default:
			worst = ErrNotPrinter
		}
	}
	return Address{}, Info{}, worst
}

// Queue is a queue of a CUPS.
type Queue struct {
	Name, Info, Model, Device string
	// Type are CUPS's printer-type bits.
	Type int32
}

// Queues lists the queues of the CUPS at the address.
func (c *Client) Queues(ctx context.Context) ([]Queue, error) {
	const cupsGetPrinters = 0x4002
	m, _, err := c.do(ctx, c.request(cupsGetPrinters, AName("requesting-user-name", c.user()),
		AKw("requested-attributes", "printer-name", "printer-info", "printer-make-and-model", "device-uri", "printer-type")), nil)
	if IsStatus(err, statusNotFound) {
		return nil, nil // CUPS's answer without a queue
	}
	if err != nil {
		return nil, err
	}
	var out []Queue
	for _, g := range m.Groups {
		if g.Tag != TagPrinter {
			continue
		}
		one := &Message{Groups: []Group{g}}
		get := func(n string) string { return Clean(one.Find(TagPrinter, n).Str(), 200) }
		if q := (Queue{Name: get("printer-name"), Info: get("printer-info"), Model: Clean(get("printer-make-and-model"), 120), Device: get("device-uri"),
			Type: ToInt32(one.Find(TagPrinter, "printer-type").First())}); q.Name != "" {
			out = append(out, q)
		}
	}
	return out, nil
}

// What is wrong with a printer, for people.
const (
	NoPaper = "no_paper"
	Jam     = "jam"
	NoToner = "no_toner"
	Open    = "open"
)

// ReasonOf picks what a person has to look after from what a printer reports
// (printer-state-reasons), "" for nothing of the kind.
func ReasonOf(reasons []string) string {
	for _, x := range []struct{ word, reason string }{
		{"media-jam", Jam}, {"media-empty", NoPaper}, {"media-needed", NoPaper}, {"toner-empty", NoToner}, {"marker-supply-empty", NoToner},
		{"cover-open", Open}, {"door-open", Open}, {"interlock-open", Open}, {"input-tray-missing", NoPaper},
	} {
		if slices.ContainsFunc(reasons, func(r string) bool { return strings.HasPrefix(r, x.word) }) {
			return x.reason
		}
	}
	return ""
}
