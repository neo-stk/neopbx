package callflows

import (
	"strings"
)

// SchemaID is the $id of the document's JSON Schema.
const SchemaID = "https://neopbx.org/schemas/call-flow-1.json"

// Schemas returns the JSON Schemas of the document format by name, with
// references made by ref ("#/$defs/" + name for the standalone schema,
// "#/components/schemas/" + name for openapi.json). Destination is
// referenced, not defined: openapi.json has it already.
func Schemas(ref func(name string) string) map[string]any {
	r := func(name string) map[string]any { return map[string]any{"$ref": ref(name)} }
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	integer := func(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }
	arrayOf := func(items map[string]any, desc string) map[string]any {
		return map[string]any{"type": "array", "items": items, "description": desc}
	}
	object := func(desc string, props map[string]any, required ...string) map[string]any {
		if required == nil {
			required = []string{}
		}
		return map[string]any{"type": "object", "additionalProperties": false, "description": desc,
			"required": required, "properties": props}
	}
	nullable := func(s map[string]any, desc string) map[string]any {
		return map[string]any{"anyOf": []any{s, map[string]any{"type": "null"}}, "description": desc}
	}
	out := map[string]any{}
	out["CallFlowDocument"] = object("A call flow: nodes with their settings, the edges between their ports, variables and limits.",
		map[string]any{
			"format":    map[string]any{"const": Format, "description": "Always " + Format + "."},
			"version":   map[string]any{"const": FormatVersion, "description": "The format's version."},
			"time_zone": str("The zone of date and time conditions, an IANA name; empty is the server's."),
			"language":  str("The language of prompts for callers whose call has none; empty is the department's."),
			"variables": arrayOf(r("CallFlowVariable"), "The flow's variables."),
			"nodes":     arrayOf(r("CallFlowNode"), "The components on the canvas."),
			"edges":     arrayOf(r("CallFlowEdge"), "The connections from a node's port to another node."),
			"limits":    r("CallFlowLimits"),
			"fallback":  nullable(r("Destination"), "Where the call goes when the flow fails or reaches a limit; null ends the call."),
		}, "format", "version", "time_zone", "language", "variables", "nodes", "edges", "limits", "fallback")
	out["CallFlowVariable"] = object("A variable of the flow.", map[string]any{
		"name":    map[string]any{"type": "string", "pattern": `^[a-z][a-z0-9_]{0,39}$`},
		"type":    map[string]any{"enum": []any{"string", "number", "boolean"}},
		"default": str("The starting value as text; empty is the type's zero."),
	}, "name", "type", "default")
	out["CallFlowEdge"] = object("A connection from an output port of a node to another node.", map[string]any{
		"from": str("The node the edge starts at."),
		"port": str("The output port of that node."),
		"to":   str("The node the edge leads to."),
	}, "from", "port", "to")
	out["CallFlowLimits"] = object("What one call may do in the flow; zero takes the default.", map[string]any{
		"max_steps":    integer("Components one call may pass through, up to 1000; 200 by default."),
		"max_seconds":  integer("How long one call may stay in the flow, up to 14400; 3600 by default."),
		"max_requests": integer("HTTP requests and lookups of one call, up to 50; 10 by default."),
		"max_mails":    integer("Mails, texts, team chat posts and webhook events one call may send together, up to 10; 3 by default."),
		"max_calls":    integer("Calls one call may place, up to 5; 2 by default."),
	}, "max_steps", "max_seconds", "max_requests", "max_mails", "max_calls")
	out["CallFlowItem"] = object("One thing a component says: a prompt with its placeholders, a text for text to speech, or a recording.",
		map[string]any{
			"prompt":    str("A prompt of the catalogue."),
			"vars":      map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "The prompt's placeholders, each an expression."},
			"text":      str("A template spoken by the text to speech engine."),
			"recording": str("An expression that names a recording a record component made."),
		})
	out["CallFlowBranch"] = object("A branch of a condition.", map[string]any{
		"id":    map[string]any{"type": "string", "pattern": `^[a-z][a-z0-9_]{0,29}$`, "description": "The branch's port."},
		"label": str("What the designer shows."),
		"when":  str("An expression that is true or false."),
	}, "id", "when")
	out["CallFlowAssignment"] = object("A variable and the expression it takes.", map[string]any{
		"variable": str("The variable."), "value": str("An expression."),
	}, "variable", "value")
	out["CallFlowHeader"] = object("A header of an HTTP request.", map[string]any{
		"name": str("The header's name."), "value": str("A template; it may name the flow's secrets."),
	}, "name", "value")
	out["CallFlowExtract"] = object("A value taken out of a JSON answer.", map[string]any{
		"variable": str("The variable that takes it."), "path": str("A dotted path: customer.name, items.0.id."),
	}, "variable", "path")
	out["CallFlowTimeRule"] = object("Times on weekdays.", map[string]any{
		"days": map[string]any{"type": "array", "items": map[string]any{"type": "integer", "minimum": 1, "maximum": 7},
			"description": "Weekdays, 1 for Monday to 7 for Sunday; empty is every day."},
		"from": map[string]any{"type": "string", "pattern": `^([01][0-9]|2[0-3]):[0-5][0-9]$`},
		"to":   map[string]any{"type": "string", "pattern": `^([01][0-9]|2[0-3]):[0-5][0-9]$|^24:00$`},
	}, "from", "to")
	out["CallFlowDateRange"] = object("A range of dates, both included.", map[string]any{
		"from": map[string]any{"type": "string", "pattern": `^[0-9]{4}-[0-9]{2}-[0-9]{2}$`},
		"to":   map[string]any{"type": "string", "pattern": `^[0-9]{4}-[0-9]{2}-[0-9]{2}$`},
	}, "from", "to")
	var configs []any
	var types []any
	for _, c := range Components {
		name := "CallFlowConfig" + camel(c.Type)
		props := map[string]any{}
		for _, f := range c.Fields {
			props[f.Name] = fieldSchema(f, r, nullable)
		}
		what := strings.ReplaceAll(c.Type, "_", " ")
		article := "a "
		if strings.ContainsRune("aeiou", rune(what[0])) {
			article = "an "
		}
		out[name] = object("The settings of "+article+what+" component.", props)
		configs = append(configs, r(name))
		types = append(types, c.Type)
	}
	distance := func(way string) map[string]any {
		return map[string]any{"type": "integer", "minimum": -MaxOffset, "maximum": MaxOffset, "description": way}
	}
	out["CallFlowOffset"] = object("How far from its own place on the map a person put a component; missing when it stands there. What follows the component stands as much further.",
		map[string]any{"x": distance("To the side: above 0 in the reading direction."), "y": distance("Down.")}, "x", "y")
	out["CallFlowNode"] = object("A component on the canvas. Its config holds the settings of its type (CallFlowConfig<Type>).",
		map[string]any{
			"id":     map[string]any{"type": "string", "pattern": `^[a-z0-9][a-z0-9_-]{0,39}$`},
			"type":   map[string]any{"enum": types},
			"label":  str("What the designer shows; empty shows the component's name."),
			"x":      integer("The place on a former canvas, across. The editor works out where a component stands and keeps this as it is."),
			"y":      integer("The place on a former canvas, down."),
			"offset": r("CallFlowOffset"),
			"config": map[string]any{"anyOf": configs, "description": "The settings of the node's type."},
		}, "id", "type", "label", "x", "y", "config")
	return out
}

func fieldSchema(f Field, r func(string) map[string]any, nullable func(map[string]any, string) map[string]any) map[string]any {
	keys := make([]any, len(Keys))
	for i, k := range Keys {
		keys[i] = k
	}
	switch f.Kind {
	case FieldPrompts:
		return map[string]any{"type": "array", "items": r("CallFlowItem")}
	case FieldBool:
		return map[string]any{"type": "boolean"}
	case FieldInteger:
		s := map[string]any{"type": "integer"}
		if f.Min != nil {
			s["minimum"] = *f.Min
			s["maximum"] = *f.Max
			// Zero takes the default when the range leaves it out
			if *f.Min > 0 {
				s["minimum"] = 0
			}
			if *f.Max < 0 {
				s["maximum"] = 0
			}
		}
		return s
	case FieldChoice:
		if len(f.Options) == 0 {
			return map[string]any{"type": "string"}
		}
		opts := make([]any, len(f.Options))
		for i, o := range f.Options {
			opts[i] = o
		}
		return map[string]any{"enum": opts}
	case FieldKeys:
		return map[string]any{"type": "array", "items": map[string]any{"enum": keys}, "maxItems": len(Keys)}
	case FieldKey:
		return map[string]any{"enum": append([]any{""}, keys...)}
	case FieldDestination:
		return nullable(r("Destination"), "")
	case FieldBranches:
		return map[string]any{"type": "array", "items": r("CallFlowBranch")}
	case FieldAssignments:
		return map[string]any{"type": "array", "items": r("CallFlowAssignment")}
	case FieldHeaders:
		return map[string]any{"type": "array", "items": r("CallFlowHeader")}
	case FieldExtracts:
		return map[string]any{"type": "array", "items": r("CallFlowExtract")}
	case FieldTimes:
		return map[string]any{"type": "array", "items": r("CallFlowTimeRule")}
	case FieldDates:
		return map[string]any{"type": "array", "items": r("CallFlowDateRange")}
	case FieldNumbers:
		return map[string]any{"type": "array", "items": map[string]any{"type": "string", "pattern": `^\+[1-9][0-9]{4,14}$`}}
	case FieldQueue:
		return map[string]any{"type": "string"}
	case FieldLanguage:
		return map[string]any{"type": "string", "pattern": `^[a-z]{2}(-[A-Z]{2})?$`}
	case FieldFlow:
		return map[string]any{"type": "string"}
	case FieldVariables:
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": MaxVariables}
	}
	return map[string]any{"type": "string"}
}

func camel(s string) string {
	parts := strings.Split(s, "_")
	for i, p := range parts {
		if p == "http" || p == "sms" {
			parts[i] = strings.ToUpper(p)
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, "")
}

// DocumentSchema is the standalone JSON Schema of the document format,
// with Destination among its definitions.
func DocumentSchema() map[string]any {
	defs := Schemas(func(name string) string { return "#/$defs/" + name })
	defs["Destination"] = map[string]any{"type": "object", "additionalProperties": false, "required": []string{"kind", "id"},
		"description": "Where a call goes: a kind and the id of a record of that kind.",
		"properties":  map[string]any{"kind": map[string]any{"type": "string"}, "id": map[string]any{"type": "string"}}}
	doc := defs["CallFlowDocument"].(map[string]any)
	out := map[string]any{"$schema": "https://json-schema.org/draft/2020-12/schema", "$id": SchemaID,
		"title": "NeoPBX call flow", "$defs": defs}
	for k, v := range doc {
		out[k] = v
	}
	delete(defs, "CallFlowDocument")
	return out
}
