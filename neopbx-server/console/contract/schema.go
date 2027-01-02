package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/neo-stk/neopbx/neopbx-server/openapi"
)

// The schema check holds the answers and the request bodies of the suite
// against openapi.json:
//
//   - the operation of the method and path exists;
//   - the status is one of its responses;
//   - the headers a response marks required are there (Retry-After on 429);
//   - the media type is one of the response's content types, and a
//     response without content has no body;
//   - a JSON body follows the response's schema: the envelope, required
//     members, no members the schema lacks (additionalProperties or
//     unevaluatedProperties false),
//     types, const and enum, times in the API's one form (format
//     date-time is RFC 3339 in UTC with milliseconds and Z) and patterns.
//
// A JSON body a case sends must follow the operation's request schema in
// the same way. The validator knows the keywords openapi.json uses
// (knownKeywords); TestOpenAPIUsesOnlyKeywordsTheCheckKnows fails on any
// other, so a keyword is never ignored without notice.

// Spec is a parsed OpenAPI document.
type Spec struct {
	doc map[string]any
	ops []*SpecOperation
}

// SpecOperation is one operation of a Spec.
type SpecOperation struct {
	Method, Path string
	pattern      *regexp.Regexp
	literals     int
	op           map[string]any
}

// ID is method and path, as a Route names it.
func (o *SpecOperation) ID() string { return o.Method + " " + o.Path }

// LoadSpec parses an OpenAPI document. A nil document is the server's own
// openapi.json.
func LoadSpec(raw []byte) (*Spec, error) {
	if raw == nil {
		raw = openapi.Raw()
	}
	value, err := decodeJSON(raw)
	if err != nil {
		return nil, fmt.Errorf("read openapi.json: %w", err)
	}
	doc, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("openapi.json is not an object")
	}
	s := &Spec{doc: doc}
	paths, _ := doc["paths"].(map[string]any)
	for p, item := range paths {
		methods, _ := item.(map[string]any)
		for method, op := range methods {
			if !specMethods[method] {
				continue
			}
			m, _ := op.(map[string]any)
			o := &SpecOperation{Method: strings.ToUpper(method), Path: p, op: m}
			var re strings.Builder
			re.WriteString("^")
			for i, segment := range strings.Split(strings.Trim(p, "/"), "/") {
				if i > 0 || strings.HasPrefix(p, "/") {
					re.WriteString("/")
				}
				if pathParam.FindString(segment) == segment {
					re.WriteString("[^/]+")
					continue
				}
				re.WriteString(regexp.QuoteMeta(segment))
				o.literals++
			}
			re.WriteString("$")
			o.pattern = regexp.MustCompile(re.String())
			s.ops = append(s.ops, o)
		}
	}
	// The most literal path first: /api/tokens/current before /api/tokens/{id}
	sort.SliceStable(s.ops, func(i, j int) bool {
		if s.ops[i].literals != s.ops[j].literals {
			return s.ops[i].literals > s.ops[j].literals
		}
		return s.ops[i].ID() < s.ops[j].ID()
	})
	return s, nil
}

var (
	serverSpecOnce sync.Once
	serverSpec     *Spec
	serverSpecErr  error
)

// ServerSpec is the server's own openapi.json, parsed once.
func ServerSpec() (*Spec, error) {
	serverSpecOnce.Do(func() { serverSpec, serverSpecErr = LoadSpec(nil) })
	return serverSpec, serverSpecErr
}

// Find is the operation a request goes to, or nil. HEAD is answered by
// the GET operation.
func (s *Spec) Find(method, urlPath string) *SpecOperation {
	if method == http.MethodHead {
		method = http.MethodGet
	}
	for _, o := range s.ops {
		if o.Method == method && o.pattern.MatchString(urlPath) {
			return o
		}
	}
	return nil
}

// resolve follows $ref through the document. Keywords next to a $ref are
// kept: they apply as well, as in OpenAPI 3.1.
func (s *Spec) resolve(node map[string]any) (map[string]any, error) {
	for i := 0; i < 32; i++ {
		ref, ok := node["$ref"].(string)
		if !ok {
			return node, nil
		}
		target, err := s.pointer(ref)
		if err != nil {
			return nil, err
		}
		if len(node) == 1 {
			node = target
			continue
		}
		merged := map[string]any{"allOf": []any{target}}
		for k, v := range node {
			if k != "$ref" {
				merged[k] = v
			}
		}
		return merged, nil
	}
	return nil, fmt.Errorf("$ref chain too long")
}

// pointer looks up a local reference: #/components/schemas/User.
func (s *Spec) pointer(ref string) (map[string]any, error) {
	rest, ok := strings.CutPrefix(ref, "#/")
	if !ok {
		return nil, fmt.Errorf("$ref %q is not a local reference", ref)
	}
	var node any = s.doc
	for _, part := range strings.Split(rest, "/") {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		m, ok := node.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("$ref %q: no %q", ref, part)
		}
		if node, ok = m[part]; !ok {
			return nil, fmt.Errorf("$ref %q: no %q", ref, part)
		}
	}
	m, ok := node.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("$ref %q is not an object", ref)
	}
	return m, nil
}

// AnswerCheck is an answer as the schema check sees it.
type AnswerCheck struct {
	Method string
	// Path is the request's path without the query.
	Path   string
	Status int
	// HasHeader reports whether the answer has a header.
	HasHeader func(name string) bool
	// MediaType is the answer's media type, "" without a body.
	MediaType string
	// Body is the decoded JSON body, when the media type is JSON.
	Body    any
	HasBody bool
	// Golden relaxes the check for a golden's body: a placeholder of the
	// suite stands for a value of the right form (placeholders.go), and
	// the values at the marks are not checked (Marks).
	Golden bool
	Marks  []string
}

// CheckAnswer lists how an answer departs from openapi.json. The first
// return is the operation it was held against, nil when there is none.
func (s *Spec) CheckAnswer(a AnswerCheck) (*SpecOperation, []string) {
	o := s.Find(a.Method, a.Path)
	if o == nil {
		return nil, []string{fmt.Sprintf("openapi.json has no operation for %s %s", a.Method, a.Path)}
	}
	responses, _ := o.op["responses"].(map[string]any)
	code := strconv.Itoa(a.Status)
	raw, ok := responses[code]
	if !ok {
		raw, ok = responses[code[:1]+"XX"]
	}
	if !ok {
		raw, ok = responses["default"]
	}
	if !ok {
		listed := make([]string, 0, len(responses))
		for k := range responses {
			listed = append(listed, k)
		}
		sort.Strings(listed)
		return o, []string{fmt.Sprintf("status %d is not among the responses of %s (%s)", a.Status, o.ID(), strings.Join(listed, ", "))}
	}
	resp, _ := raw.(map[string]any)
	resp, err := s.resolve(resp)
	if err != nil {
		return o, []string{fmt.Sprintf("%s response %d: %v", o.ID(), a.Status, err)}
	}
	var problems []string
	headers, _ := resp["headers"].(map[string]any)
	for _, name := range sortedKeys(headers) {
		h, _ := headers[name].(map[string]any)
		if h, err = s.resolve(h); err == nil && h["required"] == true && a.HasHeader != nil && !a.HasHeader(name) {
			problems = append(problems, fmt.Sprintf("header %s is missing; response %d of %s requires it", name, a.Status, o.ID()))
		}
	}
	if a.Method == http.MethodHead || a.Status == http.StatusNotModified {
		return o, problems
	}
	content, _ := resp["content"].(map[string]any)
	if len(content) == 0 {
		if a.MediaType != "" {
			problems = append(problems, fmt.Sprintf("a body of type %s, but response %d of %s has no content", a.MediaType, a.Status, o.ID()))
		}
		return o, problems
	}
	media, ok := content[a.MediaType].(map[string]any)
	if !ok {
		return o, append(problems, fmt.Sprintf("media type %q is not among the content types of response %d of %s (%s)",
			a.MediaType, a.Status, o.ID(), strings.Join(sortedKeys(content), ", ")))
	}
	schema, _ := media["schema"].(map[string]any)
	if schema == nil || !isJSONType(a.MediaType) {
		return o, problems
	}
	if !a.HasBody {
		return o, append(problems, fmt.Sprintf("no JSON body, but response %d of %s has a schema", a.Status, o.ID()))
	}
	v := validator{spec: s, golden: a.Golden}
	if a.Golden {
		set, err := newVolatileSet(a.Marks)
		if err != nil {
			return o, append(problems, err.Error())
		}
		v.marks = set
	}
	v.check(schema, a.Body, path{}, v.marks.at())
	for _, p := range v.problems {
		problems = append(problems, fmt.Sprintf("response %d of %s: %s", a.Status, o.ID(), p))
	}
	return o, problems
}

// CheckRequestBody lists how a JSON body sent to a path departs from the
// operation's request schema.
func (s *Spec) CheckRequestBody(method, urlPath string, body any) []string {
	o := s.Find(method, urlPath)
	if o == nil {
		return []string{fmt.Sprintf("openapi.json has no operation for %s %s", method, urlPath)}
	}
	rb, _ := o.op["requestBody"].(map[string]any)
	if rb == nil {
		return []string{fmt.Sprintf("%s takes no request body in openapi.json", o.ID())}
	}
	rb, err := s.resolve(rb)
	if err != nil {
		return []string{err.Error()}
	}
	content, _ := rb["content"].(map[string]any)
	media, _ := content["application/json"].(map[string]any)
	if media == nil {
		return []string{fmt.Sprintf("%s takes no JSON body in openapi.json (%s)", o.ID(), strings.Join(sortedKeys(content), ", "))}
	}
	schema, _ := media["schema"].(map[string]any)
	if schema == nil {
		return nil
	}
	v := validator{spec: s}
	v.check(schema, body, path{}, nil)
	out := make([]string, len(v.problems))
	for i, p := range v.problems {
		out[i] = fmt.Sprintf("request body of %s: %s", o.ID(), p)
	}
	return out
}

// knownKeywords are the schema keywords the validator acts on, and the
// annotations it may skip.
var knownKeywords = map[string]bool{
	"$ref": true, "type": true, "const": true, "enum": true, "properties": true, "required": true,
	"additionalProperties": true, "unevaluatedProperties": true, "items": true, "allOf": true, "anyOf": true, "oneOf": true,
	"format": true, "pattern": true, "minimum": true, "maximum": true, "minLength": true,
	"maxLength": true, "minItems": true, "maxItems": true,
	// Annotations
	"description": true, "title": true, "example": true, "examples": true, "default": true,
	"deprecated": true, "readOnly": true, "writeOnly": true, "contentMediaType": true,
}

type validator struct {
	spec     *Spec
	golden   bool
	marks    *volatileSet
	problems []string
}

func (v *validator) fail(p path, format string, args ...any) {
	v.problems = append(v.problems, p.String()+": "+fmt.Sprintf(format, args...))
}

// check validates value against schema and reports whether it passed.
func (v *validator) check(schema map[string]any, value any, p path, at volatileAt) bool {
	ok, _ := v.checkEval(schema, value, p, at)
	return ok
}

// checkEval is check that also answers the members of an object value the
// schema evaluated: those its properties, additionalProperties and
// unevaluatedProperties cover, and those of the subschemas of allOf,
// anyOf and oneOf that passed. unevaluatedProperties sees them, so a
// schema that adds members to another through allOf can still close the
// object (the list rule, Page).
func (v *validator) checkEval(schema map[string]any, value any, p path, at volatileAt) (bool, map[string]bool) {
	evaluated := map[string]bool{}
	if at.isValue() {
		return true, evaluated
	}
	before := len(v.problems)
	schema, err := v.spec.resolve(schema)
	if err != nil {
		v.fail(p, "%v", err)
		return false, evaluated
	}
	placeholder := false
	if s, ok := value.(string); ok && v.golden && isPlaceholder(s) {
		placeholder = true
	}
	if t, ok := schema["type"]; ok && !typeFits(t, value) {
		v.fail(p, "%s %s, the schema says %s", jsonType(value), show(value), show(t))
		return false, evaluated
	}
	if c, ok := schema["const"]; ok && !placeholder && !equalJSON(c, value) {
		v.fail(p, "%s, the schema says it is %s", show(value), show(c))
	}
	if e, ok := schema["enum"].([]any); ok && !placeholder {
		found := false
		for _, option := range e {
			found = found || equalJSON(option, value)
		}
		if !found {
			v.fail(p, "%s is not one of %s", show(value), show(e))
		}
	}
	if s, ok := value.(string); ok && !placeholder {
		v.checkString(schema, s, p)
	}
	if s, ok := value.(string); ok && placeholder && schema["format"] == "date-time" && s != timePlaceholder && s != volatilePlaceholder {
		v.fail(p, "%s stands where the schema has a date-time", show(s))
	}
	if n, ok := value.(json.Number); ok {
		v.checkNumber(schema, n, p)
	}
	object, isObject := value.(map[string]any)
	switch val := value.(type) {
	case map[string]any:
		v.checkObject(schema, val, p, at, evaluated)
	case []any:
		v.checkArray(schema, val, p, at)
	}
	for _, key := range []string{"allOf", "anyOf", "oneOf"} {
		list, ok := schema[key].([]any)
		if !ok {
			continue
		}
		passed := 0
		var firstProblems []string
		for _, alt := range list {
			sub := validator{spec: v.spec, golden: v.golden, marks: v.marks}
			m, _ := alt.(map[string]any)
			subOK, subEval := sub.checkEval(m, value, p, at)
			if subOK {
				passed++
				for k := range subEval {
					evaluated[k] = true
				}
			} else if firstProblems == nil {
				firstProblems = sub.problems
			}
			if key == "allOf" {
				v.problems = append(v.problems, sub.problems...)
			}
		}
		switch {
		case key == "anyOf" && passed == 0:
			v.fail(p, "follows none of anyOf; against the first: %s", strings.Join(firstProblems, "; "))
		case key == "oneOf" && passed == 0:
			v.fail(p, "follows none of oneOf; against the first: %s", strings.Join(firstProblems, "; "))
		case key == "oneOf" && passed > 1:
			v.fail(p, "follows %d alternatives of oneOf, it must follow one", passed)
		}
	}
	if u, ok := schema["unevaluatedProperties"]; ok && isObject {
		for _, key := range sortedKeys(object) {
			if evaluated[key] {
				continue
			}
			here := p.with(step{kind: stepKey, key: key})
			switch u := u.(type) {
			case bool:
				if !u {
					v.fail(here, "the schema has no member %q (unevaluatedProperties is false)", key)
				}
			case map[string]any:
				v.check(u, object[key], here, at.key(key))
			}
			evaluated[key] = true
		}
	}
	return len(v.problems) == before, evaluated
}

func (v *validator) checkString(schema map[string]any, s string, p path) {
	if schema["format"] == "date-time" && !apiTime.MatchString(s) {
		v.fail(p, "%q is not an API time (RFC 3339 in UTC with milliseconds and Z)", s)
	}
	if pattern, ok := schema["pattern"].(string); ok {
		re, err := regexp.Compile(pattern)
		switch {
		case err != nil:
			v.fail(p, "the schema's pattern %q does not compile: %v", pattern, err)
		case !re.MatchString(s):
			v.fail(p, "%q does not match the pattern %q", s, pattern)
		}
	}
	n := utf8.RuneCountInString(s)
	if min, ok := intKeyword(schema, "minLength"); ok && n < min {
		v.fail(p, "%d characters, the schema asks for at least %d", n, min)
	}
	if max, ok := intKeyword(schema, "maxLength"); ok && n > max {
		v.fail(p, "%d characters, the schema allows at most %d", n, max)
	}
}

func (v *validator) checkNumber(schema map[string]any, n json.Number, p path) {
	value, ok := new(big.Rat).SetString(string(n))
	if !ok {
		return
	}
	if m, ok := schema["minimum"].(json.Number); ok {
		if limit, ok := new(big.Rat).SetString(string(m)); ok && value.Cmp(limit) < 0 {
			v.fail(p, "%s is below the minimum %s", n, m)
		}
	}
	if m, ok := schema["maximum"].(json.Number); ok {
		if limit, ok := new(big.Rat).SetString(string(m)); ok && value.Cmp(limit) > 0 {
			v.fail(p, "%s is above the maximum %s", n, m)
		}
	}
}

func (v *validator) checkObject(schema map[string]any, object map[string]any, p path, at volatileAt, evaluated map[string]bool) {
	props, _ := schema["properties"].(map[string]any)
	required, _ := schema["required"].([]any)
	for _, r := range required {
		name, _ := r.(string)
		if _, ok := object[name]; !ok && !at.key(name).isOptional() {
			v.fail(p, "the required member %q is missing", name)
		}
	}
	extra, hasExtra := schema["additionalProperties"]
	for _, key := range sortedKeys(object) {
		here := p.with(step{kind: stepKey, key: key})
		if ps, ok := props[key].(map[string]any); ok {
			v.check(ps, object[key], here, at.key(key))
			evaluated[key] = true
			continue
		}
		if hasExtra {
			evaluated[key] = true
		}
		switch e := extra.(type) {
		case bool:
			if !e {
				v.fail(here, "the schema has no member %q (additionalProperties is false)", key)
			}
		case map[string]any:
			v.check(e, object[key], here, at.key(key))
		}
	}
}

func (v *validator) checkArray(schema map[string]any, array []any, p path, at volatileAt) {
	if items, ok := schema["items"].(map[string]any); ok {
		for i, element := range array {
			v.check(items, element, p.with(step{kind: stepIndex, index: i}), at.element(i))
		}
	}
	if at.isLength() {
		return
	}
	if min, ok := intKeyword(schema, "minItems"); ok && len(array) < min {
		v.fail(p, "%d elements, the schema asks for at least %d", len(array), min)
	}
	if max, ok := intKeyword(schema, "maxItems"); ok && len(array) > max {
		v.fail(p, "%d elements, the schema allows at most %d", len(array), max)
	}
}

func intKeyword(schema map[string]any, key string) (int, bool) {
	n, ok := schema[key].(json.Number)
	if !ok {
		return 0, false
	}
	i, err := strconv.Atoi(string(n))
	return i, err == nil
}

// typeFits reports whether value has the type a schema's type keyword
// names (one name or a list).
func typeFits(t any, value any) bool {
	switch t := t.(type) {
	case string:
		return typeIs(t, value)
	case []any:
		for _, name := range t {
			if s, ok := name.(string); ok && typeIs(s, value) {
				return true
			}
		}
		return false
	}
	return true
}

func typeIs(name string, value any) bool {
	switch name {
	case "object", "array", "string", "null":
		return jsonType(value) == name
	case "boolean":
		return jsonType(value) == "bool"
	case "number":
		return jsonType(value) == "number"
	case "integer":
		n, ok := value.(json.Number)
		if !ok {
			return false
		}
		r, ok := new(big.Rat).SetString(string(n))
		return ok && r.IsInt()
	}
	return false
}

// equalJSON compares two decoded JSON values by value.
func equalJSON(a, b any) bool {
	return bytes.Equal(encodeJSON(normalNumbers(a)), encodeJSON(normalNumbers(b)))
}

func normalNumbers(value any) any {
	switch v := value.(type) {
	case json.Number:
		if r, ok := new(big.Rat).SetString(string(v)); ok {
			return json.Number(r.RatString())
		}
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, child := range v {
			out[k] = normalNumbers(child)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, child := range v {
			out[i] = normalNumbers(child)
		}
		return out
	}
	return value
}

// SchemaKeywordProblems lists every keyword of a schema in the document
// that the validator does not know, by where it is.
func (s *Spec) SchemaKeywordProblems() []string {
	var problems []string
	var walkSchema func(where string, node any)
	walkSchema = func(where string, node any) {
		m, ok := node.(map[string]any)
		if !ok {
			return
		}
		for _, key := range sortedKeys(m) {
			if !knownKeywords[key] && !strings.HasPrefix(key, "x-") {
				problems = append(problems, fmt.Sprintf("%s: keyword %q", where, key))
			}
		}
		if props, ok := m["properties"].(map[string]any); ok {
			for _, name := range sortedKeys(props) {
				walkSchema(where+".properties."+name, props[name])
			}
		}
		for _, key := range []string{"items", "additionalProperties", "unevaluatedProperties"} {
			walkSchema(where+"."+key, m[key])
		}
		for _, key := range []string{"allOf", "anyOf", "oneOf"} {
			list, _ := m[key].([]any)
			for i, alt := range list {
				walkSchema(fmt.Sprintf("%s.%s[%d]", where, key, i), alt)
			}
		}
	}
	// Every schema object: under components.schemas, and every "schema"
	// member anywhere else
	var walk func(where string, node any)
	walk = func(where string, node any) {
		switch v := node.(type) {
		case map[string]any:
			for _, key := range sortedKeys(v) {
				switch {
				case key == "schema":
					walkSchema(where+".schema", v[key])
				case key == "example" || key == "examples":
				default:
					walk(where+"."+key, v[key])
				}
			}
		case []any:
			for i, child := range v {
				walk(fmt.Sprintf("%s[%d]", where, i), child)
			}
		}
	}
	walk("paths", s.doc["paths"])
	components, _ := s.doc["components"].(map[string]any)
	schemas, _ := components["schemas"].(map[string]any)
	for _, name := range sortedKeys(schemas) {
		walkSchema("components.schemas."+name, schemas[name])
	}
	responses, _ := components["responses"].(map[string]any)
	walk("components.responses", responses)
	return problems
}
