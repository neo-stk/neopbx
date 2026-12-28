// Package callflows is the call flow designer's server side: a call flow
// is a versioned JSON document of nodes (the components of the designer),
// edges between their ports and variables. The package checks documents,
// keeps drafts and published versions in the store, runs a published
// flow in the call engine as the destination kind "call_flow" and runs a
// draft against the fake Asterisk for the debugger. docs/call-flows.md
// describes it.
package callflows

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
)

// Kind is the destination kind of a call flow and its kind in the number
// space.
const Kind = "call_flow"

// Format and FormatVersion name the document format. A later format gets a
// higher version, and the server converts older documents when it reads
// them.
const (
	Format        = "neopbx.call_flow"
	FormatVersion = 1
)

// Document is a call flow.
type Document struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	// TimeZone is the zone of the flow's date and time conditions and
	// functions; "" is the server's.
	TimeZone string `json:"time_zone"`
	// Language is the language of the flow's prompts for callers whose
	// call has none; "" is the department's.
	Language  string     `json:"language"`
	Variables []Variable `json:"variables"`
	Nodes     []Node     `json:"nodes"`
	Edges     []Edge     `json:"edges"`
	Limits    Limits     `json:"limits"`
	// Fallback takes the call when the flow fails or reaches a limit; nil
	// says so to the caller and ends the call.
	Fallback *calling.Destination `json:"fallback"`
}

// Variable is a variable of the flow, with its type and starting value.
type Variable struct {
	Name string `json:"name"`
	// Type is string, number or boolean.
	Type string `json:"type"`
	// Default is the starting value, as text; "" is the type's zero.
	Default string `json:"default"`
}

// Node is one component on the canvas.
type Node struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Label string `json:"label"`
	// X and Y are the node's place on a former canvas. The editor works out
	// where a node stands and writes them back as they are.
	X int `json:"x"`
	Y int `json:"y"`
	// Offset is how far from its own place a person put the node; nil when
	// it stands there.
	Offset *Offset `json:"offset,omitempty"`
	// Config holds the component's settings; Components describes them.
	Config json.RawMessage `json:"config"`
}

// Offset is a distance on the map, in map units.
type Offset struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Edge connects an output port of a node to another node.
type Edge struct {
	From string `json:"from"`
	Port string `json:"port"`
	To   string `json:"to"`
}

// Limits keep one call in a flow from running for ever.
type Limits struct {
	// MaxSteps is how many components one call may pass through.
	MaxSteps int `json:"max_steps"`
	// MaxSeconds is how long one call may stay in the flow.
	MaxSeconds int `json:"max_seconds"`
	// MaxRequests is how many HTTP requests and lookups one call may make.
	MaxRequests int `json:"max_requests"`
	// MaxMails is how many mails, texts, team chat posts and webhook
	// events one call may send together.
	MaxMails int `json:"max_mails"`
	// MaxCalls is how many calls one call may place.
	MaxCalls int `json:"max_calls"`
}

// The defaults and bounds of the limits.
var (
	DefaultLimits = Limits{MaxSteps: 200, MaxSeconds: 3600, MaxRequests: 10, MaxMails: 3, MaxCalls: 2}
	MaxLimits     = Limits{MaxSteps: 1000, MaxSeconds: 14400, MaxRequests: 50, MaxMails: 10, MaxCalls: 5}
)

// The bounds of a document.
const (
	MaxNodes     = 300
	MaxVariables = 100
	// MaxOffset is how far from its own place a node may stand, in each
	// direction; a flow of 300 nodes takes up less.
	MaxOffset = 100000
	// MaxDocumentBytes is the largest document the server takes.
	MaxDocumentBytes = 512 << 10
	// MaxQuickSteps is how many components a call may pass through one
	// after the other without waiting for the caller, a playback, a timer
	// or a request. More means a loop that would hold the engine.
	MaxQuickSteps = 100
)

// withDefaults fills the limits a document leaves at zero.
func (l Limits) withDefaults() Limits {
	if l.MaxSteps == 0 {
		l.MaxSteps = DefaultLimits.MaxSteps
	}
	if l.MaxSeconds == 0 {
		l.MaxSeconds = DefaultLimits.MaxSeconds
	}
	if l.MaxRequests == 0 {
		l.MaxRequests = DefaultLimits.MaxRequests
	}
	if l.MaxMails == 0 {
		l.MaxMails = DefaultLimits.MaxMails
	}
	if l.MaxCalls == 0 {
		l.MaxCalls = DefaultLimits.MaxCalls
	}
	return l
}

// NewDocument is the document of a new flow: a start that plays the
// welcome prompt and ends the call.
func NewDocument() Document {
	return Document{
		Format: Format, Version: FormatVersion, Variables: []Variable{}, Limits: DefaultLimits,
		Nodes: []Node{
			{ID: "start", Type: TypeStart, Label: "", X: 40, Y: 40, Config: json.RawMessage(`{}`)},
			{ID: "welcome", Type: TypePlay, Label: "", X: 40, Y: 200,
				Config: json.RawMessage(`{"prompts":[{"prompt":"ivr.welcome"}],"interruptible":false}`)},
			{ID: "goodbye", Type: TypeDisconnect, Label: "", X: 40, Y: 360, Config: json.RawMessage(`{"prompts":[{"prompt":"general.goodbye"}]}`)},
		},
		Edges: []Edge{{From: "start", Port: "next", To: "welcome"}, {From: "welcome", Port: "next", To: "goodbye"}},
	}
}

// ErrDocumentInvalid is a document that is no JSON of the format at all;
// a document that reads but has mistakes is saved with its problems.
var ErrDocumentInvalid = &Problem{Status: http.StatusBadRequest, Code: "call_flow_document_invalid"}

// ParseDocument reads a document from JSON. It refuses unknown members,
// so a typo is never silently dropped. The nodes' configs are read by
// Check.
func ParseDocument(raw []byte) (Document, error) {
	var d Document
	if len(raw) > MaxDocumentBytes {
		return d, ErrDocumentTooLarge
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return d, ErrDocumentInvalid
	}
	if dec.More() {
		return d, ErrDocumentInvalid
	}
	for _, n := range d.Nodes {
		if o := n.Offset; o != nil && (o.X < -MaxOffset || o.X > MaxOffset || o.Y < -MaxOffset || o.Y > MaxOffset) {
			return d, ErrDocumentInvalid
		}
	}
	d.normalize()
	return d, nil
}

func (d *Document) normalize() {
	if d.Variables == nil {
		d.Variables = []Variable{}
	}
	if d.Nodes == nil {
		d.Nodes = []Node{}
	}
	if d.Edges == nil {
		d.Edges = []Edge{}
	}
	for i := range d.Nodes {
		if len(d.Nodes[i].Config) == 0 || string(d.Nodes[i].Config) == "null" {
			d.Nodes[i].Config = json.RawMessage(`{}`)
		}
		if o := d.Nodes[i].Offset; o != nil && *o == (Offset{}) {
			d.Nodes[i].Offset = nil
		}
	}
}

// JSON writes the document compactly, with every node's config in its
// canonical form: the members of its component in order, lists that are
// empty as [] and never null.
func (d Document) JSON() []byte {
	d.normalize()
	nodes := make([]Node, len(d.Nodes))
	copy(nodes, d.Nodes)
	for i := range nodes {
		c, ok := ComponentByType(nodes[i].Type)
		if !ok {
			continue
		}
		cfg, err := decodeConfig(c, nodes[i].Config)
		if err != nil {
			continue
		}
		emptyLists(reflect.ValueOf(cfg))
		if raw, err := json.Marshal(cfg); err == nil {
			nodes[i].Config = raw
		}
	}
	d.Nodes = nodes
	b, _ := json.Marshal(d)
	return b
}

// emptyLists turns nil slices into empty ones, in structs, pointers to
// structs and slices of structs.
func emptyLists(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			emptyLists(v.Elem())
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				emptyLists(v.Field(i))
			}
		}
	case reflect.Slice:
		if v.IsNil() && v.CanSet() {
			v.Set(reflect.MakeSlice(v.Type(), 0, 0))
		}
		for i := 0; i < v.Len(); i++ {
			emptyLists(v.Index(i))
		}
	}
}

// Problem is a refusal the routes answer as it is.
type Problem struct {
	Status int
	Code   string
}

func (p *Problem) Error() string { return "callflows: " + p.Code }

// AsProblem returns the Problem in err, if there is one.
func AsProblem(err error) (*Problem, bool) {
	var p *Problem
	ok := errors.As(err, &p)
	return p, ok
}

// The refusals of the package.
var (
	ErrNotFound         = &Problem{http.StatusNotFound, "call_flow_not_found"}
	ErrVersionNotFound  = &Problem{http.StatusNotFound, "call_flow_version_not_found"}
	ErrDocumentTooLarge = &Problem{http.StatusRequestEntityTooLarge, "call_flow_document_too_large"}
	ErrNotPublishable   = &Problem{http.StatusUnprocessableEntity, "call_flow_has_problems"}
	// ErrDraftChanged: someone saved the draft after the person loaded
	// it, so their save or publish would overwrite it (#1019).
	ErrDraftChanged     = &Problem{http.StatusConflict, "call_flow_draft_changed"}
	ErrSecretInvalid    = &Problem{http.StatusBadRequest, "call_flow_secret_invalid"}
	ErrSecretNotFound   = &Problem{http.StatusNotFound, "call_flow_secret_not_found"}
	ErrTooManySecrets   = &Problem{http.StatusBadRequest, "call_flow_too_many_secrets"}
	ErrScriptInvalid    = &Problem{http.StatusBadRequest, "call_flow_test_script_invalid"}
	ErrSettingsInvalid  = &Problem{http.StatusBadRequest, "call_flow_settings_invalid"}
	ErrNotPublished     = &Problem{http.StatusConflict, "call_flow_not_published"}
	ErrTemplateNotFound = &Problem{http.StatusBadRequest, "call_flow_template_not_found"}
	ErrNoteInvalid      = &Problem{http.StatusBadRequest, "call_flow_note_invalid"}
	// ErrTextNotAllowed: adding or changing an SMS step, or publishing a
	// flow with one, needs the permission to send texts in the flow's
	// department besides callflow.edit (P99).
	ErrTextNotAllowed = &Problem{http.StatusForbidden, "call_flow_sms_not_allowed"}
	// ErrRecordingMailNotAllowed: a mail step that sends a recording along
	// needs the permission to listen to the recordings of the flow's
	// department besides callflow.edit (#545).
	ErrRecordingMailNotAllowed = &Problem{http.StatusForbidden, "call_flow_recording_mail_not_allowed"}
	// ErrStateNotAllowed: an extension status step may newly name only an
	// extension whose state the person sees (presence.view, #2629).
	ErrStateNotAllowed = &Problem{http.StatusForbidden, "call_flow_extension_status_not_allowed"}
	// ErrMenuLeftOut: the numbers of a voice menu move to its flow only
	// when the request names what the flow leaves out (P100).
	ErrMenuLeftOut = &Problem{http.StatusConflict, "call_flow_menu_left_out"}
)

// Refusals lists every refusal, so a test can check each has its text.
var Refusals = []*Problem{ErrNotFound, ErrVersionNotFound, ErrDocumentInvalid, ErrDocumentTooLarge, ErrNotPublishable,
	ErrSecretInvalid, ErrSecretNotFound, ErrTooManySecrets, ErrScriptInvalid, ErrSettingsInvalid, ErrNotPublished,
	ErrTemplateNotFound, ErrNoteInvalid, ErrTextNotAllowed, ErrRecordingMailNotAllowed, ErrStateNotAllowed, ErrMenuLeftOut}
