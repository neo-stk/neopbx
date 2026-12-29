package pbxcli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// buildRequest turns a command and its options into a request. stdin
// gives the values of --<secret>-stdin, one line each.
func buildRequest(cmd *Command, o *options, stdin io.Reader) (request, error) {
	req := request{method: cmd.Method(), query: url.Values{}}
	// Path arguments, in order
	params := pathParams(cmd.Path())
	if len(o.positional) < len(params) {
		var missing []string
		for _, a := range cmd.Args[len(o.positional):] {
			missing = append(missing, "<"+a.Name+">")
		}
		return req, usagef("%s needs %s; see: neopbx %s --help", cmd.Name, strings.Join(missing, " "), cmd.Name)
	}
	if len(o.positional) > len(params) {
		return req, usagef("%s takes %d argument(s), got %d: %s", cmd.Name, len(params), len(o.positional), strings.Join(o.positional, " "))
	}
	path := cmd.Path()
	for i, name := range params {
		value := o.positional[i]
		if value == "" {
			return req, usagef("<%s> is empty", name)
		}
		// A proxy that cleans paths would turn x/.. into another route
		for _, part := range strings.Split(value, "/") {
			if part == "." || part == ".." {
				return req, usagef("<%s> cannot be or hold %q", name, part)
			}
		}
		escaped := url.PathEscape(value)
		if strings.HasSuffix(paramAt(path, 0), "...}") {
			escaped = strings.ReplaceAll(escaped, "%2F", "/")
		}
		path = strings.Replace(path, paramAt(path, 0), escaped, 1)
	}
	req.path = path

	// Secrets from standard input, one line each, in the order given
	if len(o.fromStdin) > 0 {
		reader := bufio.NewReader(stdin)
		for _, name := range o.fromStdin {
			line, err := reader.ReadString('\n')
			line = strings.TrimRight(line, "\r\n")
			if line == "" && err != nil {
				return req, usagef("--%s-stdin: nothing on standard input", name)
			}
			o.flags[name] = append(o.flags[name], line)
		}
	}
	// Flags into the query or the body
	body := map[string]any{}
	if o.data != "" {
		raw, err := readData(o.data)
		if err != nil {
			return req, err
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&body); err != nil {
			return req, usagef("--data must be a JSON object: %v", err)
		}
		if body == nil { // null
			body = map[string]any{}
		}
	}
	for _, f := range cmd.Flags {
		values, given := o.flags[f.Name]
		if !given {
			if f.Required {
				return req, usagef("%s needs --%s; see: neopbx %s --help", cmd.Name, f.Name, cmd.Name)
			}
			continue
		}
		value := values[len(values)-1]
		if len(f.Enum) > 0 && !contains(f.Enum, value) {
			return req, usagef("--%s takes one of: %s", f.Name, strings.Join(f.Enum, ", "))
		}
		typed, err := typedValue(f, values)
		if err != nil {
			return req, err
		}
		if f.In == "query" {
			if f.Type == "list" {
				for _, v := range typed.([]string) {
					req.query.Add(f.Key(), v)
				}
			} else {
				req.query.Set(f.Key(), value)
			}
			continue
		}
		body[f.Key()] = typed
	}
	if cmd.List {
		if o.limit > 0 {
			req.query.Set("limit", strconv.Itoa(o.limit))
		}
		if o.offset > 0 {
			req.query.Set("offset", strconv.Itoa(o.offset))
		}
	} else if o.limit > 0 || o.offset > 0 || o.all {
		return req, usagef("%s answers no list: it takes no --limit, --offset or --all", cmd.Name)
	}
	for _, q := range o.queries {
		req.query.Add(q.key, q.value)
	}
	for _, f := range o.fields {
		body[f.key] = f.value
	}
	for _, f := range o.rawFields {
		var v any
		dec := json.NewDecoder(strings.NewReader(f.value))
		dec.UseNumber()
		if err := dec.Decode(&v); err != nil {
			return req, usagef("-F %s: %q is not JSON (use -f for text)", f.key, f.value)
		}
		body[f.key] = v
	}
	switch {
	case cmd.Upload != "":
		if len(o.files) == 0 {
			return req, usagef("%s needs --file PATH", cmd.Name)
		}
		if cmd.Upload == rawUpload {
			if len(body) != 0 {
				return req, usagef("%s takes only the file as its request body", cmd.Name)
			}
			if len(o.files) > 1 {
				return req, usagef("%s takes one file", cmd.Name)
			}
			req.upload = &upload{paths: o.files}
			break
		}
		fields := map[string]string{}
		for k, v := range body {
			switch x := v.(type) {
			case string:
				fields[k] = x
			default:
				b, _ := json.Marshal(x)
				fields[k] = string(b)
			}
		}
		req.upload = &upload{field: cmd.Upload, paths: o.files, fields: fields}
	case len(body) > 0:
		if req.method == "GET" {
			return req, usagef("%s only reads: give its options as flags or -q key=value, not as body fields", cmd.Name)
		}
		req.body = body
	case len(o.files) > 0:
		return req, usagef("%s takes no file", cmd.Name)
	}
	return req, nil
}

// paramAt is the i-th parameter left in a pattern, with its braces.
func paramAt(pattern string, i int) string {
	return paramRe.FindAllString(pattern, -1)[i]
}

func readData(data string) ([]byte, error) {
	switch {
	case data == "-":
		return nil, usagef("--data - is not supported; use --data @file.json")
	case strings.HasPrefix(data, "@"):
		b, err := os.ReadFile(data[1:])
		if err != nil {
			return nil, usagef("--data: %v", err)
		}
		return b, nil
	}
	return []byte(data), nil
}

func typedValue(f Flag, values []string) (any, error) {
	value := values[len(values)-1]
	switch f.Type {
	case "int":
		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return nil, usagef("--%s takes a whole number, got %q", f.Name, value)
		}
		return n, nil
	case "bool":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true", "1", "yes", "on":
			return true, nil
		case "false", "0", "no", "off":
			return false, nil
		}
		return nil, usagef("--%s takes true or false, got %q", f.Name, value)
	case "list":
		out := []string{}
		for _, v := range values {
			for _, part := range strings.Split(v, ",") {
				if p := strings.TrimSpace(part); p != "" {
					out = append(out, p)
				}
			}
		}
		return out, nil
	case "json":
		var v any
		dec := json.NewDecoder(strings.NewReader(value))
		dec.UseNumber()
		if err := dec.Decode(&v); err != nil {
			return nil, usagef("--%s takes JSON, got %q", f.Name, value)
		}
		return v, nil
	}
	return value, nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// readFDSecrets reads the secret flags given with --<name>-fd N: the
// first line of what the descriptor holds. The descriptor is closed.
func readFDSecrets(o *options, env *Env) error {
	for _, s := range o.fromFD {
		if env.OpenFD == nil {
			return usagef("--%s-fd: this command line cannot read file descriptors", s.name)
		}
		f, err := env.OpenFD(s.fd)
		if err != nil {
			return usagef("--%s-fd %d: %v", s.name, s.fd, err)
		}
		line, err := bufio.NewReader(f).ReadString('\n')
		_ = f.Close()
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if err != nil && !errors.Is(err, io.EOF) {
				return usagef("--%s-fd %d: %v", s.name, s.fd, err)
			}
			return usagef("--%s-fd %d: nothing to read", s.name, s.fd)
		}
		o.flags[s.name] = append(o.flags[s.name], line)
	}
	return nil
}

// warnArgSecrets warns about secrets given as arguments: the process list
// shows them to every user of the machine, and the shell keeps them in
// its history.
func warnArgSecrets(o *options, env *Env) {
	for _, name := range o.argSecrets {
		fmt.Fprintf(env.Stderr, "neopbx: warning: --%s on the command line can be read by other users of this machine and stays in the shell history; use --%s-stdin or --%s-fd\n", name, name, name)
	}
}

// callCommand runs a command of the table.
func callCommand(cmd *Command, o *options, env *Env) int {
	warnArgSecrets(o, env)
	if err := readFDSecrets(o, env); err != nil {
		return reportConnError(env, err)
	}
	req, err := buildRequest(cmd, o, env.Stdin)
	if err != nil {
		return reportConnError(env, err)
	}
	c, err := connect(o, env, !cmd.Public)
	if err != nil {
		return reportConnError(env, err)
	}
	if cmd.Destructive && !o.yes {
		if !confirm(env, cmd, o.positional) {
			return ExitUsage
		}
	}
	if failed, err := c.mergeCurrent(context.Background(), cmd, &req); err != nil {
		return reportConnError(env, err)
	} else if failed != nil {
		return show(env, cmd, o, failed)
	}
	if cmd.ChecksFirst {
		return importFile(cmd, o, env, c, req)
	}
	if o.follow {
		if cmd.Follow == nil {
			fmt.Fprintf(env.Stderr, "neopbx: %s takes no --follow\n", cmd.Name)
			return ExitUsage
		}
		return follow(cmd, o, env, c, req)
	}
	var res *response
	if cmd.List && o.all {
		res, err = c.allPages(context.Background(), req)
	} else {
		req.save = o.output
		res, err = c.do(context.Background(), req)
	}
	if err != nil {
		return reportConnError(env, err)
	}
	return show(env, cmd, o, res)
}

// maxPages is how many pages --all reads at most.
const maxPages = 10000

// page is one answer of a list route.
type page struct {
	Success bool `json:"success"`
	Data    struct {
		Items []json.RawMessage `json:"items"`
		Total int               `json:"total"`
		Limit int               `json:"limit"`
	} `json:"data"`
}

// allPages reads every page of a list from the request's offset on and
// answers them as one page: {"success":true,"data":{"items":[...],
// "total":N,"limit":<items>,"offset":<first offset>}}. A page that fails
// is the answer.
func (c *conn) allPages(ctx context.Context, req request) (*response, error) {
	first, _ := strconv.Atoi(req.query.Get("offset"))
	offset := first
	var items []json.RawMessage
	total := 0
	var last *response
	for n := 0; ; n++ {
		if n == maxPages {
			return nil, fmt.Errorf("the list did not end after %d pages", maxPages)
		}
		q := url.Values{}
		for k, v := range req.query {
			q[k] = v
		}
		if offset > 0 {
			q.Set("offset", strconv.Itoa(offset))
		}
		r := req
		r.query = q
		res, err := c.do(ctx, r)
		if err != nil {
			return nil, err
		}
		if !res.ok() {
			return res, nil
		}
		last = res
		var p page
		if err := json.Unmarshal(res.body, &p); err != nil || p.Data.Items == nil {
			return nil, errors.New("the server's answer is no page of a list (items and total)")
		}
		items = append(items, p.Data.Items...)
		total = p.Data.Total
		offset += len(p.Data.Items)
		if len(p.Data.Items) == 0 || offset >= total {
			break
		}
	}
	if items == nil {
		items = []json.RawMessage{}
	}
	body, err := json.Marshal(map[string]any{"success": true, "data": map[string]any{
		"items": items, "total": total, "limit": len(items), "offset": first,
	}})
	if err != nil {
		return nil, err
	}
	return &response{status: 200, contentType: "application/json", body: body, header: last.header}, nil
}

// mergeCurrent fills the body of a command that merges (Command.Merge)
// with the current value of each of its body flags that was not given,
// read with GET on the same path. A request with no body is left as it
// is, so the server still refuses a change of nothing. When the read
// fails, its answer comes back and nothing is changed.
func (c *conn) mergeCurrent(ctx context.Context, cmd *Command, req *request) (*response, error) {
	body, ok := req.body.(map[string]any)
	if cmd.Merge == "" || !ok || len(body) == 0 {
		return nil, nil
	}
	res, err := c.do(ctx, request{method: "GET", path: req.path, query: url.Values{}})
	if err != nil {
		return nil, err
	}
	if !res.ok() {
		return res, nil
	}
	var answer any
	dec := json.NewDecoder(bytes.NewReader(res.body))
	dec.UseNumber()
	if err := dec.Decode(&answer); err != nil {
		return nil, fmt.Errorf("reading the current settings of %s: %w", cmd.Name, err)
	}
	for _, key := range strings.Split(cmd.Merge, ".") {
		obj, _ := answer.(map[string]any)
		answer = obj[key]
	}
	current, ok := answer.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("reading the current settings of %s: the answer has no %s", cmd.Name, cmd.Merge)
	}
	for _, f := range cmd.Flags {
		if f.In != "body" {
			continue
		}
		if _, given := body[f.Key()]; given {
			continue
		}
		if v, has := current[f.Key()]; has {
			body[f.Key()] = v
		}
	}
	return nil, nil
}

// confirm asks before a destructive command: on a terminal it asks for
// "yes", elsewhere it needs --yes.
func confirm(env *Env, cmd *Command, args []string) bool {
	what := cmd.Name
	if len(args) > 0 {
		what += " " + visible(strings.Join(args, " "))
	}
	if !env.isTerminal(env.Stdin) {
		fmt.Fprintf(env.Stderr, "neopbx: %s %s. Add --yes to go ahead.\n", what, destroyWords)
		return false
	}
	fmt.Fprintf(env.Stderr, "%s %s. Type yes to go ahead: ", what, destroyWords)
	line, _ := bufio.NewReader(env.Stdin).ReadString('\n')
	if strings.TrimSpace(strings.ToLower(line)) != "yes" {
		fmt.Fprintln(env.Stderr, "Nothing was changed.")
		return false
	}
	return true
}

const destroyWords = "deletes or ends something for good"

func reportConnError(env *Env, err error) int {
	var ce *connError
	if errors.As(err, &ce) {
		fmt.Fprintln(env.Stderr, "neopbx:", ce.msg)
		return ce.code
	}
	var u *usageError
	if errors.As(err, &u) {
		fmt.Fprintln(env.Stderr, "neopbx:", u.msg)
		return ExitUsage
	}
	fmt.Fprintln(env.Stderr, "neopbx:", err)
	return ExitFailed
}
