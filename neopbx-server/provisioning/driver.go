package provisioning

import (
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"
	"text/template"
)

// FileKind says what a file holds.
type FileKind string

const (
	// FileConfig holds the phone's configuration, built from its Profile.
	FileConfig FileKind = "config"
	// FileBootstrap moves a phone that came by MAC to its own URL.
	FileBootstrap FileKind = "bootstrap"
	// FilePlaceholder is a file a phone asks for on the way that NeoPBX
	// leaves empty. It is the same for every phone.
	FilePlaceholder FileKind = "placeholder"
)

// FileSpec is one file a phone fetches.
type FileSpec struct {
	// Name is the file name as the phone asks for it.
	Name string
	Kind FileKind
	// Template is the template in the vendor's folder.
	Template string
	// Secret is set when the file holds a password or the phone's own
	// URL. A secret file goes out only over HTTPS.
	Secret      bool
	ContentType string
	// Clears is set on a common file that makes the phone drop the settings
	// it had. On the MAC path it goes only to a phone that gets its own file
	// too, as far as the request names the phone.
	Clears bool
	// Keeps is set on a phone's own file that tells it to keep to its own
	// folder (macPathUntilOwnFile).
	Keeps bool
}

// UserAgent is what a phone says about itself in its User-Agent header.
type UserAgent struct {
	// Model is the model as the phone names it ("T54W", "D385").
	Model string
	// Firmware is the version it runs, "" when the header has none.
	Firmware string
	// MAC is the MAC address in the header, 12 lowercase hex digits; ""
	// when the header has none.
	MAC string
}

// RenderInput is what a template gets.
type RenderInput struct {
	// Profile is the phone's profile; nil for bootstrap and placeholder
	// files.
	Profile *Profile
	Model   *Model
	// MAC is the phone's MAC address.
	MAC string
	// PhoneURL is the phone's own URL, for bootstrap files.
	PhoneURL string
	// Trust is what the phone needs to check the server's certificate, nil
	// for one from a public authority.
	Trust *PhoneTrust
	// Redacted renders passwords as "********", for the preview in the
	// console.
	Redacted bool
}

// Rendered is a written file.
type Rendered struct {
	Body []byte
	// Warnings name settings of the profile the model or the driver
	// cannot carry; the file leaves them out.
	Warnings []string
	// Coded are those of them with a code, by their sentence in Warnings.
	Coded map[string]Warning
}

// Driver writes one vendor's files.
type Driver interface {
	Vendor() *Vendor
	// Files are the files a phone of the model fetches from its own
	// folder, in the order it asks for them.
	Files(m *Model, mac string) []FileSpec
	// PhoneURL is the address to give a phone so that it fetches Files
	// from folder, its own URL, which ends in "/".
	PhoneURL(folder string) string
	// BootstrapFile matches a name asked for on the MAC path. It returns
	// the file and the MAC address the name carries ("" when the name has
	// none). ok is false for a name that is not this vendor's.
	BootstrapFile(name string) (spec FileSpec, mac string, ok bool)
	// ParseUserAgent reads the User-Agent header of the vendor's phones;
	// ok is false for a header that is not one of them.
	ParseUserAgent(ua string) (UserAgent, bool)
	// Render writes a file.
	Render(spec FileSpec, in RenderInput) (Rendered, error)
}

// redactedPassword stands for every password in a preview.
const redactedPassword = "********"

// templateDriver is what the vendors' drivers share: the vendor's
// templates, parsed with the vendor's functions, and a view that turns a
// RenderInput into what the templates read.
type templateDriver struct {
	vendor    *Vendor
	templates *template.Template
	// view makes the data of one file. It adds what the profile holds
	// but the vendor cannot carry to warn.
	view viewFunc
}

// viewFunc makes the data of one file for a vendor's templates.
type viewFunc func(v *Vendor, spec FileSpec, in RenderInput, warn func(string, ...any)) (any, error)

// newTemplateDriver parses vendors/<vendor>/*.tmpl with funcs.
func newTemplateDriver(v *Vendor, funcs template.FuncMap, view viewFunc) (*templateDriver, error) {
	t := template.New(v.ID).Option("missingkey=error").Funcs(funcs)
	names, err := fs.Glob(vendorFiles, path.Join("vendors", v.ID, "*.tmpl"))
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		raw, err := fs.ReadFile(vendorFiles, name)
		if err != nil {
			return nil, err
		}
		if _, err := t.New(path.Base(name)).Parse(string(raw)); err != nil {
			return nil, fmt.Errorf("vendor %s: %w", v.ID, err)
		}
	}
	return &templateDriver{vendor: v, templates: t, view: view}, nil
}

func (d *templateDriver) Vendor() *Vendor { return d.vendor }

func (d *templateDriver) Render(spec FileSpec, in RenderInput) (Rendered, error) {
	if spec.Kind == FileConfig {
		if in.Profile == nil {
			return Rendered{}, fmt.Errorf("provisioning: %s needs a profile", spec.Name)
		}
		if err := in.Profile.Validate(); err != nil {
			return Rendered{}, err
		}
		if in.Profile.Model != in.Model.ID {
			return Rendered{}, fmt.Errorf("provisioning: the profile is for %s, not %s", in.Profile.Model, in.Model.ID)
		}
		if in.Redacted {
			p := *in.Profile
			p.Lines = append([]Line(nil), p.Lines...)
			for i := range p.Lines {
				p.Lines[i].Password = redactedPassword
			}
			if p.AdminPassword != "" {
				p.AdminPassword = redactedPassword
			}
			if p.DoorCode != "" {
				p.DoorCode = redactedPassword
			}
			in.Profile = &p
		}
	}
	if spec.Kind == FileBootstrap {
		if err := checkURL("phone_url", in.PhoneURL, 511); err != nil {
			return Rendered{}, err
		}
	}
	var warnings []string
	coded := map[string]Warning{}
	warn := func(format string, args ...any) {
		text := fmt.Sprintf(format, args...)
		warnings = append(warnings, text)
		if w, ok := codedWarning(format, args); ok {
			coded[text] = w
		}
	}
	if spec.Kind == FileConfig {
		for _, l := range in.Profile.LeftOut {
			warnCode(warn, l.Code, l.Value)
		}
		in.Trust.warn(in.Model, warn)
		if in.Profile.DoorCode != "" && !writesDoorCode(in.Model) {
			warnCode(warn, WarnDoorCode, in.Model.Name)
		}
		if in.Profile.Shared && !writesCallHistory(in.Model) {
			warnCode(warn, WarnHistoryStays, in.Model.Name)
		}
		if in.Profile.KeyTransfer != "" && in.Model.KeyCapacity() > 0 && !writesKeyTransfer(in.Model) {
			warn("set on the phone what a key does during a call: NeoPBX writes no such setting for the %s", in.Model.Name)
		}
	}
	data, err := d.view(d.vendor, spec, in, warn)
	if err != nil {
		return Rendered{}, err
	}
	var b bytes.Buffer
	if err := d.templates.ExecuteTemplate(&b, spec.Template, data); err != nil {
		return Rendered{}, fmt.Errorf("vendor %s, %s: %w", d.vendor.ID, spec.Template, err)
	}
	sort.Strings(warnings)
	return Rendered{Body: b.Bytes(), Warnings: warnings, Coded: coded}, nil
}

// keySlot is a key placed on the phone or a module, with the kind the
// vendor needs.
type keySlot struct {
	Key
	// Module is 0 for the phone's own keys, else the expansion module
	// from 1.
	Module int
	// Position counts from 1 on the phone or on the module.
	Position int
	// Set is false for a key the profile leaves out.
	Set bool
}

// placeKeys lays the profile's keys out over the phone and its modules.
// Every key of the phone is listed: a key the profile leaves out is a
// line key for line n at position n while there are lines, and empty
// after that, so a key removed in NeoPBX is removed on the phone too. So
// are the keys of every module the model takes, whether one is attached or
// not: a phone keeps what its file leaves out, and nothing says that a
// module had keys before (#2769).
func placeKeys(p *Profile, m *Model) ([]keySlot, error) {
	set := map[int]Key{}
	for _, k := range p.Keys {
		if k.Index > m.KeyCapacity() {
			return nil, invalid("keys", "key %d does not exist on a %s with %d expansion modules", k.Index, m.Name, expansionModules(m))
		}
		set[k.Index] = k
	}
	total := m.KeyCapacity()
	out := make([]keySlot, 0, total)
	for i := 1; i <= total; i++ {
		s := keySlot{Position: i}
		if i > m.LineKeys {
			s.Module = (i-m.LineKeys-1)/m.Expansion.Keys + 1
			s.Position = (i-m.LineKeys-1)%m.Expansion.Keys + 1
		}
		if k, ok := set[i]; ok {
			s.Key, s.Set = k, true
		} else if i <= len(p.Lines) && i <= m.LineKeys {
			s.Key = Key{Index: i, Kind: KeyLine, Line: i}
		} else {
			s.Key = Key{Index: i, Kind: KeyNone}
		}
		if s.Line == 0 {
			s.Line = 1
		}
		out = append(out, s)
	}
	return out, nil
}

func expansionModules(m *Model) int {
	if m.Expansion == nil {
		return 0
	}
	return m.Expansion.Modules
}

// codecsFor keeps the profile's codecs the model has, in order, and warns
// about the others. A model that has none of them gets its own codecs, so
// the phone still has a file and registers, and a warning says that its
// calls find no codec.
func codecsFor(p *Profile, m *Model, warn func(string, ...any)) []string {
	var out []string
	for _, c := range p.Codecs {
		if m.Supports(c) {
			out = append(out, c)
		} else {
			warnCode(warn, WarnCodecMissing, m.Name, c)
		}
	}
	if len(out) == 0 {
		warnCode(warn, WarnNoCodec, m.Name, strings.Join(m.Codecs, ", "))
		return slices.Clone(m.Codecs)
	}
	return out
}

// lookup maps a generic value through one of the vendor's maps and warns
// when the vendor lacks it. An empty value is no setting.
func lookup(v *Vendor, mapName, key, what string, warn func(string, ...any)) string {
	if key == "" {
		return ""
	}
	val, ok := v.Map(mapName, key)
	if same := sameTones[key]; !ok && what == "country" && same != "" {
		val, ok = v.Map(mapName, same)
	}
	if !ok && what == "country" {
		warnCode(warn, WarnNoTones, v.Name, key)
	} else if !ok {
		warn("%s does not know the %s %s; the phone keeps its own", v.Name, what, key)
	}
	return val
}

// noLineBreak is the template function of line-based formats: it refuses
// a value that would end the line early. Validate refuses such values
// first; this is the second check at the place the value is written.
func noLineBreak(s string) (string, error) {
	if strings.ContainsAny(s, "\r\n\x00") {
		return "", fmt.Errorf("a value holds a line break")
	}
	return s, nil
}

// Drivers are the vendors' drivers by vendor id.
type Drivers map[string]Driver

// NewDrivers makes every driver of the catalog. A vendor without a driver
// is an error: its data would be unused.
func NewDrivers(c *Catalog) (Drivers, error) {
	out := Drivers{}
	for _, v := range c.Vendors() {
		make, ok := driverMakers[v.ID]
		if !ok {
			return nil, fmt.Errorf("provisioning: vendor %s has data but no driver", v.ID)
		}
		d, err := make(v)
		if err != nil {
			return nil, err
		}
		out[v.ID] = d
	}
	return out, nil
}

// driverMakers holds each vendor's constructor; a driver file adds itself
// in its init function.
var driverMakers = map[string]func(*Vendor) (Driver, error){}
