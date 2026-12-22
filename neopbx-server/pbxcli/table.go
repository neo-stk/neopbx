// Package pbxcli is the command line of NeoPBX: `neopbx <group> <action>`
// runs one call of the server's API over HTTP(S) with an API token, and
// `neopbx local ...` runs the server binary's own commands on the server
// machine.
//
// The commands are data. commands.json maps each command to one API
// route: its arguments (the route's path parameters), its flags (query or
// body fields), the permission it needs, what to show of the answer, and
// whether it destroys something. The same table drives --help, shell
// completion, `neopbx describe` and its Markdown reference (cmd/clidocs),
// and the MCP server (`neopbx mcp`). Its "excluded" list names every
// route the command line leaves out, with the reason; the coverage tests
// fail when a route has neither a command nor a reason.
package pbxcli

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
)

//go:embed commands.json
var tableJSON []byte

// Table is the command table.
type Table struct {
	Groups   []Group     `json:"groups"`
	Commands []*Command  `json:"commands"`
	Excluded []Exclusion `json:"excluded"`
}

// Group is a group of commands with what it is about.
type Group struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
}

// Command is one command: `neopbx <group> <action>`.
type Command struct {
	// Name is "<group> <action>".
	Name    string `json:"name"`
	Summary string `json:"summary"`
	// Description says more, in a few sentences; optional.
	Description string `json:"description,omitempty"`
	// Route is the API route: "GET /api/extensions/{id}".
	Route string `json:"route"`
	// Args are the path parameters in their order, given as positional
	// arguments.
	Args  []Arg  `json:"args,omitempty"`
	Flags []Flag `json:"flags,omitempty"`
	// Permission is the permission the account and the token need, ""
	// when a signed-in account is enough.
	Permission string `json:"permission,omitempty"`
	// Public marks a route that needs no sign-in (security: [] in the
	// OpenAPI file): the command runs without a token.
	Public bool `json:"public,omitempty"`
	// List marks a route that answers a page ({"items":[...],"total":N})
	// and takes limit and offset: the command gets --limit, --offset and
	// --all.
	List bool `json:"list,omitempty"`
	// Rows is where the list to show as a table is in the answer
	// ("data.items"); empty finds the first list of objects.
	Rows string `json:"rows,omitempty"`
	// Columns are the fields of a row to show; empty picks some.
	Columns []string `json:"columns,omitempty"`
	// Destructive marks a command that deletes or ends something for good;
	// it asks for confirmation unless --yes is given.
	Destructive bool `json:"destructive,omitempty"`
	// ChecksFirst marks an import, whose route takes check=true and then
	// says what it would do with each row: without --yes the command shows
	// that, and asks before it imports.
	ChecksFirst bool `json:"checks_first,omitempty"`
	// Exec marks a command that runs something on the server or a phone:
	// a call, a reboot, a restart. The MCP server offers it only with
	// --allow-exec.
	Exec bool `json:"exec,omitempty"`
	// Secrets marks a command whose answer holds passwords, keys or
	// tokens. The MCP server offers it only with --allow-secrets.
	Secrets bool `json:"secrets,omitempty"`
	// ChangesAccess marks a command that changes who may do what: users,
	// roles, departments, tokens, sign-in settings. An AI agent needs the
	// person's yes before it runs.
	ChangesAccess bool `json:"changes_access,omitempty"`
	// Follow lets the command take --follow: it reads the route again
	// every second and prints the record each time it changes, until it
	// ended. Only a command that reads one record has it.
	Follow *Follow `json:"follow,omitempty"`
	// Upload is the multipart field a file goes in (--file), "*" for a raw
	// file body, or empty for JSON.
	Upload string `json:"upload,omitempty"`
	// Merge marks a command that sets a whole group of settings, where the
	// route takes a field left out as its default: before the change the
	// command reads the settings with GET on the same path, finds them at
	// this place in the answer ("data"), and sends the ones of its body
	// flags that were not given as they are, so a change of one setting
	// leaves the others alone.
	Merge    string   `json:"merge,omitempty"`
	Examples []string `json:"examples,omitempty"`
}

const rawUpload = "*"

// Arg is a positional argument.
type Arg struct {
	Name string `json:"name"`
	Help string `json:"help"`
}

// Flag is a named option of a command.
type Flag struct {
	Name string `json:"name"`
	// In is "query" or "body".
	In string `json:"in"`
	// Type is string, int, bool, list (comma-separated texts) or json.
	Type     string   `json:"type"`
	Help     string   `json:"help"`
	Required bool     `json:"required,omitempty"`
	Enum     []string `json:"enum,omitempty"`
	// Field is the name the server takes, when it is not the flag's.
	Field string `json:"field,omitempty"`
	// Secret marks a value that should not be typed on the command line
	// (a password): --<name>-stdin reads it from standard input and
	// --<name>-fd N from an open file descriptor.
	Secret bool `json:"secret,omitempty"`
}

// Key is the flag's field name in the query or body.
func (f Flag) Key() string {
	if f.Field != "" {
		return f.Field
	}
	return f.Name
}

// Exclusion is a route the command line leaves out, and why.
type Exclusion struct {
	Route  string `json:"route"`
	Reason string `json:"reason"`
}

// Group is the command's group.
func (c *Command) Group() string { g, _, _ := strings.Cut(c.Name, " "); return g }

// Action is the command's action.
func (c *Command) Action() string { _, a, _ := strings.Cut(c.Name, " "); return a }

// Method is the HTTP method of the command's route.
func (c *Command) Method() string { m, _, _ := strings.Cut(c.Route, " "); return m }

// Path is the path pattern of the command's route.
func (c *Command) Path() string { _, p, _ := strings.Cut(c.Route, " "); return p }

// ReadOnly reports whether the command only reads (GET).
func (c *Command) ReadOnly() bool { return c.Method() == "GET" }

// AsksFirst reports whether an AI agent needs the person's yes before
// the command runs: it deletes or ends something, runs something, or
// changes who may do what.
func (c *Command) AsksFirst() bool {
	return c.Destructive || c.Exec || c.ChangesAccess
}

var (
	tableOnce sync.Once
	loaded    *Table
	tableErr  error
)

// Load returns the command table built into the binary.
func Load() (*Table, error) {
	tableOnce.Do(func() {
		loaded, tableErr = Parse(tableJSON)
	})
	return loaded, tableErr
}

var (
	namePattern  = regexp.MustCompile(`^[a-z][a-z0-9-]* [a-z][a-z0-9-]*$`)
	groupPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	flagPattern  = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	routePattern = regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE) /\S*$`)
)

// reserved are the flag names every command has, and the ones list
// commands get.
var reserved = map[string]bool{
	"url": true, "token": true, "token-file": true, "config": true, "json": true, "insecure": true,
	"ca-cert": true, "allow-http": true, "timeout": true, "verbose": true, "yes": true, "output": true,
	"help": true, "query": true, "field": true, "raw-field": true, "data": true, "file": true, "version": true,
	"value": true, "limit": true, "offset": true, "all": true, "confirm": true,
}

// Parse reads and checks a command table.
func Parse(data []byte) (*Table, error) {
	var t Table
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&t); err != nil {
		return nil, fmt.Errorf("command table: %w", err)
	}
	groups := map[string]bool{}
	for _, g := range t.Groups {
		switch {
		case !groupPattern.MatchString(g.Name) || metaCommands[g.Name].run != nil:
			return nil, fmt.Errorf("command table: %q is no group name, or a command of the command line itself", g.Name)
		case groups[g.Name]:
			return nil, fmt.Errorf("command table: group %q is listed twice", g.Name)
		case strings.TrimSpace(g.Summary) == "":
			return nil, fmt.Errorf("command table: group %q has no summary", g.Name)
		}
		groups[g.Name] = true
	}
	names := map[string]bool{}
	for _, c := range t.Commands {
		switch {
		case !namePattern.MatchString(c.Name):
			return nil, fmt.Errorf("command table: %q is no <group> <action> name", c.Name)
		case names[c.Name]:
			return nil, fmt.Errorf("command table: %q is listed twice", c.Name)
		case !groups[c.Group()]:
			return nil, fmt.Errorf("command table: %q has no group entry", c.Name)
		case !routePattern.MatchString(c.Route):
			return nil, fmt.Errorf("command table: %s: route %q", c.Name, c.Route)
		case strings.TrimSpace(c.Summary) == "":
			return nil, fmt.Errorf("command table: %s has no summary", c.Name)
		case c.Exec && c.ReadOnly():
			return nil, fmt.Errorf("command table: %s only reads, so it runs nothing", c.Name)
		case c.Destructive && c.ReadOnly():
			return nil, fmt.Errorf("command table: %s only reads, so it destroys nothing", c.Name)
		case c.List && !c.ReadOnly():
			return nil, fmt.Errorf("command table: %s: only a read answers a list", c.Name)
		case c.ChecksFirst && (c.Upload == "" || !slices.ContainsFunc(c.Flags, func(f Flag) bool { return f.Name == "check" && f.In == "query" })):
			return nil, fmt.Errorf("command table: %s checks first, so it needs a file and the query flag check", c.Name)
		case c.Merge != "" && (c.ReadOnly() || c.Upload != ""):
			return nil, fmt.Errorf("command table: %s merges the current settings, so it must change them with JSON", c.Name)
		}
		names[c.Name] = true
		params := pathParams(c.Path())
		if len(params) != len(c.Args) {
			return nil, fmt.Errorf("command table: %s: %d args for %d path parameters", c.Name, len(c.Args), len(params))
		}
		for i, a := range c.Args {
			if a.Name != params[i] || strings.TrimSpace(a.Help) == "" {
				return nil, fmt.Errorf("command table: %s: argument %d is %q with help %q, the route names %q", c.Name, i+1, a.Name, a.Help, params[i])
			}
		}
		seen := map[string]bool{}
		for _, f := range c.Flags {
			switch {
			case !flagPattern.MatchString(f.Name) || reserved[f.Name] || seen[f.Name]:
				return nil, fmt.Errorf("command table: %s: flag %q is taken or no flag name", c.Name, f.Name)
			case f.In != "query" && f.In != "body":
				return nil, fmt.Errorf("command table: %s: flag %q is in %q", c.Name, f.Name, f.In)
			case f.In == "body" && c.ReadOnly():
				return nil, fmt.Errorf("command table: %s: flag %q goes in the body of a read", c.Name, f.Name)
			}
			switch f.Type {
			case "string", "int", "bool", "list", "json":
			default:
				return nil, fmt.Errorf("command table: %s: flag %q has type %q", c.Name, f.Name, f.Type)
			}
			seen[f.Name] = true
		}
	}
	for _, e := range t.Excluded {
		if !routePattern.MatchString(e.Route) {
			return nil, fmt.Errorf("command table: excluded route %q", e.Route)
		}
	}
	return &t, nil
}

var paramRe = regexp.MustCompile(`\{([^}]+)\}`)

// pathParams lists the names of a pattern's parameters.
func pathParams(pattern string) []string {
	var out []string
	for _, m := range paramRe.FindAllStringSubmatch(pattern, -1) {
		out = append(out, strings.TrimSuffix(m[1], "..."))
	}
	return out
}

// Find returns the command with the group and action, nil when there is
// none.
func (t *Table) Find(group, action string) *Command {
	for _, c := range t.Commands {
		if c.Name == group+" "+action {
			return c
		}
	}
	return nil
}

// HasGroup reports whether the group exists.
func (t *Table) HasGroup(name string) bool {
	for _, g := range t.Groups {
		if g.Name == name {
			return true
		}
	}
	return false
}

// InGroup lists the group's commands by action.
func (t *Table) InGroup(group string) []*Command {
	var out []*Command
	for _, c := range t.Commands {
		if c.Group() == group {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Action() < out[b].Action() })
	return out
}

// GroupSummary is the group's summary.
func (t *Table) GroupSummary(name string) string {
	for _, g := range t.Groups {
		if g.Name == name {
			return g.Summary
		}
	}
	return ""
}

// RouteKey is a route's method and path with every parameter written as
// {}: "GET /api/extensions/{}". Patterns that differ only in the names of
// their parameters give the same key.
func RouteKey(route string) string {
	method, path, _ := strings.Cut(strings.TrimSpace(route), " ")
	path = paramRe.ReplaceAllString(path, "{}")
	if path != "/" {
		path = strings.TrimSuffix(path, "/")
	}
	return method + " " + path
}

// Follow says how --follow watches a record: Field is the field whose
// value says how far it got, Done the values that end the watch (the first
// with exit 0, the others with exit 1), Show the fields a change of which
// prints a line.
type Follow struct {
	Field string   `json:"field"`
	Done  []string `json:"done"`
	Show  []string `json:"show"`
}
