package providers

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

//go:embed templates/*/*.json
var templates embed.FS

var readSchema = sync.OnceValues(func() (*schemaRule, error) {
	var schema schemaRule
	decoder := json.NewDecoder(bytes.NewReader(schemaJSON))
	decoder.DisallowUnknownFields()

	// The dialect and title are standard metadata, separate from the rules.
	var document struct {
		Dialect string `json:"$schema"`
		Title   string `json:"title"`
		schemaRule
	}
	if err := decoder.Decode(&document); err != nil {
		return nil, err
	}
	schema = document.schemaRule
	return &schema, schema.prepare()
})

// readValue keeps JSON numbers intact and refuses duplicate property names.
func readValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		object := map[string]any{}
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			name := key.(string)
			if _, exists := object[name]; exists {
				return nil, fmt.Errorf("duplicate field %q", name)
			}
			value, err := readValue(decoder)
			if err != nil {
				return nil, err
			}
			object[name] = value
		}
		_, err := decoder.Token()
		return object, err
	case json.Delim('['):
		items := []any{}
		for decoder.More() {
			value, err := readValue(decoder)
			if err != nil {
				return nil, err
			}
			items = append(items, value)
		}
		_, err := decoder.Token()
		return items, err
	default:
		return token, nil
	}
}

// Decode reads one template and checks its schema, references and settings.
func Decode(data []byte) (Template, error) {
	schema, err := readSchema()
	if err != nil {
		return Template{}, fmt.Errorf("provider template schema: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	value, err := readValue(decoder)
	if err != nil {
		return Template{}, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return Template{}, errors.New("expected exactly one provider template")
	}
	if err := schema.check(schema.Definitions, value, "template"); err != nil {
		return Template{}, err
	}
	var t Template
	if err := json.Unmarshal(data, &t); err != nil {
		return Template{}, err
	}
	if err := t.check(value.(map[string]any)); err != nil {
		return Template{}, err
	}
	return t, nil
}

// Validate checks a template built or changed by a caller.
func (t Template) Validate() error {
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	_, err = Decode(data)
	return err
}

type catalog struct {
	byID      map[string]string
	byCountry map[string][]string
	// blocks are the variants that register a whole block of numbers (RFC
	// 6140), as "<id>/<variant>", and "<id>/" where it is the first one.
	blocks map[string]bool
}

var readCatalog = sync.OnceValues(func() (catalog, error) { return loadCatalog(templates) })

func loadCatalog(files fs.FS) (catalog, error) {
	c := catalog{byID: map[string]string{}, byCountry: map[string][]string{}, blocks: map[string]bool{}}
	names := newNameIndex()
	paths, err := fs.Glob(files, "templates/*/*.json")
	if err != nil {
		return catalog{}, err
	}
	if len(paths) == 0 {
		return catalog{}, errors.New("no embedded provider templates")
	}
	for _, name := range paths {
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return catalog{}, err
		}
		t, err := Decode(data)
		if err != nil {
			return catalog{}, fmt.Errorf("%s: %w", name, err)
		}
		if other, ok := c.byID[t.ID]; ok {
			return catalog{}, fmt.Errorf("%s: provider id already used in %s", name, other)
		}
		if name != path.Join("templates", strings.ToLower(t.Country), t.ID+".json") {
			return catalog{}, fmt.Errorf("%s: path must match the country and id", name)
		}
		if err := names.add(t, name); err != nil {
			return catalog{}, fmt.Errorf("%s: %w", name, err)
		}
		c.byID[t.ID] = name
		for i, v := range t.Variants {
			if v.Registration != nil && v.Registration.Method == "rfc6140" {
				c.blocks[t.ID+"/"+v.ID] = true
				if i == 0 {
					c.blocks[t.ID+"/"] = true
				}
			}
		}
		c.byCountry[t.Country] = append(c.byCountry[t.Country], name)
	}
	return c, nil
}

// List returns the templates for a country in ID order. Country is
// case-insensitive. An empty country lists all templates in path order.
func List(country string) ([]Template, error) {
	c, err := readCatalog()
	if err != nil {
		return nil, err
	}
	names := c.byCountry[strings.ToUpper(country)]
	if country == "" {
		names, err = fs.Glob(templates, "templates/*/*.json")
		if err != nil {
			return nil, err
		}
	}
	result := make([]Template, 0, len(names))
	for _, name := range names {
		t, err := readTemplate(name)
		if err != nil {
			return nil, err
		}
		result = append(result, t)
	}
	return result, nil
}

// extraTemplates are templates a test added (AddForTest), by id.
var extraTemplates sync.Map

// AddForTest makes t a template Get finds until the test ends, for tests of
// code that needs a provider the catalogue does not have, such as one with
// no way to hide a number. List does not show it.
func AddForTest(tb interface{ Cleanup(func()) }, t Template) {
	extraTemplates.Store(t.ID, t)
	tb.Cleanup(func() { extraTemplates.Delete(t.ID) })
}

// RegistersBlock reports whether a variant ("" for the first) of a template
// of the catalogue registers a whole block of numbers at once (RFC 6140).
func RegistersBlock(id, variant string) bool {
	c, err := readCatalog()
	return err == nil && c.blocks[id+"/"+variant]
}

// Get returns the product with the given ID, or an error wrapping fs.ErrNotExist.
func Get(id string) (Template, error) {
	if t, ok := extraTemplates.Load(id); ok {
		return t.(Template), nil
	}
	c, err := readCatalog()
	if err != nil {
		return Template{}, err
	}
	name, ok := c.byID[id]
	if !ok {
		return Template{}, fmt.Errorf("provider %q: %w", id, fs.ErrNotExist)
	}
	return readTemplate(name)
}

func readTemplate(name string) (Template, error) {
	data, err := templates.ReadFile(name)
	if err != nil {
		return Template{}, err
	}
	var t Template
	// The immutable catalog files have already been validated.
	err = json.Unmarshal(data, &t)
	return t, err
}

// nameIndex keeps what a person searches the catalogue by unambiguous:
// no two templates of a country are the same provider and product, and an
// alias names one provider of its country and is no other provider's
// name.
type nameIndex struct {
	products  map[string]string // country, provider and product: path
	providers map[string]string // country and provider name: provider
	aliases   map[string]string // country and alias: provider
}

func newNameIndex() nameIndex {
	return nameIndex{products: map[string]string{}, providers: map[string]string{}, aliases: map[string]string{}}
}

// foldName is a name as the console's search compares it: lower case,
// without accents and with single spaces.
func foldName(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func (x nameIndex) add(t Template, name string) error {
	country := t.Country + "|"
	provider := foldName(t.Provider)
	product := country + provider + "|" + foldName(t.Product)
	if other, ok := x.products[product]; ok {
		return fmt.Errorf("provider %q and product %q already in %s", t.Provider, t.Product, other)
	}
	x.products[product] = name
	if owner, ok := x.aliases[country+provider]; ok && owner != provider {
		return fmt.Errorf("provider name %q is an alias of %s", t.Provider, owner)
	}
	x.providers[country+provider] = provider
	for _, alias := range t.Aliases {
		a := foldName(alias)
		if a == provider {
			return fmt.Errorf("alias %q repeats the provider name", alias)
		}
		if owner, ok := x.aliases[country+a]; ok && owner != provider {
			return fmt.Errorf("alias %q already names %s", alias, owner)
		}
		if owner, ok := x.providers[country+a]; ok && owner != provider {
			return fmt.Errorf("alias %q is the name of %s", alias, owner)
		}
		x.aliases[country+a] = provider
	}
	return nil
}
