// Package numbering holds what is country-specific about phone numbers:
// the international and national prefixes, the emergency numbers, the
// prefix that hides the caller's number, the mobile ranges and the ranges
// refused by default. Each country is a JSON file in countries/; adding a
// country is a data change.
//
// NeoPBX stores and compares every number of the outside world in E.164
// ("+493023125000"). A Plan turns what a person dials and what a provider
// sends into E.164, and E.164 back into the form a provider wants.
package numbering

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
)

// Format is how a number is written towards a provider.
type Format string

// The formats.
const (
	// FormatE164 is "+493023125000".
	FormatE164 Format = "e164"
	// FormatE164NoPlus is "493023125000".
	FormatE164NoPlus Format = "e164_no_plus"
	// FormatNational is "03023125000" for a number of the plan's country;
	// other numbers are written as FormatInternational00.
	FormatNational Format = "national"
	// FormatInternational00 is "00493023125000", with the plan's
	// international prefix.
	FormatInternational00 Format = "international_00"
)

// Formats lists every format.
var Formats = []Format{FormatE164, FormatE164NoPlus, FormatNational, FormatInternational00}

// ValidFormat reports whether f is one of Formats.
func ValidFormat(f Format) bool {
	for _, g := range Formats {
		if f == g {
			return true
		}
	}
	return false
}

// Range is a refused range: the start of its numbers in E.164, where an x
// stands for any digit (ValidRange), and why. In Plan.AllowedByDefault it
// is one whole number.
type Range struct {
	Prefix string `json:"prefix"`
	Note   string `json:"note"`
	// Callers: ordinary people call from here, and a new server refuses the
	// range for its price alone (the Caribbean countries of +1), so it says
	// nothing against a caller (SubscriberNumber).
	Callers bool `json:"callers,omitempty"`
}

// The classes of number ranges of a country file (Plan.Classes).
const (
	// ClassSharedCost: the caller pays a share of the cost per minute
	// (0180 in Germany).
	ClassSharedCost = "shared_cost"
	// ClassPersonal: a personal number that forwards anywhere, also
	// abroad, at a price per minute (0700 in Germany).
	ClassPersonal = "personal"
	// ClassFreephone: free for the caller (0800).
	ClassFreephone = "freephone"
	// ClassNational: a subscriber number without a place (032).
	ClassNational = "national"
)

// Classes lists the known classes.
var Classes = []string{ClassSharedCost, ClassPersonal, ClassFreephone, ClassNational}

// ClassRange puts an E.164 prefix in a class.
type ClassRange struct {
	Prefix string `json:"prefix"`
	Class  string `json:"class"`
	Note   string `json:"note"`
}

// Plan is one country's number plan.
type Plan struct {
	Country             string `json:"country"`
	Name                string `json:"name"`
	CountryCode         string `json:"country_code"`
	InternationalPrefix string `json:"international_prefix"`
	NationalPrefix      string `json:"national_prefix"`
	// NationalPrefixOptional says a whole national number may also be
	// dialled without the national prefix (North America's ten digits).
	NationalPrefixOptional bool `json:"national_prefix_optional,omitempty"`
	// NationalMin and NationalMax bound the digits of a national number
	// without the national prefix.
	NationalMin    int      `json:"national_number_min_digits"`
	NationalMax    int      `json:"national_number_max_digits"`
	MobilePrefixes []string `json:"mobile_prefixes"`
	// NotPublic are starts of national numbers no one can dial from a
	// public line (Luxembourg's numbers beginning with 0 are an operator's
	// own); Dialled refuses them.
	NotPublic []string `json:"not_public_prefixes"`
	// NotDialled are numbers of one length no one here can dial, for a paid
	// range whose digits also start ordinary numbers of another length, so
	// that it cannot be a refused range (Ireland's 15XX and Dublin's 01 5).
	NotDialled []ShortNumber `json:"not_dialled,omitempty"`
	// NeighbourPrefixes are short ways to dial another country's national
	// numbers (Liechtenstein's 0 for Switzerland).
	NeighbourPrefixes []NeighbourPrefix `json:"neighbour_prefixes,omitempty"`
	EmergencyPlan     struct {
		// Numbers reach the emergency services.
		Numbers []string `json:"numbers"`
		// DialledPrefixes are prefixes people dial before an emergency
		// number out of habit, such as an outside-line 0 ("0112"). The
		// number goes out without them.
		DialledPrefixes []string `json:"dialled_prefixes"`
		// Codes are codes people dial before a number out of habit that
		// count before an emergency number only: the Dutch landlines'
		// "*31*", which hides the caller's number, starts like NeoPBX's
		// dial code *31 and is no code before an ordinary number (#2687).
		Codes []string `json:"codes,omitempty"`
		// Basis names, for each number, the regulator's text and article
		// that makes it one.
		Basis map[string]string `json:"basis"`
	} `json:"emergency"`
	// HelpLines are the country's help lines (decision P86): calls to them
	// are placed like any other, but the number is stored and shown
	// nowhere (HelpLine).
	HelpLines []HelpLineEntry `json:"help_lines"`
	// ShortNumbers are the country's short service numbers that are
	// neither emergency numbers nor help lines (directory enquiries, a
	// public authorities' number): they go out as dialled, never after the
	// area code (#1283).
	ShortNumbers []ShortNumber `json:"short_numbers,omitempty"`
	// AnonymousPrefixes hide the caller's number for one call when dialled
	// before the number ("#31#03023125000").
	AnonymousPrefixes []string `json:"anonymous_prefixes"`
	// RefusedByDefault are the ranges a new server refuses until an admin
	// changes the list.
	RefusedByDefault []Range `json:"refused_by_default"`
	// AllowedByDefault are whole numbers inside those ranges a new server
	// lets through all the same.
	AllowedByDefault []Range `json:"allowed_by_default,omitempty"`
	// NoCallers are more ranges nobody calls from, beside those of
	// RefusedByDefault: closed premium ranges a caller may still claim
	// (SubscriberNumber).
	NoCallers []Range `json:"no_callers,omitempty"`
	// Classes name the ranges of special kinds of number, so a rule can
	// treat them as data: the real-network test refuses shared-cost and
	// personal numbers (#411).
	Classes []ClassRange `json:"classes"`
}

// NeighbourPrefix is a prefix that, before a national number of Digits
// digits, reaches the country with CountryCode.
type NeighbourPrefix struct {
	Prefix      string `json:"prefix"`
	CountryCode string `json:"country_code"`
	Digits      int    `json:"digits"`
	Note        string `json:"note"`
}

// ShortNumber is a range of short service numbers: every number of Digits
// digits that starts with Prefix ("118" and 5: 11800 to 11899).
type ShortNumber struct {
	Prefix string `json:"prefix"`
	Digits int    `json:"digits"`
	Note   string `json:"note"`
}

// ShortNumber reports whether dialled digits are a short service number of
// the plan; an emergency number never is one.
func (p *Plan) ShortNumber(d string) bool {
	if !reDigits.MatchString(d) {
		return false
	}
	if _, emergency := p.Emergency(d); emergency {
		return false
	}
	for _, s := range p.ShortNumbers {
		if len(d) == s.Digits && strings.HasPrefix(d, s.Prefix) {
			return true
		}
	}
	return false
}

// HelpLineEntry is one help line of a country file: the number as it is
// dialled in the country, a short code ("116123", "147") or a national
// number with the national prefix ("08001110111"), and the regulator's or
// the service's document that names it.
type HelpLineEntry struct {
	Number string `json:"number"`
	// Emergency says the help line is also an emergency number of the
	// plan: it takes the emergency route, never refused or held back, and
	// is hidden all the same (decision P92). It must agree with the plan's
	// emergency numbers.
	Emergency bool   `json:"emergency,omitempty"`
	Note      string `json:"note"`
}

// Class returns the class of the longest range that holds an E.164
// number, "" for none.
func (p *Plan) Class(e164 string) string {
	best, class := 0, ""
	for _, r := range p.Classes {
		if strings.HasPrefix(e164, r.Prefix) && len(r.Prefix) > best {
			best, class = len(r.Prefix), r.Class
		}
	}
	return class
}

//go:embed countries/*.json
var files embed.FS

var (
	loadOnce sync.Once
	plans    map[string]*Plan
	loadErr  error
)

var (
	reE164    = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)
	reCountry = regexp.MustCompile(`^[A-Z]{2}$`)
	reDigits  = regexp.MustCompile(`^[0-9]+$`)
	reShort   = regexp.MustCompile(`^[0-9]{2,6}$`)
	reAnon    = regexp.MustCompile(`^[*#0-9]{2,8}$`)
)

func load() {
	plans = map[string]*Plan{}
	entries, err := fs.Glob(files, "countries/*.json")
	if err != nil {
		loadErr = err
		return
	}
	for _, name := range entries {
		b, err := files.ReadFile(name)
		if err != nil {
			loadErr = err
			return
		}
		p, err := Parse(b)
		if err != nil {
			loadErr = fmt.Errorf("numbering: %s: %w", name, err)
			return
		}
		if want := strings.ToLower(p.Country) + ".json"; !strings.HasSuffix(name, "/"+want) {
			loadErr = fmt.Errorf("numbering: %s holds country %s", name, p.Country)
			return
		}
		plans[p.Country] = p
	}
}

// Parse reads and checks one country file.
func Parse(b []byte) (*Plan, error) {
	var raw struct {
		Format int `json:"format"`
		Plan
		Sources []struct {
			URL      string `json:"url"`
			ReadDate string `json:"read_date"`
		} `json:"sources"`
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	p := raw.Plan
	switch {
	case raw.Format != 1:
		return nil, errors.New("format must be 1")
	case !reCountry.MatchString(p.Country):
		return nil, errors.New("country must be two capital letters")
	case !reDigits.MatchString(p.CountryCode) || p.CountryCode[0] == '0' || len(p.CountryCode) > 3:
		return nil, errors.New("country_code must be one to three digits")
	case !reDigits.MatchString(p.InternationalPrefix):
		return nil, errors.New("international_prefix must be digits")
	case p.NationalPrefix != "" && !reDigits.MatchString(p.NationalPrefix):
		return nil, errors.New("national_prefix must be digits")
	case p.NationalMin < 2 || p.NationalMax < p.NationalMin || len(p.CountryCode)+p.NationalMax > 15:
		return nil, errors.New("national number digits out of range")
	case len(p.EmergencyPlan.Numbers) == 0:
		return nil, errors.New("a country needs emergency numbers")
	case len(raw.Sources) == 0:
		return nil, errors.New("a country needs sources")
	}
	for _, n := range p.EmergencyPlan.Numbers {
		if !reShort.MatchString(n) {
			return nil, fmt.Errorf("emergency number %q must be 2 to 6 digits", n)
		}
		if strings.TrimSpace(p.EmergencyPlan.Basis[n]) == "" {
			return nil, fmt.Errorf("emergency number %s needs its legal basis", n)
		}
	}
	for n := range p.EmergencyPlan.Basis {
		if !slices.Contains(p.EmergencyPlan.Numbers, n) {
			return nil, fmt.Errorf("basis for %s, which is no emergency number", n)
		}
	}
	for _, n := range p.EmergencyPlan.DialledPrefixes {
		if !reDigits.MatchString(n) {
			return nil, fmt.Errorf("emergency prefix %q must be digits", n)
		}
	}
	seenHelp := map[string]bool{}
	for _, h := range p.HelpLines {
		if !reDigits.MatchString(h.Number) || len(h.Number) < 3 || len(h.Number) > 15 || h.Note == "" || seenHelp[h.Number] {
			return nil, fmt.Errorf("help line %q needs 3 to 15 digits, a note and to be listed once", h.Number)
		}
		seenHelp[h.Number] = true
		if h.Emergency != slices.Contains(p.EmergencyPlan.Numbers, h.Number) {
			return nil, fmt.Errorf("help line %q: emergency must say whether it is one of the plan's emergency numbers", h.Number)
		}
	}
	for _, n := range p.AnonymousPrefixes {
		if !reAnon.MatchString(n) {
			return nil, fmt.Errorf("anonymous prefix %q must be 2 to 8 of 0-9, * and #", n)
		}
	}
	for _, n := range p.NotPublic {
		if !reDigits.MatchString(n) {
			return nil, fmt.Errorf("not public prefix %q must be digits", n)
		}
	}
	for _, n := range p.MobilePrefixes {
		if !reDigits.MatchString(n) {
			return nil, fmt.Errorf("mobile prefix %q must be digits", n)
		}
	}
	for _, n := range slices.Concat(p.ShortNumbers, p.NotDialled) {
		if !reDigits.MatchString(n.Prefix) || n.Digits < len(n.Prefix) || n.Note == "" {
			return nil, fmt.Errorf("number range %q needs digits, a length that holds them and a note", n.Prefix)
		}
	}
	for _, n := range p.NeighbourPrefixes {
		if !reDigits.MatchString(n.Prefix) || !ValidPrefix("+"+n.CountryCode) || n.Digits < 2 || n.Note == "" {
			return nil, fmt.Errorf("neighbour prefix %q needs digits, a country code, a length and a note", n.Prefix)
		}
	}
	for _, r := range p.RefusedByDefault {
		if !ValidRange(r.Prefix) || r.Note == "" {
			return nil, fmt.Errorf("refused range %q needs an E.164 prefix and a note", r.Prefix)
		}
	}
	for _, r := range p.AllowedByDefault {
		if !p.WholeNumber(r.Prefix) || r.Note == "" ||
			!slices.ContainsFunc(p.RefusedByDefault, func(x Range) bool { return InRange(x.Prefix, r.Prefix) }) {
			return nil, fmt.Errorf("allowed number %q needs to be one whole number in a refused range, and a note", r.Prefix)
		}
	}
	for _, r := range p.Classes {
		if !ValidPrefix(r.Prefix) || r.Note == "" || !slices.Contains(Classes, r.Class) {
			return nil, fmt.Errorf("class range %q needs an E.164 prefix, a known class and a note", r.Prefix)
		}
	}
	for _, s := range raw.Sources {
		if !strings.HasPrefix(s.URL, "https://") || s.ReadDate == "" {
			return nil, errors.New("a source needs an https URL and a read date")
		}
	}
	return &p, nil
}

// ErrUnknownCountry is returned for a country without a file.
var ErrUnknownCountry = errors.New("numbering: no number plan for this country")

// Get returns the plan of a country (ISO 3166-1 alpha-2, "DE").
func Get(country string) (*Plan, error) {
	loadOnce.Do(load)
	if loadErr != nil {
		return nil, loadErr
	}
	p, ok := plans[strings.ToUpper(country)]
	if !ok {
		return nil, ErrUnknownCountry
	}
	return p, nil
}

// Countries lists the countries with a plan.
func Countries() []string {
	loadOnce.Do(load)
	out := make([]string, 0, len(plans))
	for c := range plans {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// ValidE164 reports whether s is a number in E.164 with a leading plus.
func ValidE164(s string) bool { return reE164.MatchString(s) }

// ValidPrefix reports whether s is the start of an E.164 number: a plus and
// 1 to 15 digits, the first not 0.
func ValidPrefix(s string) bool {
	return len(s) >= 2 && len(s) <= 16 && s[0] == '+' && s[1] != '0' && reDigits.MatchString(s[1:])
}

// ValidRange reports whether s is a range of numbers to refuse: the start
// of an E.164 number, where an x between digits stands for any digit
// (+1xxx976 is the exchange 976 in every area code of North America).
func ValidRange(s string) bool {
	return len(s) <= 16 && ValidPrefix(strings.ReplaceAll(s, "x", "0")) && s[1] != 'x' && s[len(s)-1] != 'x'
}

// InRange reports whether an E.164 number starts as a range says.
func InRange(prefix, number string) bool {
	if len(number) < len(prefix) {
		return false
	}
	for i := range len(prefix) {
		if prefix[i] != number[i] && (prefix[i] != 'x' || number[i] < '0' || number[i] > '9') {
			return false
		}
	}
	return true
}

// Refuses reports whether an E.164 number lies in one of the ranges and is
// not one of the allowed numbers. An allowed number is that one number: a
// longer one that starts with it stays refused. A range with an x leaves
// out the plan's freephone numbers unless it names their code: +1xxx976
// refuses the exchange 976 in every area code and not +1 800 976, which
// costs the caller nothing.
func (p *Plan) Refuses(ranges, allowed []string, number string) bool {
	if slices.Contains(allowed, number) {
		return false
	}
	free := ""
	if p != nil {
		for _, c := range p.Classes {
			if c.Class == ClassFreephone && strings.HasPrefix(number, c.Prefix) {
				free = c.Prefix
			}
		}
	}
	return slices.ContainsFunc(ranges, func(r string) bool {
		return InRange(r, number) && (free == "" || !strings.Contains(r, "x") || strings.HasPrefix(r, free))
	})
}

// WholeNumber reports whether s is one whole number in E.164 that can be
// dialled, as against the start of numbers.
func (p *Plan) WholeNumber(s string) bool {
	if !ValidE164(s) {
		return false
	}
	if nsn := len(s) - 1 - len(p.CountryCode); p.Domestic(s) && (nsn < p.NationalMin || nsn > p.NationalMax) {
		return false
	}
	e, err := p.Dialled(s, "")
	return err == nil && e == s
}

// clean drops the characters people write numbers with: spaces, dashes,
// dots, slashes and brackets.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '.', '/', '(', ')', ' ':
			return -1
		}
		return r
	}, strings.TrimSpace(s))
}

// EmergencyDigits are the bytes an emergency form is made of, and
// EmergencySeparators the bytes people write numbers with (spaces, also
// the no-break space, tabs, hyphens, dots, slashes and brackets). Emergency
// drops the separators before it compares; a dialled string with any other
// byte is no emergency number. The failsafe dialplan does the same with
// Asterisk's FILTER (package astconf), so the engine and the failsafe take
// exactly the same strings.
const (
	EmergencyDigits     = "0123456789*#+"
	EmergencySeparators = " \t\n\v\f\r-./() "
)

// NumberEnds are the bytes that end the number in a dialled string. A
// semicolon starts URI user parameters (";phone-context=+49"), which
// Asterisk drops itself (ignore_uri_user_options in pjsip.conf). A comma
// or a p, the pause of phones, a w, their wait, a colon or an x ("+49 30
// 23125000 x 5", the extension of a number written down) starts the tones
// for after the answer, and so does the word "ext" (NumberEnd). The
// failsafe dialplan ends the number at the same places (package astconf).
const NumberEnds = ";,:xXpPwW"

// NumberEnd is where the number ends in a dialled string: at the first
// byte of NumberEnds or at the word "ext" in any case ("112 ext 5"), -1
// when it runs to the end.
func NumberEnd(s string) int {
	i := strings.IndexAny(s, NumberEnds)
	for j := 0; j+3 <= len(s) && (i < 0 || j < i); j++ {
		if (s[j] == 'e' || s[j] == 'E') && (s[j+1] == 'x' || s[j+1] == 'X') && (s[j+2] == 't' || s[j+2] == 'T') {
			return j
		}
	}
	return i
}

// SplitDialled reads a dialled string the way phones, links and the API
// write it. The number ends where NumberEnd says. What follows a comma,
// colon, p, w, x or "ext", up to any semicolon, are tones for after the
// answer, written with a comma for each of these pauses and without
// separators ("+49 30 23125000,,5" gives ",,5", "+49 30 23125000 x 5" and
// "030 23125000p5" give ",5"). A w, a phone's wait for a key press, is a
// pause too: nobody is there to press it. ok is false when that part holds
// anything but pauses, separators, 0-9, A-D, * and #. A
// # after the number's last digit is the send key of a phone and is
// dropped, also a run of them ("112#" and "112##" give "112").
func SplitDialled(dialled string) (number, tones string, ok bool) {
	number, ok = dialled, true
	if i := NumberEnd(number); i >= 0 {
		number = dialled[:i]
		tones, _, _ = strings.Cut(dialled[i:], ";")
		tones = strings.NewReplacer("EXT", ",", ":", ",", "X", ",", "P", ",", "W", ",").Replace(strings.ToUpper(tones))
		tones = strings.Map(func(r rune) rune {
			if strings.ContainsRune(EmergencySeparators, r) {
				return -1
			}
			return r
		}, tones)
		ok = strings.Trim(tones, ",0123456789ABCD*#") == ""
		if !ok || strings.Trim(tones, ",") == "" {
			tones = ""
		}
	}
	t := strings.TrimRight(number, EmergencySeparators)
	if strings.HasSuffix(t, "#") {
		rest := strings.TrimRight(t, "#"+EmergencySeparators)
		if rest != "" && rest[len(rest)-1] >= '0' && rest[len(rest)-1] <= '9' {
			number = rest
		}
	}
	return number, tones, ok
}

// TypographicSeparators are the dashes and spaces text carries between the
// digits of a number (en and em dash, hyphen and non-breaking hyphen,
// figure dash, minus sign, soft hyphen, the narrow and wide spaces).
// EmergencyKey drops them as it drops EmergencySeparators, so the server
// reads "1–1–2" as the phone app does (P158c (4), #1916). They are whole
// characters, not bytes: the failsafe takes each off with STRREPLACE.
var TypographicSeparators = []string{
	"\u00ad", "\u2010", "\u2011", "\u2012", "\u2013", "\u2014", "\u2015", "\u2212",
	"\u2002", "\u2003", "\u2004", "\u2005", "\u2006", "\u2007", "\u2008", "\u2009", "\u200a",
	"\u202f", "\u205f", "\u3000",
}

// EmergencyKey is a dialled string without separators, as Emergency
// compares it with the forms; false when it holds a byte that is neither a
// separator nor in EmergencyDigits. It reads the number as SplitDialled
// does: it ends where NumberEnd says, and the # after its last
// digit is dropped, also a run of them ("112##" gives "112"). It works on bytes, as FILTER does.
func EmergencyKey(dialled string) (string, bool) {
	for _, t := range TypographicSeparators {
		dialled = strings.ReplaceAll(dialled, t, "")
	}
	if i := NumberEnd(dialled); i >= 0 {
		dialled = dialled[:i]
	}
	var b strings.Builder
	for i := 0; i < len(dialled); i++ {
		c := dialled[i]
		switch {
		case strings.IndexByte(EmergencyDigits, c) >= 0:
			b.WriteByte(c)
		case strings.IndexByte(EmergencySeparators, c) >= 0:
		default:
			return "", false
		}
	}
	key := b.String()
	if rest := strings.TrimRight(key, "#"); rest != key && rest != "" && rest[len(rest)-1] >= '0' && rest[len(rest)-1] <= '9' {
		key = rest
	}
	return key, true
}

// Emergency reports whether a dialled string is an emergency number of the
// plan in any form EmergencyForms lists, written with or without
// separators (EmergencySeparators), and returns the number to send
// ("0112", "+49 (0) 112", "#31#0049-112" give "112"), also with tones
// after it, URI parameters or a send key ("112,1", "112;user=phone",
// "112#"). Only whole forms match: "1120", "112 5" or "11x2" is no
// emergency number.
func (p *Plan) Emergency(dialled string) (string, bool) {
	return p.EmergencyReading(nil)(dialled)
}

// clirCodes are the codes of 3GPP TS 22.030 (annex B) that hide (#31#) or
// show (*31#) the caller's number for one call. An emergency call always
// shows it, so an emergency number after one of them is still one.
var clirCodes = []string{"#31#", "*31#"}

// EmergencyAbroad reports whether a number in E.164 is an emergency number of
// any country behind that country's code ("+43133", "+1911"), with its national
// prefix or without. No subscriber has a number that short.
func EmergencyAbroad(e164 string) bool { return emergencyAbroad()[e164] }

var emergencyAbroad = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	for _, country := range Countries() {
		p, err := Get(country)
		if err != nil {
			continue
		}
		for _, n := range p.EmergencyPlan.Numbers {
			out["+"+p.CountryCode+n], out["+"+p.CountryCode+p.NationalPrefix+n] = true, true
		}
	}
	return out
})

// SubscriberNumber reports whether a number in E.164 is one a person or a
// company calls from: whole, and no emergency number, help line, short service
// number, European 116 number or premium number (a range a new server refuses)
// of the country it belongs to. Of a country without a plan here only the
// length says it.
func SubscriberNumber(e164 string) bool {
	if !ValidE164(e164) || len(e164) < 8 || EmergencyAbroad(e164) {
		return false
	}
	for _, country := range Countries() {
		p, err := Get(country)
		if err != nil || !p.Domestic(e164) {
			continue
		}
		nsn := strings.TrimPrefix(e164, "+"+p.CountryCode)
		_, help := p.HelpLine(e164)
		if help || !p.WholeNumber(e164) || p.ShortNumber(nsn) || p.ShortNumber(p.NationalPrefix+nsn) ||
			len(nsn) == 6 && strings.HasPrefix(nsn, "116") ||
			slices.ContainsFunc(slices.Concat(p.RefusedByDefault, p.NoCallers), func(r Range) bool { return !r.Callers && InRange(r.Prefix, e164) }) {
			return false
		}
	}
	return true
}

// serviceCodes are the calling codes of the ITU-T that are no country:
// satellite, shared cost, personal and premium numbers and networks.
var serviceCodes = []string{"+808", "+870", "+878", "+881", "+882", "+883", "+888", "+979"}

// KnownCountry reports whether a number in E.164 is of a country with a number
// plan here, so that SpecialRate knows its ranges. The other countries that
// share North America's +1 are none.
func KnownCountry(e164 string) bool {
	for _, country := range Countries() {
		p, err := Get(country)
		if err == nil && p.Domestic(e164) &&
			!slices.ContainsFunc(p.RefusedByDefault, func(r Range) bool { return r.Callers && InRange(r.Prefix, e164) }) {
			return true
		}
	}
	return false
}

// SpecialRate reports whether a number in E.164 costs more than an ordinary
// call by the number plans here: a premium range (one a new
// server refuses, also of another country), a shared-cost or personal number,
// a short service number, or a calling code of no country (serviceCodes). A
// range refused for its price alone (Range.Callers) holds ordinary people's
// numbers and is none.
func SpecialRate(e164 string) bool {
	if slices.ContainsFunc(serviceCodes, func(code string) bool { return strings.HasPrefix(e164, code) }) {
		return true
	}
	for _, country := range Countries() {
		p, err := Get(country)
		if err != nil {
			continue
		}
		if p.Domestic(e164) {
			nsn := strings.TrimPrefix(e164, "+"+p.CountryCode)
			class := p.Class(e164)
			if class == ClassSharedCost || class == ClassPersonal || p.ShortNumber(nsn) || p.ShortNumber(p.NationalPrefix+nsn) ||
				slices.ContainsFunc(p.NotDialled, func(n ShortNumber) bool { return len(nsn) == n.Digits && strings.HasPrefix(nsn, n.Prefix) }) {
				return true
			}
		}
		var ranges, allowed []string
		for _, r := range slices.Concat(p.RefusedByDefault, p.NoCallers) {
			if !r.Callers {
				ranges = append(ranges, r.Prefix)
			}
		}
		for _, r := range p.AllowedByDefault {
			allowed = append(allowed, r.Prefix)
		}
		if p.Refuses(ranges, allowed, e164) {
			return true
		}
	}
	return false
}

// EmergencyForms maps every form in which a phone, an app, a link or a
// redial can carry an emergency number of the plan to the number itself.
// For each number N of the plan (Germany: 112) these are:
//
//   - N, and N after the national prefix ("0112")
//   - in international form, with the national prefix kept by mistake or
//     not: after "+" and the country code ("+49112", "+490112"), and after
//     the international prefix and the country code ("0049112",
//     "00490112")
//   - N after "+" or the international prefix alone ("+112", "00112"):
//     no number of any country is that short, so it cannot be another one
//   - the national and the 00 forms after a dialled prefix, such as an
//     outside-line 0 ("0112", "00112", "00049112", "000490112")
//   - each of these after a code that hides or shows the caller's number
//     for one call (the plan's anonymous prefixes and clirCodes:
//     "#31#112", "*31#+49112")
//
// Not the forms after the country code alone, E.164 without its plus
// ("49112"): with an area code that is a local number, and NeoPBX reads
// no other number that way either.
//
// Everything comes from the plan's emergency numbers, its prefixes and
// its country code; no form is kept by hand.
func (p *Plan) EmergencyForms() map[string]string {
	base := map[string]string{}
	for _, n := range p.EmergencyPlan.Numbers {
		base["+"+n] = n
		base[p.InternationalPrefix+n] = n
		national := []string{n}
		if p.NationalPrefix != "" {
			national = append(national, p.NationalPrefix+n)
		}
		for _, f := range national {
			base["+"+p.CountryCode+f] = n
			for _, g := range []string{f, p.InternationalPrefix + p.CountryCode + f} {
				base[g] = n
				for _, pre := range p.EmergencyPlan.DialledPrefixes {
					base[pre+g] = n
				}
			}
		}
	}
	// A number of the plan is never the form of another one.
	for _, n := range p.EmergencyPlan.Numbers {
		base[n] = n
	}
	out := maps.Clone(base)
	for _, pre := range slices.Concat(clirCodes, p.AnonymousPrefixes) {
		for f, n := range base {
			if _, own := out[pre+f]; !own {
				out[pre+f] = n
			}
		}
	}
	return out
}

// HelpLine reports whether a dialled string, or an E.164 number, is one of
// the plan's help lines in any form HelpLineForms lists, written with or
// without separators, and returns it in E.164 ("+49116123" for 116 123,
// "+498001110111" for 0800 111 0 111). A call to one keeps its place in
// the call journal, but its number is stored and shown nowhere (decision
// P86).
func (p *Plan) HelpLine(dialled string) (string, bool) {
	key, ok := EmergencyKey(dialled)
	if !ok || len(p.HelpLines) == 0 {
		return "", false
	}
	e, ok := p.HelpLineForms()[key]
	return e, ok
}

// HelpLineForms maps every form in which a phone, an app, a link or a
// redial can carry a help line of the plan to the help line in E.164. It
// is the twin of EmergencyForms. For a short code S (Germany: 116123) the
// forms are S, S after the national prefix, S after "+" or the
// international prefix and the country code, also with the national prefix
// kept by mistake ("+49116123", "+490116123", "0049116123"), the national
// and the 00 forms after a dialled prefix such as an outside-line 0, and
// each of these after a code that hides or shows the caller's number. A
// national number (08001110111) takes the same forms without the bare
// short code. As for emergency numbers, E.164 without its plus is no form:
// with an area code that is a local number.
func (p *Plan) HelpLineForms() map[string]string {
	base := map[string]string{}
	for _, h := range p.HelpLines {
		n := h.Number
		var nsn string
		national := []string{}
		if p.NationalPrefix != "" && strings.HasPrefix(n, p.NationalPrefix) {
			nsn = strings.TrimPrefix(n, p.NationalPrefix)
			national = append(national, n)
		} else {
			nsn = n
			national = append(national, n)
			if p.NationalPrefix != "" {
				national = append(national, p.NationalPrefix+n)
			}
		}
		e := "+" + p.CountryCode + nsn
		intl := []string{nsn}
		if p.NationalPrefix != "" {
			intl = append(intl, p.NationalPrefix+nsn)
		}
		for _, f := range intl {
			base["+"+p.CountryCode+f] = e
			base[p.InternationalPrefix+p.CountryCode+f] = e
			for _, pre := range p.EmergencyPlan.DialledPrefixes {
				base[pre+p.InternationalPrefix+p.CountryCode+f] = e
			}
		}
		for _, f := range national {
			base[f] = e
			for _, pre := range p.EmergencyPlan.DialledPrefixes {
				base[pre+f] = e
			}
		}
	}
	out := maps.Clone(base)
	for _, pre := range slices.Concat(clirCodes, p.AnonymousPrefixes) {
		for f, e := range base {
			if _, own := out[pre+f]; !own {
				out[pre+f] = e
			}
		}
	}
	return out
}

// helpLineShortCode returns the short code of a help line in E.164
// ("116123" for "+49116123"), which is dialled without the national
// prefix; false for any other number.
func (p *Plan) helpLineShortCode(e164 string) (string, bool) {
	for _, h := range p.HelpLines {
		if p.NationalPrefix != "" && strings.HasPrefix(h.Number, p.NationalPrefix) {
			continue
		}
		if e164 == "+"+p.CountryCode+h.Number {
			return h.Number, true
		}
	}
	return "", false
}

// HelpLineShort reports whether a help line in E.164 is a short code of the
// plan (116 123, France's 3919, Luxembourg's 12344): dialled without the
// national prefix and at most six digits long, the length of the EU's
// 116 numbers. Every other help line is a national number (0561 777447,
// Luxembourg's 2060 1060).
func (p *Plan) HelpLineShort(e164 string) bool {
	code, ok := p.helpLineShortCode(e164)
	return ok && len(code) <= 6
}

// EmergencyAliases maps every form of an emergency number that is no
// emergency number itself to the number ("0110" to "110", "+49112" to
// "112"), for the failsafe dialplan.
func (p *Plan) EmergencyAliases() map[string]string {
	out := p.EmergencyForms()
	for _, n := range p.EmergencyPlan.Numbers {
		delete(out, n)
	}
	return out
}

// StripAnonymous takes an anonymous prefix off a dialled string and
// reports whether there was one.
func (p *Plan) StripAnonymous(dialled string) (string, bool) {
	for _, pre := range p.AnonymousPrefixes {
		if rest, ok := strings.CutPrefix(dialled, pre); ok && rest != "" {
			return rest, true
		}
	}
	return dialled, false
}

// StripPresentation takes a code off a dialled string that hides or shows
// the caller's number for this one call, and reports whether there was
// one with something after it. The plan's anonymous prefixes ("3651" in
// France) and 3GPP's #31# hide the number (hide is true); 3GPP's *31#
// shows it. Only one code is taken off.
func (p *Plan) StripPresentation(dialled string) (rest string, hide, ok bool) {
	if rest, ok := p.StripAnonymous(dialled); ok {
		return rest, true, true
	}
	for _, pre := range clirCodes {
		if rest, ok := strings.CutPrefix(dialled, pre); ok && rest != "" {
			return rest, pre == "#31#", true
		}
	}
	return dialled, false, false
}

// PlusPrefixes are the codes after which a dialled string may carry a
// number in international form, plus and all ("#31#+49112", "3651+3317"):
// clirCodes and every plan's anonymous prefixes, sorted. Emergency takes an
// emergency number in that form, so whatever checks or cleans a dialled
// string before it reaches the engine keeps such a plus
// (clicktocall.CleanNumber, the apps' and the web caller's dial checks,
// whose tests compare their own list with the plans).
func PlusPrefixes() []string {
	out := slices.Clone(clirCodes)
	for _, c := range Countries() {
		if p, err := Get(c); err == nil {
			out = append(out, p.AnonymousPrefixes...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// ErrNotANumber is returned for a string that is no phone number of the
// outside world.
var ErrNotANumber = errors.New("numbering: not a phone number")

// Dialled turns what a person dials into E.164: "+49 30 23125000",
// "0049 30 23125000" and "030 23125000" all give "+493023125000". With an
// area code ("30"), a local number without the national prefix
// ("23125000") is completed with it; without one it is refused. A plan
// without a national prefix (open numbering: Italy, Luxembourg) takes the
// national number as dialled, "06 12345678" as "+390612345678". Internal
// numbers must be looked up before this.
func (p *Plan) Dialled(s, areaCode string) (string, error) {
	// A help line that is a short code (116 123, 3114) is no local number:
	// it goes out as it is, never after the area code. One that is also an
	// emergency number (the Swiss 143) takes the emergency route instead.
	if e, ok := p.HelpLine(s); ok {
		if _, emergency := p.Emergency(s); !emergency {
			return e, nil
		}
	}
	d := clean(s)
	if p.ShortNumber(d) {
		// A short service number goes out as dialled, never after the area
		// code (#1283)
		return "+" + p.CountryCode + d, nil
	}
	var e string
	neighbour, isNeighbour := p.neighbour(d)
	switch {
	case strings.HasPrefix(d, "+"):
		e = d
	case strings.HasPrefix(d, p.InternationalPrefix):
		e = "+" + strings.TrimPrefix(d, p.InternationalPrefix)
	case isNeighbour:
		e = neighbour
	case p.NationalPrefix != "" && strings.HasPrefix(d, p.NationalPrefix):
		nsn := strings.TrimPrefix(d, p.NationalPrefix)
		if len(nsn) < p.NationalMin || len(nsn) > p.NationalMax || nsn[0] == '0' {
			return "", ErrNotANumber
		}
		e = "+" + p.CountryCode + nsn
	case p.NationalPrefixOptional && len(d) == p.NationalMax && reDigits.MatchString(d) && d[0] != '0':
		// North America: the whole number without the 1
		e = "+" + p.CountryCode + d
	case p.NationalPrefix == "" && reDigits.MatchString(d):
		// Open numbering (Italy, Luxembourg): the national number is
		// dialled whole, a leading 0 included, and there are no local
		// numbers to complete.
		if len(d) < p.NationalMin || len(d) > p.NationalMax {
			return "", ErrNotANumber
		}
		e = "+" + p.CountryCode + d
	case areaCode != "" && reDigits.MatchString(d) && d[0] != '0':
		nsn := areaCode + d
		if len(nsn) > p.NationalMax {
			return "", ErrNotANumber
		}
		e = "+" + p.CountryCode + nsn
	default:
		return "", ErrNotANumber
	}
	if !ValidE164(e) {
		return "", ErrNotANumber
	}
	if p.Domestic(e) {
		nsn := e[1+len(p.CountryCode):]
		if len(nsn) < p.NationalMin || len(nsn) > p.NationalMax || (nsn[0] == '0' && p.NationalPrefix != "") {
			return "", ErrNotANumber
		}
		for _, np := range p.NotPublic {
			if strings.HasPrefix(nsn, np) {
				return "", ErrNotANumber
			}
		}
		for _, n := range p.NotDialled {
			if len(nsn) == n.Digits && strings.HasPrefix(nsn, n.Prefix) {
				return "", ErrNotANumber
			}
		}
	}
	return e, nil
}

// neighbour reads digits dialled with one of the plan's NeighbourPrefixes.
func (p *Plan) neighbour(d string) (string, bool) {
	if !reDigits.MatchString(d) {
		return "", false
	}
	for _, n := range p.NeighbourPrefixes {
		if rest, ok := strings.CutPrefix(d, n.Prefix); ok && len(rest) == n.Digits && rest[0] != '0' {
			return "+" + n.CountryCode + rest, true
		}
	}
	return "", false
}

// Received turns a caller's number as a provider sends it into E.164.
// as says how the provider writes numbers; the forms with a plus, with
// the international prefix and with the national prefix are read
// whatever as says, and digits that start with the country code only with
// FormatE164NoPlus. An anonymous or unreadable number gives "" and false.
func (p *Plan) Received(s string, as Format) (string, bool) {
	d := clean(s)
	if d == "" || strings.EqualFold(d, "anonymous") || !reDigits.MatchString(strings.TrimPrefix(d, "+")) {
		return "", false
	}
	if as == FormatE164NoPlus && !strings.HasPrefix(d, "+") && !strings.HasPrefix(d, "0") {
		d = "+" + d
	}
	e, err := p.Dialled(d, "")
	if err != nil {
		return "", false
	}
	return e, true
}

// Domestic reports whether an E.164 number belongs to the plan's country.
func (p *Plan) Domestic(e164 string) bool {
	return strings.HasPrefix(e164, "+"+p.CountryCode)
}

// Mobile reports whether an E.164 number is a mobile number of the plan's
// country.
func (p *Plan) Mobile(e164 string) bool {
	if !p.Domestic(e164) {
		return false
	}
	nsn := e164[1+len(p.CountryCode):]
	for _, m := range p.MobilePrefixes {
		if strings.HasPrefix(nsn, m) {
			return true
		}
	}
	return false
}

// Format writes an E.164 number the way a provider wants it. A number of
// another country in FormatNational is written with the international
// prefix. A string that is no E.164 number comes back unchanged.
func (p *Plan) Format(e164 string, f Format) string {
	if !ValidE164(e164) {
		return e164
	}
	digits := e164[1:]
	switch f {
	case FormatE164NoPlus:
		return digits
	case FormatInternational00:
		return p.InternationalPrefix + digits
	case FormatNational:
		if code, ok := p.helpLineShortCode(e164); ok {
			return code
		}
		if p.Domestic(e164) {
			// A short service number goes out bare, never after the
			// national prefix ("0115")
			if nsn := digits[len(p.CountryCode):]; p.ShortNumber(nsn) {
				return nsn
			}
		}
		if p.Domestic(e164) {
			return p.NationalPrefix + digits[len(p.CountryCode):]
		}
		return p.InternationalPrefix + digits
	}
	return e164
}

// Display writes an E.164 number for people in the plan's country: the
// national form for its own numbers, E.164 for the others.
func (p *Plan) Display(e164 string) string {
	if p.Domestic(e164) {
		return p.Format(e164, FormatNational)
	}
	return e164
}

// Anonymous is the pattern that matches a caller without a number.
const Anonymous = "anonymous"

var rePattern = regexp.MustCompile(`^(\*|\*?\+?[0-9]{1,15}\*?)$`)

// ValidPattern reports whether p is a number pattern: "anonymous", "*"
// for every number, or digits with an optional leading plus and a "*" at
// the start or the end ("+4930*" starts with +4930, "*000" ends with
// 000).
func ValidPattern(p string) bool {
	return p == Anonymous || rePattern.MatchString(p)
}

// LeadingNumber is the number at the start of a received number: what
// comes before the first byte that cannot be part of one (a digit, a
// separator, or a plus with nothing but separators before it).
// "+49 30 23125100x5", "+4930231251;foo", "+493023125100#" and a number
// followed by stray bytes give the number alone; "(+493023125100)" gives
// it with its brackets (#1976).
func LeadingNumber(s string) string {
	s = strings.TrimSpace(s)
	first := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			first = false
		case c == '+' && first:
			first = false
		case strings.IndexByte(EmergencySeparators, c) >= 0:
		default:
			return s[:i]
		}
	}
	return s
}

// E164Patterns are the forms of a block pattern that can match an E.164
// number, as Match reads them: the pattern in E.164 (PatternE164) when
// that is a valid pattern, a pattern that starts with "*" as it was
// written, and "anonymous". A form that cannot match an E.164 number (one
// the plan cannot write in E.164, or longer than E.164 allows) is left
// out, so the list holds only what a reader of E.164 numbers needs
// (#1976).
func (p *Plan) E164Patterns(pattern string) []string {
	switch {
	case pattern == Anonymous || pattern != "*" && strings.HasPrefix(pattern, "*") && ValidPattern(pattern):
		return []string{pattern}
	case p == nil:
		return nil
	}
	if e := p.PatternE164(pattern); strings.HasPrefix(e, "+") && ValidPattern(e) {
		return []string{e}
	}
	return nil
}

// DropSeparators takes every byte of EmergencySeparators out of s, byte by
// byte as FILTER does: the bytes people write numbers with, tabs and line
// breaks included.
func DropSeparators(s string) string {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(EmergencySeparators, s[i]) < 0 {
			b = append(b, s[i])
		}
	}
	return string(b)
}

// WithoutSeparators takes every separator out of a dialled number: the
// dashes and spaces text carries (TypographicSeparators), each as the
// whole character, then the bytes of EmergencySeparators. A number that
// is an extension once they are gone ("(202", " 202") is that extension,
// as the apps read it (#1971).
func WithoutSeparators(s string) string {
	for _, t := range TypographicSeparators {
		s = strings.ReplaceAll(s, t, "")
	}
	return DropSeparators(s)
}

// areaCodeDigits is how long an area code is where the national prefix may
// be left out: North America.
const areaCodeDigits = 3

// PatternE164 writes the number part of a pattern in E.164, so a pattern
// written in national or international form matches the E.164 numbers
// calls carry: "030 23125100" and "0049 30 23125100" give "+493023125100",
// "030231*" gives "+4930231*". A pattern that is already E.164, one that
// starts with "*", "anonymous", a form that is only a prefix ("0*", "00*"
// where 0 is the national prefix), and a number the plan cannot read come
// back unchanged. Where the plan has no national prefix (Italy,
// Luxembourg) a leading 0 is part of the number: "0*" gives "+390*". Where
// the national prefix may be left out (North America) "312*" gives "+1312*";
// fewer digits than an area code stay as written, as "31*" may mean the
// Netherlands and "2*" the extensions.
func (p *Plan) PatternE164(pattern string) string {
	if pattern == Anonymous || strings.HasPrefix(pattern, "*") || strings.HasPrefix(pattern, "+") {
		return pattern
	}
	digits, star := strings.CutSuffix(pattern, "*")
	if !star {
		if e, err := p.Dialled(digits, ""); err == nil {
			return e
		}
		return pattern
	}
	var e string
	switch {
	case p.InternationalPrefix != "" && strings.HasPrefix(digits, p.InternationalPrefix):
		e = strings.TrimPrefix(digits, p.InternationalPrefix)
		if e == "" {
			return pattern
		}
		e = "+" + e
	case p.NationalPrefix != "" && strings.HasPrefix(digits, p.NationalPrefix):
		nsn := strings.TrimPrefix(digits, p.NationalPrefix)
		if nsn == "" {
			return pattern
		}
		e = "+" + p.CountryCode + nsn
	case p.NationalPrefix == "",
		p.NationalPrefixOptional && len(digits) >= areaCodeDigits && digits[0] != '0' && len(digits) <= p.NationalMax:
		e = "+" + p.CountryCode + digits
	default:
		return pattern
	}
	return e + "*"
}

// MatchAnyForm reports whether an E.164 number matches a pattern in the
// form it was written or in E.164 (PatternE164), so a pattern written in
// national or international form means the same in a block, for calls and
// texts, and in an inbound rule (#1944). A nil plan matches as written only.
func (p *Plan) MatchAnyForm(pattern, number string) bool {
	return Match(pattern, number) || p != nil && Match(p.PatternE164(pattern), number)
}

// Match reports whether an E.164 number matches a pattern. An empty number
// is an anonymous caller and matches only "anonymous" and "*".
func Match(pattern, number string) bool {
	switch {
	case pattern == Anonymous:
		return number == ""
	case pattern == "*":
		return true
	case number == "":
		return false
	case strings.HasSuffix(pattern, "*") && strings.HasPrefix(pattern, "*"):
		return strings.Contains(number, strings.Trim(pattern, "*"))
	case strings.HasSuffix(pattern, "*"):
		return strings.HasPrefix(number, strings.TrimSuffix(pattern, "*"))
	case strings.HasPrefix(pattern, "*"):
		return strings.HasSuffix(number, strings.TrimPrefix(pattern, "*"))
	}
	return number == pattern
}
