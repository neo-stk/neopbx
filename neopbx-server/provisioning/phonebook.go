package provisioning

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// PhonebookFile is the name of the phonebook in a phone's own folder
// (FolderURL). It is the name Grandstream phones ask for by themselves
// (GXP Series XML Phonebook Guide).
const PhonebookFile = "phonebook.xml"

// phonebookName matches PhonebookFile and the name with whose list it is
// (phonebook), which a phone that gets another person asks for anew. The
// server answers the list of now under either, in the maker's format whatever
// the ending.
var phonebookName = regexp.MustCompile(`(?i)^phonebook(-[0-9]+)*\.(xml|csv|txt)$`)

// IsPhonebookFile reports whether a phone asks for its phonebook with the name:
// the one file a phone may ask for with POST, as Snom's do.
func IsPhonebookFile(name string) bool { return phonebookName.MatchString(name) }

// MaxContacts is how many contacts a phone gets. Yealink advises fewer than
// 5000 and a file under 768 KB on phones with a black and white display,
// Grandstream's GXP21xx and Mitel's phones keep 2000 (phonebookFormat.max for
// those that keep fewer).
const MaxContacts = 2000

// phonebooksPerMinute is how often one phone may load its phonebook.
const phonebooksPerMinute = 10

// phonebookRefresh is how often a phone loads the server's phonebook.
const phonebookRefresh = 6 * 3600

// sharedPhonebookRefresh is the same for a phone people take turns at: the
// shortest its maker allows, so what the last person saw goes soon. That is
// an hour on Yealink phones (flash_time), five minutes on Grandstream's
// (phonebook.download.interval), two hours on its GXV33xx and an hour on Snom's
// (extdir_interval). Mitel and AudioCodes phones ask when they read their files,
// which NeoPBX can tell a Mitel phone to do.
func sharedPhonebookRefresh(m *Model) int {
	switch {
	case m.Family == "GXV33xx":
		return 2 * 3600
	case m.VendorID == "grandstream":
		return minPhonebookRefresh
	}
	return 3600
}

// minPhonebookRefresh is the shortest refresh of the server's phonebook.
const minPhonebookRefresh = 300

// phonebookLogEvery is how often the fetch log shows a phone that loads the
// same phonebook again and again.
const phonebookLogEvery = time.Hour

// Contact is an entry of the phonebook a phone loads.
type Contact struct {
	Name    string
	Company string
	Numbers []ContactNumber
}

// ContactNumber is a number as the phone dials it. Kind is one of the
// phonebook's kinds, "" for an extension.
type ContactNumber struct{ Kind, Number string }

// Phonebooks is what a Store that serves the phones' phonebook also does
// (#2664).
type Phonebooks interface {
	// Contacts lists what a phone may show, MaxContacts at most: what the
	// person of its extension sees in the phonebook and among the
	// colleagues. A phone people take turns at has no personal contacts, and
	// none at all while nobody is logged in.
	Contacts(ctx context.Context, ph Phone) ([]Contact, error)
	// PhonebookOf names whose list that is, in digits and dashes: another
	// person at the phone is another name. "" is nobody's: the phone may
	// show nothing.
	PhonebookOf(ctx context.Context, ph Phone) (string, error)
}

// phonebookFormat is how the phones of a vendor load a phonebook.
type phonebookFormat struct {
	// ending is that of the file's name, max how many contacts a phone keeps
	// when that is less than MaxContacts.
	ending string
	max    int
	// copies: the phone copies what it loads into its own contacts, where only
	// the next load replaces it.
	copies bool
	// notShared: nobody can tell the phone to read its files after a logout, so
	// one that people take turns at loads none.
	notShared bool
	// xml or text writes the contacts, with the words for the kinds of a number.
	xml  func(contacts []Contact, kind func(string) string) any
	text func(contacts []Contact) string
}

// maxAudiocodesContacts is the most a phone's corporate directory holds
// (personal_settings/max_directory_size).
const maxAudiocodesContacts = 700

var phonebookFormats = map[string]phonebookFormat{
	"yealink":     {ending: ".xml", xml: yealinkPhonebook},
	"grandstream": {ending: ".xml", copies: true, xml: grandstreamPhonebook},
	"snom":        {ending: ".xml", copies: true, max: 1000, xml: snomPhonebook},
	"mitel":       {ending: ".csv", text: mitelPhonebook},
	"audiocodes":  {ending: ".txt", max: maxAudiocodesContacts, notShared: true, text: audiocodesPhonebook},
}

// servesPhonebook reports whether the phone loads the server's phonebook:
// the setting is on, the phone names no phonebook of its own, its files
// carry the address, and it is no door station.
func (s *Service) servesPhonebook(set Settings, ph Phone, m *Model, dev Device) bool {
	_, ok := s.Store.(Phonebooks)
	format := phonebookFormats[m.VendorID]
	return ok && format.ending != "" && !(format.notShared && dev.Shared != nil) && set.Phonebook && ph.Settings.Phonebook == nil && dev.DoorCode == "" &&
		contains(s.Carries(m), CarriesPhonebook)
}

// LoadsPhonebook reports whether the phone's file names the server's
// phonebook, or would with somebody at the phone.
func (s *Service) LoadsPhonebook(ctx context.Context, ph Phone) bool {
	set, err := s.Settings(ctx)
	m := s.Catalog.Model(ph.Model)
	if err != nil || m == nil || ph.DeviceID == "" {
		return false
	}
	dev, err := s.Store.Device(ctx, ph.DeviceID)
	return err == nil && s.servesPhonebook(set, ph, m, dev)
}

// phonebook is the server's phonebook as the phone's file names it, nil
// when the phone loads none. The address is in the phone's own folder, so
// it works for as long as the phone's own URL does.
//
// What a phone loaded must go with its person. A Yealink, Mitel or AudioCodes
// phone gets an address of its own for each person, and its remote phonebook is
// switched off while the phone may show nothing. A Grandstream or Snom phone
// copies what it loads into its own contacts, where only the next load replaces
// it: it keeps the one address and loads an empty list.
func (s *Service) phonebook(ctx context.Context, set Settings, ph Phone, m *Model, dev Device, lang string) (*Phonebook, error) {
	if set.Base() == "" || !s.servesPhonebook(set, ph, m, dev) {
		return nil, nil
	}
	of, err := s.Store.(Phonebooks).PhonebookOf(ctx, ph)
	if err != nil {
		return nil, err
	}
	file := PhonebookFile
	if format := phonebookFormats[m.VendorID]; !format.copies {
		if of == "" {
			return nil, nil
		}
		file = "phonebook-" + of + format.ending
	}
	folder, err := s.FolderURL(set, ph)
	if err != nil {
		return nil, err
	}
	pb := &Phonebook{Name: "NeoPBX", URL: strings.TrimSuffix(folder, "/") + "/" + file, RefreshSeconds: phonebookRefresh, Own: true}
	if s.Text != nil {
		pb.Name = truncateUTF8(s.Text(lang, "server.nav.phonebook", nil), 64)
	}
	if dev.Shared != nil {
		pb.RefreshSeconds = sharedPhonebookRefresh(m)
	}
	return pb, nil
}

// bookLoad is a phone's last request for its phonebook in the logs.
type bookLoad struct {
	what   [sha256.Size]byte
	logged time.Time
}

// logPhonebook decides what a request for the phonebook leaves in the logs.
// Phones ask every few minutes to hours, and a broken one all the time: the
// audit log has a line when another list went out, or the same one to
// another address or program, and when a refusal starts; the fetch log has
// one more an hour.
func (s *Service) logPhonebook(req PhoneRequest, o outcome) outcome {
	if o.phone == nil || o.quiet {
		return o
	}
	if o.reason == ReasonRateLimited {
		o.unaudited = true
		return o
	}
	h := sha256.New()
	for _, part := range []string{o.reason, o.cert, req.Address, req.UserAgent, string(o.body)} {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	now := s.now()
	next := bookLoad{what: [sha256.Size]byte(h.Sum(nil)), logged: now}
	s.bookLoadsMu.Lock()
	defer s.bookLoadsMu.Unlock()
	if s.bookLoads == nil {
		s.bookLoads = map[string]bookLoad{}
	}
	if last, ok := s.bookLoads[o.phone.ID]; ok && last.what == next.what {
		o.unaudited = true
		if now.Sub(last.logged) < phonebookLogEvery {
			o.quiet = true
			return o
		}
	}
	s.bookLoads[o.phone.ID] = next
	return o
}

// decidePhonebook answers a phone that asks for its phonebook with the
// right token. The request passes the same checks as one for the phone's
// configuration.
func (s *Service) decidePhonebook(ctx context.Context, set Settings, req PhoneRequest, d Driver, m *Model, ph *Phone) outcome {
	refused := func(reason string) outcome {
		o := refuse(reason, false)
		o.phone, o.mac = ph, ph.MAC
		return o
	}
	if ph.DeviceID == "" {
		return refused(ReasonNotReady)
	}
	dev, err := s.Store.Device(ctx, ph.DeviceID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		logging.Logf("provisioning", "ERROR: read the device of %s: %v", ph, err)
		return outcome{status: http.StatusServiceUnavailable, reason: ReasonError, cert: CertNone, phone: ph, mac: ph.MAC}
	}
	if err != nil || !dev.Enabled {
		return refused(ReasonNotReady)
	}
	if !s.servesPhonebook(set, *ph, m, dev) {
		return refused(ReasonUnknownFile)
	}
	o := s.checkPhone(set, req, d, m, ph, FileSpec{Name: PhonebookFile, Secret: true}, false)
	if o.status != 0 {
		// The token is right, and a phone may ask for its phonebook with
		// another program than for its files, or without its certificate:
		// that is no attack. Naming another model or MAC address, or
		// the maker's certificate of another phone, counts as for its files, or
		// the phonebook would be the place to try them out
		_, named := d.ParseUserAgent(req.UserAgent)
		o.failure = o.failure && named && slices.Contains([]string{ReasonUserAgent, ReasonMAC, ReasonCertInvalid}, o.reason)
		return o
	}
	if ok, retry, first := s.books.Allow(ph.ID); !ok {
		o.status, o.reason, o.retry, o.quiet = http.StatusTooManyRequests, ReasonRateLimited, retry, !first
		return o
	}
	contacts, err := s.Store.(Phonebooks).Contacts(ctx, *ph)
	if err != nil {
		logging.Logf("provisioning", "ERROR: read the phonebook of %s: %v", ph, err)
		o.status, o.reason = http.StatusServiceUnavailable, ReasonError
		return o
	}
	lang := firstString(ph.Settings.Language, dev.Language, set.Language)
	kind := func(k string) string {
		if s.Text == nil || k == "" {
			return ""
		}
		return s.Text(lang, "webcaller.contacts.kind_"+k, nil)
	}
	format := phonebookFormats[m.VendorID]
	contacts = contacts[:min(len(contacts), cmp.Or(format.max, MaxContacts))]
	if format.text != nil {
		o.status, o.reason, o.body, o.ctype = http.StatusOK, ReasonPhonebook, []byte(format.text(contacts)), "text/plain; charset=utf-8"
		return o
	}
	var body bytes.Buffer
	body.WriteString(xml.Header)
	enc := xml.NewEncoder(&body)
	enc.Indent("", "  ")
	if err := enc.Encode(format.xml(contacts, kind)); err != nil {
		logging.Logf("provisioning", "ERROR: write the phonebook of %s: %v", ph, err)
		o.status, o.reason = http.StatusServiceUnavailable, ReasonError
		return o
	}
	o.status, o.reason, o.body, o.ctype = http.StatusOK, ReasonPhonebook, body.Bytes(), "text/xml; charset=utf-8"
	return o
}

// yealinkPhonebook is the format of Yealink's remote phone book
// (support.yealink.com, "Remote Phone Book").
func yealinkPhonebook(contacts []Contact, kind func(string) string) any {
	type telephone struct {
		Label  string `xml:"label,attr,omitempty"`
		Number string `xml:",chardata"`
	}
	type entry struct {
		Name      string
		Telephone []telephone
	}
	out := struct {
		XMLName xml.Name `xml:"YealinkIPPhoneDirectory"`
		Entries []entry  `xml:"DirectoryEntry"`
	}{}
	for _, c := range contacts {
		e := entry{Name: c.Name}
		for _, n := range c.Numbers {
			e.Telephone = append(e.Telephone, telephone{Label: kind(n.Kind), Number: n.Number})
		}
		out.Entries = append(out.Entries, e)
	}
	return out
}

// grandstreamPhonebook is the format of Grandstream's GXP Series XML
// Phonebook Guide. The phones know the types Work, Home and Mobile.
func grandstreamPhonebook(contacts []Contact, _ func(string) string) any {
	type phone struct {
		Type    string `xml:"type,attr"`
		Number  string `xml:"phonenumber"`
		Account int    `xml:"accountindex"`
	}
	type contact struct {
		FirstName string
		Company   string `xml:",omitempty"`
		Phone     []phone
	}
	out := struct {
		XMLName  xml.Name  `xml:"AddressBook"`
		Version  int       `xml:"version"`
		Contacts []contact `xml:"Contact"`
	}{Version: 1}
	for _, c := range contacts {
		e := contact{FirstName: c.Name, Company: c.Company}
		for _, n := range c.Numbers {
			t := map[string]string{"home": "Home", "mobile": "Mobile"}[n.Kind]
			if t == "" {
				t = "Work"
			}
			e.Phone = append(e.Phone, phone{Type: t, Number: n.Number})
		}
		out.Contacts = append(out.Contacts, e)
	}
	return out
}

// snomPhonebook is the format of a Snom desk phone's remote directory (Snom
// Service Hub, "Remote XML Directory"). complete has the phone drop what is not
// in the list any more: it is the only way an entry goes.
func snomPhonebook(contacts []Contact, _ func(string) string) any {
	type number struct {
		No       string `xml:"no,attr"`
		Type     string `xml:"type,attr"`
		Outgoing int    `xml:"outgoing_id,attr"`
	}
	type contact struct {
		Fav     bool     `xml:"fav,attr"`
		VIP     bool     `xml:"vip,attr"`
		Blocked bool     `xml:"blocked,attr"`
		First   string   `xml:"first_name"`
		Last    string   `xml:"last_name"`
		Numbers []number `xml:"numbers>number"`
	}
	out := struct {
		XMLName  xml.Name  `xml:"tbook"`
		E        int       `xml:"e,attr"`
		Complete bool      `xml:"complete,attr"`
		Version  string    `xml:"version,attr"`
		Contacts []contact `xml:"contact"`
	}{E: 2, Complete: true, Version: "2.0"}
	types := map[string]string{"": "extension", "work": "business", "home": "home", "mobile": "mobile"}
	for _, c := range contacts {
		e := contact{First: c.Name}
		for _, n := range c.Numbers {
			e.Numbers = append(e.Numbers, number{No: n.Number, Type: cmp.Or(types[n.Kind], "fixed")})
		}
		out.Contacts = append(out.Contacts, e)
	}
	return out
}

// csvField is a text in a file whose maker names no way to write a comma or a
// quotation mark: they become spaces.
func csvField(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '"' || unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
}

// mitelPhonebook is the format of a Mitel phone's CSV directory (Administrator
// Guide 6.4 SP3, "CSV-based directories"): 17 fields of the person, how many
// numbers follow, and each with its type and line.
func mitelPhonebook(contacts []Contact) string {
	var b strings.Builder
	for _, c := range contacts {
		var numbers []string
		used := map[int]bool{}
		for _, n := range c.Numbers {
			// 1 and 2 work, 3 cell, 4 and 5 home, 7 other
			types := map[string][]int{"": {1, 2}, "work": {1, 2}, "mobile": {3}, "home": {4, 5}}[n.Kind]
			t := 7
			if i := slices.IndexFunc(types, func(t int) bool { return !used[t] }); i >= 0 {
				t = types[i]
			}
			if used[t] {
				continue
			}
			used[t] = true
			numbers = append(numbers, strconv.Itoa(t), "1", csvField(n.Number))
		}
		if len(numbers) == 0 {
			continue
		}
		fields := make([]string, 17)
		fields[0], fields[2] = csvField(c.Name), csvField(c.Company)
		fields = append(append(fields, strconv.Itoa(len(numbers)/3)), numbers...)
		b.WriteString(strings.Join(fields, ",") + "\n")
	}
	return b.String()
}

// audiocodesPhonebook is the format of an AudioCodes phone's corporate
// directory (400HD Series Administrator's Manual 3.5.1, 6.1.2): the name and one
// number each for the office, home and mobile. A second one of a kind takes a
// line of its own.
func audiocodesPhonebook(contacts []Contact) string {
	var lines []string
	for _, c := range contacts {
		var rows [][3]string
		for _, n := range c.Numbers {
			at := map[string]int{"home": 1, "mobile": 2}[n.Kind]
			i := slices.IndexFunc(rows, func(r [3]string) bool { return r[at] == "" })
			if i < 0 {
				rows, i = append(rows, [3]string{}), len(rows)
			}
			rows[i][at] = csvField(n.Number)
		}
		for _, r := range rows {
			lines = append(lines, csvField(c.Name)+","+strings.Join(r[:], ","))
		}
	}
	lines = lines[:min(len(lines), maxAudiocodesContacts)]
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}
