package pbxcli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// followEvery is how often --follow reads the record again.
var followEvery = time.Second

// follow is --follow: it reads the command's record every followEvery and
// prints it whenever one of the shown fields changed, until the record's
// field says it ended. A plain line names the fields; with --json each
// change is the record as one line of JSON. The exit is 0 when it ended as
// the first of Done says, 1 when as another, and the error's when a read
// fails.
func follow(cmd *Command, o *options, env *Env, c *conn, req request) int {
	f := cmd.Follow
	last := ""
	for {
		res, err := c.do(context.Background(), req)
		if err != nil {
			return reportConnError(env, err)
		}
		if !res.ok() {
			return show(env, cmd, o, res)
		}
		var body any
		dec := json.NewDecoder(bytes.NewReader(res.body))
		dec.UseNumber()
		if err := dec.Decode(&body); err != nil {
			fmt.Fprintln(env.Stderr, "neopbx: the server's answer is no JSON")
			return ExitFailed
		}
		record, _ := unwrap(body).(map[string]any)
		line := followLine(record, f.Show)
		if line != last {
			last = line
			if o.json {
				data, _ := json.Marshal(record)
				fmt.Fprintln(env.Stdout, string(data))
			} else {
				fmt.Fprintln(env.Stdout, time.Now().Format("15:04:05")+"  "+line)
			}
		}
		state := fmt.Sprint(record[f.Field])
		if i := slices.Index(f.Done, state); i >= 0 {
			if i == 0 {
				return ExitOK
			}
			return ExitFailed
		}
		time.Sleep(followEvery)
	}
}

// followLine is the shown fields of a record as "field: value", the empty
// ones left out.
func followLine(record map[string]any, fields []string) string {
	var parts []string
	for _, k := range fields {
		v, ok := record[k]
		if !ok || v == nil {
			continue
		}
		text := visibleText(fmt.Sprint(v))
		if text == "" || text == "0" && k != fields[0] {
			continue
		}
		parts = append(parts, k+": "+text)
	}
	return strings.Join(parts, "  ")
}
