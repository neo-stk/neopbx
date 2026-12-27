package pbxcli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
)

// importFile runs a command that checks first (Command.ChecksFirst): it
// shows what the server would do with each row of the file, then asks and
// imports. With --yes it imports at once, with --check it only checks.
func importFile(cmd *Command, o *options, env *Env, c *conn, req request) int {
	checkOnly := req.query.Get("check") == "true"
	if !o.yes && !checkOnly {
		check := req
		check.query = maps.Clone(req.query)
		check.query.Set("check", "true")
		res, err := c.do(context.Background(), check)
		if err != nil {
			return reportConnError(env, err)
		}
		if code := showImport(env, cmd, o, res); code != ExitOK {
			return code
		}
		if !env.isTerminal(env.Stdin) {
			fmt.Fprintln(env.Stderr, "Nothing was imported. Add --yes to import.")
			return ExitOK
		}
		fmt.Fprint(env.Stderr, "Type yes to import: ")
		line, _ := bufio.NewReader(env.Stdin).ReadString('\n')
		if strings.TrimSpace(strings.ToLower(line)) != "yes" {
			fmt.Fprintln(env.Stderr, "Nothing was imported.")
			return ExitOK
		}
	}
	res, err := c.do(context.Background(), req)
	if err != nil {
		return reportConnError(env, err)
	}
	return showImport(env, cmd, o, res)
}

// showImport shows an import's answer: the rows, then the cells that were
// refused, the ones left out of their row, and what would refuse the
// import as a whole. A refused import names its
// cells too.
func showImport(env *Env, cmd *Command, o *options, res *response) int {
	code := show(env, cmd, o, res)
	if o.json || o.output != "" || len(o.values) > 0 || !res.isJSON() {
		return code
	}
	var body any
	dec := json.NewDecoder(bytes.NewReader(res.body))
	dec.UseNumber()
	if dec.Decode(&body) != nil {
		return code
	}
	out := env.Stdout
	if code != ExitOK {
		out = env.Stderr
	}
	for _, part := range []struct{ field, title string }{{"refused", "Refused:"}, {"left_out", "Left out of their row:"}} {
		v, _ := at(body, "data."+part.field)
		cells, _ := v.([]any)
		if len(cells) == 0 {
			continue
		}
		fmt.Fprintf(out, "\n%s\n", part.title)
		for _, cell := range cells {
			m, _ := cell.(map[string]any)
			fmt.Fprintf(out, "  row %s, %s: %s\n", plainValue(m["row"]), visible(plainValue(m["column"])), visible(plainValue(m["error"])))
		}
	}
	v, _ := at(body, "data.warnings")
	if warnings, _ := v.([]any); len(warnings) > 0 {
		fmt.Fprint(out, "\nThe import would be refused:\n")
		for _, w := range warnings {
			m, _ := w.(map[string]any)
			fmt.Fprintf(out, "  %s\n", visible(plainValue(m["error"])))
		}
	}
	return code
}
