package callflows

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows/expr"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
)

// Finding is a problem the check found in a document. An error keeps the
// flow from being published; a warning does not.
type Finding struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	// NodeID is the node the finding is about; "" for the whole document.
	NodeID string `json:"node_id"`
	// Field is the setting it is about: "url", "prompts.0.vars.value",
	// "branches.1.when"; "" for the node.
	Field string `json:"field"`
	// Params are the values its sentence names: the port, the variable,
	// the position in an expression.
	Params map[string]string `json:"params"`
}

// The severities.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// The codes of findings. The console has a sentence for each
// (server.callflows.problem.<code>), which the API sends (api_errors is not
// used: findings are no refusals).
const (
	FindFormat          = "format_unsupported"
	FindNoStart         = "no_start"
	FindManyStarts      = "many_starts"
	FindTooManyNodes    = "too_many_nodes"
	FindNodeID          = "node_id_invalid"
	FindNodeIDTaken     = "node_id_duplicate"
	FindType            = "type_unknown"
	FindConfig          = "config_invalid"
	FindRequired        = "field_required"
	FindRange           = "field_out_of_range"
	FindChoice          = "field_choice_invalid"
	FindVariable        = "variable_invalid"
	FindVariableTaken   = "variable_duplicate"
	FindVariableUnknown = "variable_unknown"
	FindVariableType    = "variable_type_mismatch"
	FindTooManyVars     = "too_many_variables"
	FindEdgeFrom        = "edge_from_unknown"
	FindEdgeTo          = "edge_to_unknown"
	FindEdgePort        = "edge_port_unknown"
	FindEdgeTwice       = "edge_port_duplicate"
	FindPortOpen        = "port_unconnected"
	FindUnreachable     = "unreachable"
	FindLoop            = "loop_without_exit"
	FindQuickLoop       = "loop_without_wait"
	FindLimits          = "limits_invalid"
	FindTimeZone        = "time_zone_invalid"
	FindLanguage        = "language_invalid"
	FindLanguageSounds  = "language_no_sounds"
	FindSelfTransfer    = "transfer_to_itself"
	FindFlowRound       = "transfer_round"
	FindPrompt          = "prompt_unknown"
	FindPromptVar       = "prompt_placeholder_invalid"
	FindItem            = "prompt_item_invalid"
	FindDestination     = "destination_invalid"
	FindSchedule        = "schedule_invalid"
	FindExtension       = "extension_invalid"
	FindProvider        = "provider_unknown"
	FindSecret          = "secret_missing"
	FindKey             = "key_invalid"
	FindBranch          = "branch_invalid"
	FindTime            = "time_invalid"
	FindDate            = "date_invalid"
	FindNumber          = "number_invalid"
	FindHeader          = "header_invalid"
	FindPath            = "path_invalid"
	FindNoSpeech        = "speech_not_available"
	FindNoTTS           = "text_to_speech_not_available"
	FindDigits          = "digits_range_invalid"
	FindMethodBody      = "body_not_allowed"
	FindQueue           = "queue_invalid"
	FindMusic           = "music_class_invalid"
	// FindDiscordAnswers: a call rings in a Discord channel nobody may answer
	// it in, so it goes on as not reachable.
	FindDiscordAnswers = "discord_answers"
	// FindDiscordWrites: the same, as the bot may not write the message there.
	FindDiscordWrites = "discord_writes"
	FindEventName     = "event_name_invalid"
	FindFlow          = "flow_invalid"
	FindTag           = "tag_invalid"
	// FindRecordWithoutYes: a step that records the call is reached when
	// the caller says nothing or presses a wrong key, so silence counts as
	// agreement (P100).
	FindRecordWithoutYes = "record_without_yes"
	FindConsentQuestion  = "consent_question"
	// FindMailRecording: a mail sends a recording, but its variable is of
	// no record step. FindMailRecipient: the mail with a recording goes to
	// an address that is not typed out (#545).
	FindMailRecording = "mail_recording_invalid"
	FindMailRecipient = "mail_recording_recipient"
	// FindReachInternal: nobody chose what the step may reach, and as the
	// number comes from the caller it reaches internal numbers only.
	// FindReachOpen: the same with a number from elsewhere, which may go
	// outside.
	FindReachInternal = "number_reach_internal"
	FindReachOpen     = "number_reach_open"
)

// FindingCodes lists every code, so a test can check each has its
// sentence. The expression language's codes come on top (expr.Codes).
var FindingCodes = []string{FindFormat, FindNoStart, FindManyStarts, FindTooManyNodes, FindNodeID, FindNodeIDTaken,
	FindType, FindConfig, FindRequired, FindRange, FindChoice, FindVariable, FindVariableTaken, FindVariableUnknown,
	FindVariableType, FindTooManyVars, FindEdgeFrom, FindEdgeTo, FindEdgePort, FindEdgeTwice, FindPortOpen,
	FindUnreachable, FindLoop, FindQuickLoop, FindLimits, FindTimeZone, FindLanguage, FindLanguageSounds, FindSelfTransfer, FindFlowRound, FindPrompt, FindPromptVar, FindItem,
	FindDestination, FindSchedule, FindExtension, FindProvider, FindSecret, FindKey, FindBranch, FindTime, FindDate,
	FindNumber, FindHeader, FindPath, FindNoSpeech, FindNoTTS, FindDigits, FindMethodBody, FindQueue, FindMusic, FindDiscordAnswers, FindDiscordWrites, FindEventName, FindFlow, FindTag, FindRecordWithoutYes, FindConsentQuestion,
	FindMailRecording, FindMailRecipient, FindReachInternal, FindReachOpen}

// Env is what the check asks the server: whether the prompts,
// destinations, schedules, extensions and secrets a document names
// exist. A nil function takes every value.
type Env struct {
	// Prompt returns the placeholders of a prompt of the catalogue and
	// their types (number, digits, phone, key, date, time, duration,
	// prompt, media); ok is false for a prompt the catalogue lacks.
	Prompt func(key string) (vars map[string]string, ok bool)
	// Announcement reports whether an announcement of the admins' own
	// (its key, package announcements) exists and is in the flow's reach.
	Announcement func(key string) bool
	// Destination checks a destination for the flow's department.
	Destination func(d calling.Destination) error
	// Schedule reports whether office hours with this id exist for the
	// flow.
	Schedule func(id string) bool
	// Extension reports whether an extension with this id exists for the
	// flow.
	Extension func(id string) bool
	// Music reports whether a music class with this name exists.
	Music func(name string) bool
	// DiscordRings says why a call cannot ring in a Discord channel,
	// FindDiscordAnswers or FindDiscordWrites; "" when it can or nobody knows.
	DiscordRings func(channelID string) string
	// Queue reports whether a queue with this id exists and is in the
	// flow's reach.
	Queue func(id string) bool
	// Flow reports whether another flow with this id exists and is in the
	// flow's reach; the flow itself is not another.
	Flow func(id string) bool
	// Others are the published versions of the other flows that may run this
	// one or be run by it, by id; it is asked only when the check needs to
	// know where a variable's value comes from. Nil or an error takes what
	// another flow gives back as the caller's.
	Others func() (map[string]*Program, error)
	// Self is the flow's own id: a transfer or a fallback to it starts the
	// flow again from the top, which is warned about (#1013).
	Self string
	// SendsTo lists where a destination sends a call on: the transfers
	// and the fallback of a call flow's published version (Targets), a
	// ring group's no-answer destination, a menu's keys (calling.Onward).
	// A transfer or fallback whose way on leads back to this flow is
	// warned about (#1057, #1267); nil checks nothing beyond the flow.
	SendsTo func(d calling.Destination) []calling.Destination
	// Language reports whether the server has prompts in a language (a
	// sound pack, or English, which every server has); nil takes every
	// language.
	Language func(code string) bool
	// Providers are the lookup providers the server has.
	Providers []string
	// Secrets are the names of the flow's secrets.
	Secrets []string
	// TextToSpeech and SpeechToText say whether the server has an engine
	// for them; without one the components warn.
	TextToSpeech, SpeechToText bool
}

// Builtins are the variables every flow can read, with their types.
var Builtins = map[string]expr.Type{
	"caller.number":   expr.String,
	"caller.name":     expr.String,
	"caller.original": expr.String,
	"call.id":         expr.String,
	"call.did":        expr.String,
	"call.language":   expr.String,
	"flow.id":         expr.String,
	"flow.version":    expr.Number,
	"call.seconds":    expr.Number,
}

// BuiltinNames lists the built-in variables in a fixed order.
var BuiltinNames = []string{"caller.number", "caller.name", "caller.original", "call.id", "call.did", "call.language", "call.seconds", "flow.id",
	"flow.version"}

var (
	reNodeID   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)
	reVariable = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	rePrompt   = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)+$`)
	reLanguage = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)
	// reEventName is the name of a flow's webhook event: order_checked.
	reEventName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	reClock     = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$|^24:00$`)
	reE164      = regexp.MustCompile(`^\+[1-9][0-9]{4,14}$`)
	reHeader    = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]{1,64}$")
	rePath      = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+){0,15}$`)
	// reMusicClass is the name of a music class
	reMusicClass = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)
	reBranch     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,29}$`)
)

// reservedPorts are port names a branch may not take.
var reservedPorts = []string{"else", "next"}

// headers a flow may not set: the client sets them, or they would break
// the request.
var forbiddenHeaders = []string{"host", "content-length", "transfer-encoding", "connection", "upgrade", "te", "trailer",
	"proxy-authorization", "proxy-connection", "keep-alive", "expect"}

// Program is a document that was checked: its nodes with their decoded
// settings, the edges by port, the variables and every expression parsed
// once. The engine runs it.
type Program struct {
	Doc      Document
	Start    string
	Nodes    map[string]*CompiledNode
	Vars     map[string]expr.Type
	Defaults map[string]expr.Value
	Location *time.Location
	Limits   Limits

	exprs map[string]*expr.Expr
	tpls  map[string]*expr.Template
}

// CompiledNode is a node with its decoded config and its edges.
type CompiledNode struct {
	Node
	Component *Component
	Config    any
	// Next maps each output port to the node it leads to.
	Next            map[string]string
	invalidQuestion bool
}

// Expr returns a parsed expression of the program.
func (p *Program) Expr(src string) (*expr.Expr, error) {
	if e, ok := p.exprs[src]; ok {
		return e, nil
	}
	return expr.Parse(src)
}

// Template returns a parsed template of the program.
func (p *Program) Template(src string, secrets bool) (*expr.Template, error) {
	if t, ok := p.tpls[tplKey(src, secrets)]; ok {
		return t, nil
	}
	return expr.ParseTemplate(src, secrets)
}

func tplKey(src string, secrets bool) string {
	if secrets {
		return "s:" + src
	}
	return "p:" + src
}

// HasErrors reports whether any finding is an error.
func HasErrors(fs []Finding) bool {
	for _, f := range fs {
		if f.Severity == SeverityError {
			return true
		}
	}
	return false
}

type checker struct {
	doc  Document
	env  Env
	out  []Finding
	prog *Program
	node *CompiledNode
}

func (c *checker) add(sev, code, field string, params map[string]string) {
	id := ""
	if c.node != nil {
		id = c.node.ID
	}
	if params == nil {
		params = map[string]string{}
	}
	c.out = append(c.out, Finding{Severity: sev, Code: code, NodeID: id, Field: field, Params: params})
}

func (c *checker) err(code, field string, params map[string]string) {
	c.add(SeverityError, code, field, params)
}

// Check checks a document and compiles it. It always returns a program,
// which can only run when no finding is an error.
func Check(doc Document, env Env) (*Program, []Finding) {
	doc.normalize()
	c := &checker{doc: doc, env: env, prog: &Program{Doc: doc, Nodes: map[string]*CompiledNode{}, Vars: map[string]expr.Type{},
		Defaults: map[string]expr.Value{}, Location: time.Local, exprs: map[string]*expr.Expr{}, tpls: map[string]*expr.Template{}}}
	c.document()
	c.variables()
	c.nodes()
	c.edges()
	c.configs()
	c.graph()
	c.recordWithoutYes()
	c.numberReach()
	if c.out == nil {
		c.out = []Finding{}
	}
	return c.prog, c.out
}

func (c *checker) document() {
	d := c.doc
	if d.Format != Format || d.Version != FormatVersion {
		c.err(FindFormat, "format", map[string]string{"version": strconv.Itoa(d.Version)})
	}
	if d.TimeZone != "" {
		loc, err := time.LoadLocation(d.TimeZone)
		if err != nil || d.TimeZone == "Local" {
			c.err(FindTimeZone, "time_zone", map[string]string{"value": clip(d.TimeZone)})
		} else {
			c.prog.Location = loc
		}
	}
	if d.Language != "" && !reLanguage.MatchString(d.Language) {
		c.err(FindLanguage, "language", map[string]string{"value": clip(d.Language)})
	}
	l := d.Limits.withDefaults()
	for _, x := range []struct {
		name     string
		val, max int
	}{{"max_steps", l.MaxSteps, MaxLimits.MaxSteps}, {"max_seconds", l.MaxSeconds, MaxLimits.MaxSeconds},
		{"max_requests", l.MaxRequests, MaxLimits.MaxRequests}, {"max_mails", l.MaxMails, MaxLimits.MaxMails},
		{"max_calls", l.MaxCalls, MaxLimits.MaxCalls}} {
		if x.val < 0 || x.val > x.max {
			c.err(FindLimits, "limits."+x.name, map[string]string{"max": strconv.Itoa(x.max)})
		}
	}
	c.prog.Limits = l
	if d.Fallback != nil && c.env.Destination != nil {
		if err := c.env.Destination(*d.Fallback); err != nil {
			c.err(FindDestination, "fallback", nil)
		}
	}
	if d.Fallback != nil && c.toSelf(d.Fallback) {
		c.add(SeverityWarning, FindSelfTransfer, "fallback", nil)
	} else if d.Fallback != nil && c.comesBack(d.Fallback) {
		c.add(SeverityWarning, FindFlowRound, "fallback", nil)
	}
}

func (c *checker) variables() {
	if len(c.doc.Variables) > MaxVariables {
		c.err(FindTooManyVars, "variables", map[string]string{"max": strconv.Itoa(MaxVariables)})
	}
	for i, v := range c.doc.Variables {
		field := fmt.Sprintf("variables.%d", i)
		if !reVariable.MatchString(v.Name) || slices.Contains([]string{"true", "false", "and", "or", "not"}, v.Name) {
			c.err(FindVariable, field+".name", map[string]string{"name": clip(v.Name)})
			continue
		}
		if _, taken := c.prog.Vars[v.Name]; taken {
			c.err(FindVariableTaken, field+".name", map[string]string{"name": v.Name})
			continue
		}
		t, ok := expr.ParseType(v.Type)
		if !ok || t == expr.Any {
			c.err(FindVariableType, field+".type", map[string]string{"name": v.Name})
			continue
		}
		val := expr.Zero(t)
		if v.Default != "" {
			cv, err := expr.Convert(expr.Str(v.Default), t)
			if err != nil {
				c.err(FindVariableType, field+".default", map[string]string{"name": v.Name})
				continue
			}
			val = cv
		}
		c.prog.Vars[v.Name] = t
		c.prog.Defaults[v.Name] = val
	}
}

func (c *checker) nodes() {
	if len(c.doc.Nodes) > MaxNodes {
		c.err(FindTooManyNodes, "nodes", map[string]string{"max": strconv.Itoa(MaxNodes)})
	}
	starts := 0
	for i := range c.doc.Nodes {
		n := c.doc.Nodes[i]
		if !reNodeID.MatchString(n.ID) {
			c.node = nil
			c.err(FindNodeID, fmt.Sprintf("nodes.%d.id", i), map[string]string{"id": clip(n.ID)})
			continue
		}
		cn := &CompiledNode{Node: n, Next: map[string]string{}}
		c.node = cn
		if _, taken := c.prog.Nodes[n.ID]; taken {
			c.err(FindNodeIDTaken, "id", map[string]string{"id": n.ID})
			continue
		}
		c.prog.Nodes[n.ID] = cn
		comp, ok := ComponentByType(n.Type)
		if !ok {
			c.err(FindType, "type", map[string]string{"type": clip(n.Type)})
			continue
		}
		cn.Component = comp
		cfg, err := decodeConfig(comp, n.Config)
		if err != nil {
			c.err(FindConfig, "config", map[string]string{"detail": clip(jsonDetail(err))})
			continue
		}
		cn.Config = cfg
		if n.Type == TypeStart {
			starts++
			c.prog.Start = n.ID
		}
	}
	c.node = nil
	switch {
	case starts == 0:
		c.err(FindNoStart, "nodes", nil)
	case starts > 1:
		c.err(FindManyStarts, "nodes", nil)
		c.prog.Start = ""
	}
}

func jsonDetail(err error) string {
	s := err.Error()
	s = strings.TrimPrefix(s, "json: ")
	return s
}

func clip(s string) string {
	if len(s) > 60 {
		return expr.Cut(s, 60) + "…"
	}
	return s
}

func (c *checker) edges() {
	for i, e := range c.doc.Edges {
		c.node = nil
		field := fmt.Sprintf("edges.%d", i)
		from, ok := c.prog.Nodes[e.From]
		if !ok {
			c.err(FindEdgeFrom, field, map[string]string{"id": clip(e.From)})
			continue
		}
		c.node = from
		if _, ok := c.prog.Nodes[e.To]; !ok {
			c.err(FindEdgeTo, field, map[string]string{"id": clip(e.To), "port": clip(e.Port)})
			continue
		}
		if from.Component == nil {
			continue
		}
		if !slices.Contains(PortsOf(from.Component, from.Config), e.Port) {
			c.err(FindEdgePort, field, map[string]string{"port": clip(e.Port)})
			continue
		}
		if _, twice := from.Next[e.Port]; twice {
			c.err(FindEdgeTwice, field, map[string]string{"port": e.Port})
			continue
		}
		if e.To == c.prog.Start {
			// The start takes no calls from inside the flow; a loop goes
			// to the node after it.
			c.err(FindEdgeTo, field, map[string]string{"id": e.To, "port": e.Port})
			continue
		}
		from.Next[e.Port] = e.To
	}
	c.node = nil
}

// graph checks that every port leads somewhere, every node can be
// reached, and every loop has a way out and waits.
func (c *checker) graph() {
	for _, n := range c.doc.Nodes {
		cn := c.prog.Nodes[n.ID]
		if cn == nil || cn.Component == nil || cn.Config == nil {
			continue
		}
		c.node = cn
		for _, p := range PortsOf(cn.Component, cn.Config) {
			if _, ok := cn.Next[p]; !ok && !cn.Component.optional(p) {
				c.err(FindPortOpen, "", map[string]string{"port": p})
			}
		}
	}
	c.node = nil
	if c.prog.Start == "" {
		return
	}
	reached := map[string]bool{}
	stack := []string{c.prog.Start}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if reached[id] {
			continue
		}
		reached[id] = true
		for _, to := range c.prog.Nodes[id].Next {
			stack = append(stack, to)
		}
	}
	for _, n := range c.doc.Nodes {
		if cn := c.prog.Nodes[n.ID]; cn != nil && cn.Node.ID == n.ID && !reached[n.ID] {
			c.node = cn
			c.err(FindUnreachable, "", nil)
		}
	}
	c.node = nil
	c.loops(reached)
}

// loops finds the strongly connected parts of the graph (Tarjan). A part
// with a cycle and no edge out of it and no terminal node runs until a
// limit stops it: an error. A cycle of components that never wait would
// hold the engine until the limit of quick steps: an error too.
func (c *checker) loops(reached map[string]bool) {
	ids := make([]string, 0, len(c.doc.Nodes))
	for _, n := range c.doc.Nodes {
		if cn := c.prog.Nodes[n.ID]; cn != nil && cn.Node.ID == n.ID && reached[n.ID] {
			ids = append(ids, n.ID)
		}
	}
	index, low := map[string]int{}, map[string]int{}
	onStack := map[string]bool{}
	var stack []string
	next := 0
	var parts [][]string
	var strong func(v string)
	strong = func(v string) {
		index[v], low[v] = next, next
		next++
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range sortedTargets(c.prog.Nodes[v].Next) {
			if _, seen := index[w]; !seen {
				strong(w)
				low[v] = min(low[v], low[w])
			} else if onStack[w] {
				low[v] = min(low[v], index[w])
			}
		}
		if low[v] == index[v] {
			var part []string
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				part = append(part, w)
				if w == v {
					break
				}
			}
			parts = append(parts, part)
		}
	}
	for _, id := range ids {
		if _, seen := index[id]; !seen {
			strong(id)
		}
	}
	for _, part := range parts {
		in := map[string]bool{}
		for _, id := range part {
			in[id] = true
		}
		cycle := len(part) > 1
		if !cycle {
			for _, to := range c.prog.Nodes[part[0]].Next {
				if to == part[0] {
					cycle = true
				}
			}
		}
		if !cycle {
			continue
		}
		exit, waits := false, false
		for _, id := range part {
			n := c.prog.Nodes[id]
			if n.Component.Terminal {
				exit = true
			}
			if n.Component.Waits || n.Component.Type == TypeLoop {
				// A loop component leaves after its count, so it bounds the
				// cycle like a wait does.
				waits = true
			}
			for _, to := range n.Next {
				if !in[to] {
					exit = true
				}
			}
		}
		slices.Sort(part)
		first := c.prog.Nodes[part[0]]
		c.node = first
		nodes := strings.Join(part, ", ")
		if !exit {
			c.err(FindLoop, "", map[string]string{"nodes": clip(nodes)})
		} else if !waits {
			c.err(FindQuickLoop, "", map[string]string{"nodes": clip(nodes)})
		}
	}
	c.node = nil
}

func sortedTargets(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}

// maxRoundSearch is how many destinations comesBack looks at at most.
const maxRoundSearch = 200

// comesBack reports whether a destination sends the call on back to this
// flow: another call flow's published version, a ring group when nobody
// answers, a queue's overflow, a menu's keys, and so on from there.
func (c *checker) comesBack(d *calling.Destination) bool {
	if d == nil || c.env.Self == "" || c.env.SendsTo == nil || c.toSelf(d) {
		return false
	}
	seen := map[calling.Destination]bool{*d: true}
	next := []calling.Destination{*d}
	for len(next) > 0 && len(seen) <= maxRoundSearch {
		at := next[0]
		next = next[1:]
		for _, to := range c.env.SendsTo(at) {
			if c.toSelf(&to) {
				return true
			}
			if !seen[to] {
				seen[to] = true
				next = append(next, to)
			}
		}
	}
	return false
}

// Targets lists the destinations a document sends calls to: by a
// transfer or as its fallback.
func Targets(d Document) []calling.Destination {
	var out []calling.Destination
	add := func(x *calling.Destination) {
		if x != nil && !x.IsZero() && !slices.Contains(out, *x) {
			out = append(out, *x)
		}
	}
	add(d.Fallback)
	for _, n := range d.Nodes {
		if n.Type != TypeTransfer {
			continue
		}
		var cfg TransferConfig
		if json.Unmarshal(n.Config, &cfg) == nil && cfg.Target == "destination" {
			add(cfg.Destination)
		}
	}
	return out
}

// MaxTagRunes is the longest tag of "Tag the call".
const MaxTagRunes = 40

// ValidTag reports whether a tag has 1 to MaxTagRunes characters and no
// control characters.
func ValidTag(tag string) bool {
	tag = strings.TrimSpace(tag)
	n := utf8.RuneCountInString(tag)
	return n > 0 && n <= MaxTagRunes && !strings.ContainsFunc(tag, unicode.IsControl)
}

// toSelf reports whether a destination is the flow itself.
func (c *checker) toSelf(d *calling.Destination) bool {
	return d != nil && c.env.Self != "" && d.Kind == Kind && d.ID == c.env.Self
}

// noAnswerPorts are the ways of the steps that wait for the caller that
// the caller takes without a clear answer: silence, a wrong key, speech
// that matched nothing or failed.
var noAnswerPorts = map[string][]string{TypeMenu: {"timeout", "invalid"}, TypeInput: {"timeout", "invalid"},
	TypeSpeechInput: {"no_match", "error"}}

// recordWithoutYes warns at each step that records the call ("yes") and
// is reached from a way without a clear answer, through steps that do
// not ask the caller again (P100).
func (c *checker) recordWithoutYes() {
	warned := map[string]bool{}
	for _, id := range slices.Sorted(maps.Keys(c.prog.Nodes)) {
		n := c.prog.Nodes[id]
		for _, port := range noAnswerPorts[n.Type] {
			for _, step := range c.recordingSteps(n.Next[port]) {
				if !warned[step.ID] {
					warned[step.ID] = true
					c.node = step
					c.add(SeverityWarning, FindRecordWithoutYes, "record", nil)
					c.node = nil
				}
			}
		}
	}
}

func (c *checker) recordingSteps(start string) []*CompiledNode {
	var steps []*CompiledNode
	next := []string{start}
	seen := map[string]bool{}
	for len(next) > 0 {
		at := next[0]
		next = next[1:]
		step := c.prog.Nodes[at]
		if step == nil || seen[at] {
			continue
		}
		seen[at] = true
		if _, asks := noAnswerPorts[step.Type]; asks {
			continue
		}
		if cfg, ok := step.Config.(*RecordCallConfig); ok {
			if cfg.Record == "yes" {
				steps = append(steps, step)
			}
			continue
		}
		next = append(next, slices.Sorted(maps.Values(step.Next))...)
	}
	return steps
}
