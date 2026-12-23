package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Golden is one golden file: what the server answers to one request, for
// each role that sent it.
type Golden struct {
	// ID is the matrix route ("GET /api/users/{id}") or the case
	// ("users/list").
	ID string `json:"id"`
	// Request describes what was sent, for the reader. It is not compared.
	Request RequestInfo `json:"request"`
	// Answers holds one entry per distinct answer, with the roles that got it.
	Answers []GoldenAnswer `json:"answers"`
}

// RequestInfo describes the request of a golden for the reader.
type RequestInfo struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	// Body is the JSON body, or a description of another kind of body.
	Body any `json:"body,omitempty"`
	// Notes say what is special about the request: no CSRF token, no
	// session cookie, sent as one fixed role.
	Notes []string `json:"notes,omitempty"`
}

// GoldenAnswer is an answer and the roles that got it.
type GoldenAnswer struct {
	Roles     []Role              `json:"roles"`
	Status    int                 `json:"status"`
	Failed    string              `json:"failed,omitempty"`
	Redirects []string            `json:"redirects,omitempty"`
	Headers   map[string][]string `json:"headers,omitempty"`
	// VolatileHeaders are headers that only have to be present.
	VolatileHeaders []string `json:"volatileHeaders,omitempty"`
	// Volatile are the marks set by hand for this answer (jsonpath.go).
	Volatile []string `json:"volatile,omitempty"`
	Body     Body     `json:"body"`
}

// Answer is the answer part of a golden entry.
func (g GoldenAnswer) Answer() Answer {
	return Answer{Status: g.Status, Failed: g.Failed, Redirects: g.Redirects, Headers: g.Headers, Body: g.Body}
}

// For returns the answer a role is expected to get.
func (g *Golden) For(role Role) (GoldenAnswer, bool) {
	for _, answer := range g.Answers {
		for _, r := range answer.Roles {
			if r == role {
				return answer, true
			}
		}
	}
	return GoldenAnswer{}, false
}

// LoadGolden reads a golden file. A file that does not exist gives an error
// that matches fs.ErrNotExist.
func LoadGolden(file string) (*Golden, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var g Golden
	if err := decodeStrict(data, &g); err != nil {
		return nil, fmt.Errorf("read golden %s: %w", file, err)
	}
	return &g, nil
}

// encode is the golden as its file holds it. The same golden always gives
// the same bytes.
func (g *Golden) encode() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(g); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeGolden(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return fmt.Errorf("create folder for golden: %w", err)
	}
	if err := os.WriteFile(file, data, 0o644); err != nil {
		return fmt.Errorf("write golden: %w", err)
	}
	return nil
}

// recording is what one run got for one golden: the answer of each role
// that sent the request, with the placeholders in.
type recording struct {
	ID      string
	Request RequestInfo
	Answers map[Role]Answer
	// Volatile and VolatileHeaders are marks set by hand, on a case or in
	// the matrix tables.
	Volatile        []string
	VolatileHeaders []string
}

// build turns a recording into a golden: the marked values are masked,
// and roles with the same answer share an entry.
func (rec *recording) build() (*Golden, error) {
	perRole := map[Role]GoldenAnswer{}
	marks := sortedCopy(rec.Volatile)
	for role, answer := range rec.Answers {
		masked, err := maskVolatile(answer, marks)
		if err != nil {
			return nil, err
		}
		for _, name := range rec.VolatileHeaders {
			if name, ok := strings.CutPrefix(name, "?"); ok {
				masked.Headers = maps.Clone(masked.Headers)
				delete(masked.Headers, strings.ToLower(name))
			}
		}
		perRole[role] = GoldenAnswer{
			Status: masked.Status, Failed: masked.Failed, Redirects: masked.Redirects, Headers: masked.Headers, Body: masked.Body,
			Volatile: marks, VolatileHeaders: sortedCopy(rec.VolatileHeaders),
		}
	}
	return &Golden{ID: rec.ID, Request: rec.Request, Answers: groupByAnswer(perRole)}, nil
}

// groupByAnswer puts roles with the same answer and the same marks into
// one entry. Entries are in the order of their first role.
func groupByAnswer(perRole map[Role]GoldenAnswer) []GoldenAnswer {
	var groups []GoldenAnswer
	index := map[string]int{}
	for _, role := range sortRoles(roleKeys(perRole)) {
		answer := perRole[role]
		answer.Roles = nil
		key, err := json.Marshal(answer)
		if err != nil {
			panic("contract: encode answer: " + err.Error())
		}
		i, seen := index[string(key)]
		if !seen {
			i = len(groups)
			index[string(key)] = i
			groups = append(groups, answer)
		}
		groups[i].Roles = append(groups[i].Roles, role)
	}
	return groups
}

func roleKeys[V any](m map[Role]V) []Role {
	roles := make([]Role, 0, len(m))
	for role := range m {
		roles = append(roles, role)
	}
	return roles
}

func union(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, list := range [][]string{a, b} {
		for _, s := range list {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	sort.Strings(out)
	return out
}

func sortedCopy(list []string) []string {
	return union(list, nil)
}

// goldenFile is the file of a golden below dir: layer is "matrix" or
// "cases", name the file name without ".json".
func goldenFile(dir, layer, group, name string) string {
	return filepath.Join(dir, layer, safeName(group), safeName(name)+".json")
}

// safeName makes a string usable as a file name on every system: letters,
// digits, dot, dash and underscore stay, everything else becomes a dash.
func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	name := strings.Trim(b.String(), ".")
	if name == "" {
		return "_"
	}
	return name
}

func isNotExist(err error) bool {
	return errors.Is(err, fs.ErrNotExist)
}

// goldenAnswerFile is how a GoldenAnswer is written in a golden file: the
// same fields, with a header that has one value written as a string and
// not as a list of one.
type goldenAnswerFile struct {
	Roles           []Role                  `json:"roles"`
	Status          int                     `json:"status"`
	Failed          string                  `json:"failed,omitempty"`
	Redirects       []string                `json:"redirects,omitempty"`
	Headers         map[string]headerValues `json:"headers,omitempty"`
	VolatileHeaders []string                `json:"volatileHeaders,omitempty"`
	Volatile        []string                `json:"volatile,omitempty"`
	Body            Body                    `json:"body"`
}

type headerValues []string

func (h headerValues) MarshalJSON() ([]byte, error) {
	if len(h) == 1 {
		return marshalPlain(h[0])
	}
	return marshalPlain([]string(h))
}

func (h *headerValues) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var one string
		if err := json.Unmarshal(data, &one); err != nil {
			return err
		}
		*h = headerValues{one}
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err != nil {
		return fmt.Errorf("header values: %w", err)
	}
	*h = list
	return nil
}

// MarshalJSON writes the answer as a golden file holds it.
func (g GoldenAnswer) MarshalJSON() ([]byte, error) {
	file := goldenAnswerFile{
		Roles: g.Roles, Status: g.Status, Failed: g.Failed, Redirects: g.Redirects,
		VolatileHeaders: g.VolatileHeaders, Volatile: g.Volatile, Body: g.Body,
	}
	if len(g.Headers) > 0 {
		file.Headers = make(map[string]headerValues, len(g.Headers))
		for name, values := range g.Headers {
			file.Headers[name] = values
		}
	}
	return marshalPlain(file)
}

// UnmarshalJSON reads an answer from a golden file and refuses fields it
// does not know, so a misspelt "volatile" does not go unnoticed.
func (g *GoldenAnswer) UnmarshalJSON(data []byte) error {
	var file goldenAnswerFile
	if err := decodeStrict(data, &file); err != nil {
		return err
	}
	*g = GoldenAnswer{
		Roles: file.Roles, Status: file.Status, Failed: file.Failed, Redirects: file.Redirects,
		VolatileHeaders: file.VolatileHeaders, Volatile: file.Volatile, Body: file.Body,
	}
	if len(file.Headers) > 0 {
		g.Headers = make(map[string][]string, len(file.Headers))
		for name, values := range file.Headers {
			g.Headers[name] = values
		}
	}
	return nil
}

func decodeStrict(data []byte, into any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(into)
}

// marshalPlain encodes a value as JSON without escaping <, > and &, which
// json.Marshal does and which makes placeholders hard to read.
func marshalPlain(value any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(buf.Bytes()), nil
}

// withHandMarks adds the marks set by hand in the code to those a golden
// holds, so a mark added after a golden was recorded counts without
// recording again.
func withHandMarks(want GoldenAnswer, volatile, volatileHeaders []string) GoldenAnswer {
	want.Volatile = union(want.Volatile, volatile)
	if len(volatileHeaders) > 0 {
		headers := append([]string(nil), want.VolatileHeaders...)
		for _, name := range volatileHeaders {
			if !containsFold(headers, name) {
				headers = append(headers, name)
			}
		}
		want.VolatileHeaders = headers
	}
	return want
}

func containsFold(list []string, s string) bool {
	for _, item := range list {
		if strings.EqualFold(item, s) {
			return true
		}
	}
	return false
}
