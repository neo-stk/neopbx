package lookup

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// Mapping says how a provider is asked and how its answers read: the
// requests (lookup by number, and optionally by e-mail address, search, create and the call
// journal) and where a contact's values are in an answer. It is data: an
// admin copies a shipped template and changes it, or writes one.
type Mapping struct {
	// NumberFormats are the forms of the number a lookup tries, in order,
	// until one finds a contact: e164, e164_no_plus, national,
	// international_00 (numbering.Format).
	NumberFormats []string `json:"number_formats"`
	// Lookup asks "who is this number". It is required.
	Lookup Request `json:"lookup"`
	// LookupEmail asks who an e-mail address belongs to, for a website
	// visitor who gave one; nil for none. The mapping must name where a
	// contact's own address is (Contact.Email).
	LookupEmail *Request `json:"lookup_email"`
	// Contact reads a contact out of an element of an answer's items.
	Contact ContactMap `json:"contact"`
	// Search finds contacts by a text people type; nil for none.
	Search *Request `json:"search"`
	// Create makes a contact for a number nobody knows; nil for none. Its
	// answer is read like a lookup's.
	Create *Request `json:"create"`
	// Journal logs a call when it ends; nil for none.
	Journal *Request `json:"journal"`
}

// Request is one HTTP request to the provider. Path, the header values
// and Body are templates (expand.go).
type Request struct {
	// Method is GET, POST, PUT or PATCH.
	Method string `json:"method"`
	// Path follows the provider's address: it starts with "/" and may
	// hold a query.
	Path string `json:"path"`
	// Headers are added to the request.
	Headers []Header `json:"headers"`
	// ContentType of Body, which also says how values in it are escaped.
	ContentType string `json:"content_type"`
	// Body is sent with POST, PUT and PATCH.
	Body string `json:"body"`
	// Answer is json or xml.
	Answer string `json:"answer"`
	// Items is the path to the list of contacts in the answer; "" when
	// the answer is one contact.
	Items string `json:"items"`
}

// Header is a header of a request.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// ContactMap names the paths of a contact's values in an element of the
// answer's items. Name is used as it is, or First name and Last name
// joined.
type ContactMap struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Company   string `json:"company"`
	Email     string `json:"email"`
	// OpenURL is the path of a link that opens the contact at the
	// provider; OpenURLTemplate builds one from {base_url} and
	// {contact.id} instead.
	OpenURL         string `json:"open_url"`
	OpenURLTemplate string `json:"open_url_template"`
	// Numbers are the paths of the contact's phone numbers, which the
	// search in the web caller calls.
	Numbers []string `json:"numbers"`
	// Fields are more values to show, each with its label.
	Fields []FieldMap `json:"fields"`
	// Devices are the contact's computers with a link each, such as
	// NeoDesk's remote session; nil for none.
	Devices *DeviceMap `json:"devices"`
}

// FieldMap is one more value of a contact.
type FieldMap struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

// DeviceMap reads a contact's devices: Items is the path of the list in
// the contact's element, the others are paths in each device.
type DeviceMap struct {
	Items   string `json:"items"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Online  string `json:"online"`
	OpenURL string `json:"open_url"`
}

// The values each request may name.
var (
	lookupVars  = []string{"number", "number_e164", "number_digits"}
	emailVars   = []string{"email"}
	searchVars  = []string{"query"}
	createVars  = []string{"number", "number_e164", "number_digits", "first_name", "last_name", "company", "email"}
	journalVars = []string{"number", "number_e164", "number_digits", "contact.id", "contact.name", "call.id", "call.direction",
		"call.outcome", "call.answered", "call.started_at", "call.answered_at", "call.ended_at", "call.duration_seconds",
		"call.talk_seconds", "call.ring_seconds", "call.extension", "call.agent", "call.did", scoreVar}
	openURLVars = []string{"base_url", "contact.id"}
)

// The checks of a mapping. Each names what is wrong, for the API's code.
var (
	ErrMethod        = errors.New("lookup: method must be GET, POST, PUT or PATCH")
	ErrRequestPath   = errors.New("lookup: a request path starts with / and stays on the provider")
	ErrHeader        = errors.New("lookup: a header name or value is not allowed")
	ErrBody          = errors.New("lookup: the body is too long")
	ErrAnswer        = errors.New("lookup: the answer format must be json or xml")
	ErrNumberFormats = errors.New("lookup: unknown number format")
	ErrContactMap    = errors.New("lookup: the contact needs an id path and a name, first name, last name or company path")
	ErrFieldMap      = errors.New("lookup: a field needs a label and a path")
	ErrEmailUnmapped = errors.New("lookup: a lookup by e-mail address needs the path of the contact's address")
)

// MaxNumbers limits the phone numbers of a contact.
const MaxNumbers = 5

// MaxFields limits the extra fields of a contact.
const MaxFields = 10

// MaxHeaders limits the headers of a request.
const MaxHeaders = 10

// forbiddenHeaders are set by the client or carry the secret.
var forbiddenHeaders = map[string]bool{
	"host": true, "content-length": true, "transfer-encoding": true, "connection": true,
	"authorization": true, "proxy-authorization": true, "cookie": true, "te": true, "upgrade": true,
}

// Check refuses a mapping that does not hold together. Every path must
// read and every placeholder must name a value its request has.
func (m Mapping) Check() error {
	if len(m.NumberFormats) == 0 || len(m.NumberFormats) > len(numbering.Formats) {
		return ErrNumberFormats
	}
	seen := map[string]bool{}
	for _, f := range m.NumberFormats {
		if !numbering.ValidFormat(numbering.Format(f)) || seen[f] {
			return ErrNumberFormats
		}
		seen[f] = true
	}
	if err := m.Lookup.check(lookupVars); err != nil {
		return err
	}
	for _, r := range []struct {
		req  *Request
		vars []string
	}{{m.LookupEmail, emailVars}, {m.Search, searchVars}, {m.Create, createVars}, {m.Journal, journalVars}} {
		if r.req != nil {
			if err := r.req.check(r.vars); err != nil {
				return err
			}
		}
	}
	if m.LookupEmail != nil && m.Contact.Email == "" {
		return ErrEmailUnmapped
	}
	return m.Contact.check()
}

func (r Request) check(vars []string) error {
	switch r.Method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch:
	default:
		return ErrMethod
	}
	if !strings.HasPrefix(r.Path, "/") || strings.HasPrefix(r.Path, "//") || len(r.Path) > 2000 ||
		strings.ContainsAny(r.Path, " \t\r\n#\\") {
		return ErrRequestPath
	}
	if err := checkTemplate(r.Path, vars); err != nil {
		return err
	}
	if len(r.Headers) > MaxHeaders {
		return ErrHeader
	}
	for _, h := range r.Headers {
		if !headerName(h.Name) || forbiddenHeaders[strings.ToLower(h.Name)] || len(h.Value) > 1000 ||
			strings.ContainsAny(h.Value, "\r\n") {
			return ErrHeader
		}
		if err := checkTemplate(h.Value, vars); err != nil {
			return err
		}
	}
	if len(r.Body) > 8000 || len(r.ContentType) > 200 || strings.ContainsAny(r.ContentType, "\r\n") {
		return ErrBody
	}
	if r.Method == http.MethodGet && r.Body != "" {
		return ErrBody
	}
	if err := checkTemplate(r.Body, vars); err != nil {
		return err
	}
	if r.Answer != FormatJSON && r.Answer != FormatXML {
		return ErrAnswer
	}
	return CheckPath(r.Items)
}

// names reports whether the request uses a value.
func (r Request) names(value string) bool {
	parts := []string{r.Path, r.Body}
	for _, h := range r.Headers {
		parts = append(parts, h.Value)
	}
	for _, t := range parts {
		if slices.Contains(placeholders(t), value) {
			return true
		}
	}
	return false
}

func headerName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

func (c ContactMap) check() error {
	if c.ID == "" || (c.Name == "" && c.FirstName == "" && c.LastName == "" && c.Company == "") {
		return ErrContactMap
	}
	for _, p := range []string{c.ID, c.Name, c.FirstName, c.LastName, c.Company, c.Email, c.OpenURL} {
		if err := CheckPath(p); err != nil {
			return err
		}
	}
	if len(c.Numbers) > MaxNumbers {
		return ErrContactMap
	}
	for _, p := range c.Numbers {
		if p == "" {
			return ErrContactMap
		}
		if err := CheckPath(p); err != nil {
			return err
		}
	}
	if len(c.OpenURLTemplate) > 2000 {
		return ErrContactMap
	}
	if err := checkTemplate(c.OpenURLTemplate, openURLVars); err != nil {
		return err
	}
	if len(c.Fields) > MaxFields {
		return ErrFieldMap
	}
	for _, f := range c.Fields {
		if strings.TrimSpace(f.Label) == "" || utf8.RuneCountInString(f.Label) > 60 || f.Path == "" {
			return ErrFieldMap
		}
		if err := CheckPath(f.Path); err != nil {
			return err
		}
	}
	if d := c.Devices; d != nil {
		if d.ID == "" || d.Name == "" {
			return ErrContactMap
		}
		for _, p := range []string{d.Items, d.ID, d.Name, d.Online, d.OpenURL} {
			if err := CheckPath(p); err != nil {
				return err
			}
		}
	}
	return nil
}

// ShippedTemplate is a template that comes with NeoPBX: a mapping and the
// provider settings that go with it.
type ShippedTemplate struct {
	// ID names it: neodesk, rest_json.
	ID       string
	AuthKind string
	// AuthHeader is the header of an API key.
	AuthHeader string
	Mapping    Mapping
}

// The authentication kinds.
const (
	AuthNone   = "none"
	AuthAPIKey = "api_key"
	AuthBearer = "bearer"
	AuthBasic  = "basic"
	AuthOAuth2 = "oauth2"
)

// Shipped templates. NeoDesk is the first: its console answers who has a
// number, with the person's or client's devices and a link to start a
// remote session on each (docs/lookup.md, "NeoDesk"). rest_json is the
// documented example of a contact API that speaks JSON.
const (
	TemplateNeoDesk  = "neodesk"
	TemplateRESTJSON = "rest_json"
	TemplateCustom   = "custom"
)

// NeoDeskPath is the route of NeoDesk's console that the NeoDesk template
// asks.
const NeoDeskPath = "/api/integrations/neopbx/contacts"

// Templates lists the shipped templates.
func Templates() []ShippedTemplate {
	return []ShippedTemplate{
		{
			ID: TemplateNeoDesk, AuthKind: AuthBearer,
			Mapping: Mapping{
				NumberFormats: []string{string(numbering.FormatE164)},
				Lookup:        Request{Method: http.MethodGet, Path: NeoDeskPath + "?number={number}", Answer: FormatJSON, Items: "data.items"},
				Search:        &Request{Method: http.MethodGet, Path: NeoDeskPath + "?q={query}", Answer: FormatJSON, Items: "data.items"},
				Contact: ContactMap{
					ID: "id", Name: "name", Company: "company", Email: "email", OpenURL: "open_url", Numbers: []string{"phone"},
					Devices: &DeviceMap{Items: "devices", ID: "id", Name: "name", Online: "online", OpenURL: "connect_url"},
				},
			},
		},
		{
			ID: TemplateRESTJSON, AuthKind: AuthAPIKey, AuthHeader: "X-API-Key",
			Mapping: Mapping{
				NumberFormats: []string{string(numbering.FormatE164), string(numbering.FormatNational)},
				Lookup:        Request{Method: http.MethodGet, Path: "/contacts?phone={number}", Answer: FormatJSON, Items: "contacts"},
				LookupEmail:   &Request{Method: http.MethodGet, Path: "/contacts?email={email}", Answer: FormatJSON, Items: "contacts"},
				Search:        &Request{Method: http.MethodGet, Path: "/contacts?search={query}", Answer: FormatJSON, Items: "contacts"},
				Create: &Request{Method: http.MethodPost, Path: "/contacts", ContentType: "application/json", Answer: FormatJSON,
					Body: `{"first_name":"{first_name}","last_name":"{last_name}","company":"{company}","email":"{email}","phone":"{number_e164}"}`},
				Journal: &Request{Method: http.MethodPost, Path: "/calls", ContentType: "application/json", Answer: FormatJSON,
					Body: `{"contact_id":"{contact.id}","phone":"{number_e164}","direction":"{call.direction}","outcome":"{call.outcome}",` +
						`"started_at":"{call.started_at}","duration_seconds":{call.duration_seconds},"talk_seconds":{call.talk_seconds},` +
						`"agent":"{call.agent}","extension":"{call.extension}"}`},
				Contact: ContactMap{
					ID: "id", FirstName: "first_name", LastName: "last_name", Company: "company", Email: "email", Numbers: []string{"phone"},
					OpenURLTemplate: "{base_url}/contacts/{contact.id}",
					Fields:          []FieldMap{{Label: "Customer number", Path: "customer_number"}},
				},
			},
		},
	}
}

// Shipped returns a shipped template by id.
func Shipped(id string) (ShippedTemplate, bool) {
	for _, t := range Templates() {
		if t.ID == id {
			return t, true
		}
	}
	return ShippedTemplate{}, false
}

// webURL keeps a link people open only when it is an absolute http or
// https URL, so an answer cannot put a javascript: link into a page.
func webURL(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 2000 {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return ""
	}
	return u.String()
}
