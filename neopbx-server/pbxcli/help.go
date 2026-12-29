package pbxcli

import (
	"fmt"
	"io"
	"strings"
)

// globalFlagHelp are the flags every command takes, for --help, describe
// and the reference.
var globalFlagHelp = []NameHelp{
	{"--url URL", "the server's address (or " + EnvURL + ")"},
	{"--token-file FILE", "read the API token from a file (or " + EnvToken + ")"},
	{"--token TOKEN", "the API token; it shows in the process list, so prefer " + EnvToken + " or the config file"},
	{"--config FILE", "the config file (or " + EnvConfig + "); default neopbx/config.json in the user's config folder"},
	{"--json", "print the server's answer as JSON"},
	{"--value FIELD", "print only this field of the answer, one line per row, for scripts; repeat for more fields, separated by a tab"},
	{"-o, --output FILE", "save the answer to a file (downloads)"},
	{"--limit N", "for a list: how many rows one page holds"},
	{"--offset N", "for a list: how many rows to skip"},
	{"--all", "for a list: read every page from --offset on"},
	{"-q key=value", "add a query parameter; repeat for more"},
	{"-f key=value", "add a text field to the request body"},
	{"-F key=json", "add a JSON value to the request body: a number, true or false, a list"},
	{"--data JSON", "the whole request body, or @file.json"},
	{"--file PATH", "the file to upload, for commands that take one; repeat it where a command takes several"},
	{"-y, --yes", "do not ask before deleting or ending something"},
	{"--follow", "for a command that can (neopbx fax show): print the record each time it changes, until it ended"},
	{"--insecure", "do not check the server's certificate"},
	{"--ca-cert FILE", "trust this CA certificate for the server (or " + EnvCACert + ")"},
	{"--allow-http", "allow plain HTTP to another machine (or " + EnvAllowHTTP + "=1); the token is not encrypted then"},
	{"--timeout 60s", "how long to wait for an answer; for a download, how long the server may send nothing"},
	{"-v, --verbose", "print each request's method, address and status to standard error"},
	{"-h, --help", "help for the command"},
}

// writeRootHelp is `neopbx --help`.
func writeRootHelp(w io.Writer, t *Table) {
	writeLines(w,
		"neopbx controls a NeoPBX server from the command line: everything the API does.",
		"",
		"Usage:",
		"  neopbx <group> <action> [arguments] [flags]",
		"  neopbx <group> --help           the actions of a group",
		"  neopbx <group> <action> --help  the arguments and flags of an action",
		"",
		"Sign in once with an API token (make one in the console: account menu, API tokens):",
		"  neopbx login --url https://pbx.example.com",
		"",
		"Groups:")
	width := 0
	for _, g := range t.Groups {
		width = max(width, len(g.Name))
	}
	for _, name := range metaNames() {
		width = max(width, len(name))
	}
	for _, g := range t.Groups {
		fmt.Fprintf(w, "  %-*s  %s\n", width, g.Name, g.Summary)
	}
	writeLines(w, "", "Commands of the command line itself:")
	for _, name := range metaNames() {
		fmt.Fprintf(w, "  %-*s  %s\n", width, name, metaCommands[name].summary)
	}
	writeLines(w, "", "Flags for every command:")
	fw := 0
	for _, f := range globalFlagHelp {
		fw = max(fw, len(f.Name))
	}
	for _, f := range globalFlagHelp {
		fmt.Fprintf(w, "  %-*s  %s\n", fw, f.Name, f.Help)
	}
	writeLines(w, "", "Exit statuses:")
	for _, e := range exitCodes {
		fmt.Fprintf(w, "  %-3d %s\n", e.Code, e.Meaning)
	}
	writeLines(w, "",
		"Examples:",
		"  neopbx server health",
		"  neopbx server health --value status",
		"  neopbx server languages --json",
		"",
		"Every command needs the permission its help names, in the account and in the token.")
}

// writeGroupHelp is `neopbx <group> --help`.
func writeGroupHelp(w io.Writer, t *Table, group string) {
	cmds := t.InGroup(group)
	fmt.Fprintf(w, "%s\n\nUsage:\n  neopbx %s <action> [arguments] [flags]\n\nActions:\n", t.GroupSummary(group), group)
	width := 0
	for _, c := range cmds {
		width = max(width, len(c.Action()))
	}
	for _, c := range cmds {
		fmt.Fprintf(w, "  %-*s  %s\n", width, c.Action(), c.Summary)
	}
	fmt.Fprintf(w, "\nRun neopbx %s <action> --help for its arguments and flags.\n", group)
}

// usageLine is "neopbx <group> <action> <arg> ... [flags]".
func usageLine(c *Command) string {
	parts := []string{"neopbx", c.Name}
	for _, a := range c.Args {
		parts = append(parts, "<"+a.Name+">")
	}
	for _, f := range c.Flags {
		switch {
		case f.Required && f.Secret:
			parts = append(parts, "(--"+f.Name+"-stdin | --"+f.Name+"-fd N | --"+f.Name+" "+flagPlaceholder(f)+")")
		case f.Required:
			parts = append(parts, strings.TrimSpace("--"+f.Name+" "+flagPlaceholder(f)))
		}
	}
	if c.Upload != "" {
		parts = append(parts, "--file PATH")
	}
	parts = append(parts, "[flags]")
	return strings.Join(parts, " ")
}

func flagPlaceholder(f Flag) string {
	if len(f.Enum) > 0 {
		return strings.Join(f.Enum, "|")
	}
	switch f.Type {
	case "int":
		return "N"
	case "bool":
		return ""
	case "list":
		return "A,B"
	case "json":
		return "JSON"
	}
	return strings.ToUpper(strings.ReplaceAll(f.Name, "-", "_"))
}

// flagHelp is a flag's help with whether it is required.
func flagHelp(f Flag) string {
	switch {
	case f.Required && f.Secret:
		return strings.TrimSpace(f.Help + " (this, --" + f.Name + "-stdin or --" + f.Name + "-fd is required)")
	case f.Required:
		return strings.TrimSpace(f.Help + " (required)")
	}
	return f.Help
}

// listFlags are the flags a list command takes besides its own.
var listFlags = []NameHelp{
	{"limit N", "how many rows one page holds (the server has a default and a maximum)"},
	{"offset N", "how many rows to skip"},
	{"all", "read every page from --offset on and show all rows"},
}

// writeCommandHelp is `neopbx <group> <action> --help`.
func writeCommandHelp(w io.Writer, c *Command) {
	fmt.Fprintln(w, c.Summary)
	if c.Description != "" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, wrap(c.Description, 76))
	}
	fmt.Fprintf(w, "\nUsage:\n  %s\n", usageLine(c))
	if len(c.Args) > 0 {
		fmt.Fprintln(w, "\nArguments:")
		for _, a := range c.Args {
			fmt.Fprintf(w, "  <%s>  %s\n", a.Name, a.Help)
		}
	}
	if len(c.Flags) > 0 || c.Upload != "" || c.List {
		fmt.Fprintln(w, "\nFlags:")
		// The help column starts after the longest label up to 28
		// characters; a longer label (a long list of choices) gets its help
		// on the next line
		width := len("offset N")
		for _, f := range c.Flags {
			if n := len(strings.TrimSpace(f.Name + " " + flagPlaceholder(f))); n <= 28 {
				width = max(width, n)
			}
			if f.Secret {
				width = max(width, len(f.Name)+len("-stdin"), len(f.Name)+len("-fd N"))
			}
		}
		for _, f := range c.Flags {
			if f.Secret {
				fmt.Fprintf(w, "  --%-*s  %s\n", width, f.Name+"-stdin", "read the "+strings.ReplaceAll(f.Name, "-", " ")+" from standard input (its first line), so it stays out of the command line")
				fmt.Fprintf(w, "  --%-*s  %s\n", width, f.Name+"-fd N", "read the "+strings.ReplaceAll(f.Name, "-", " ")+" from the open file descriptor N, 3 or higher (its first line)")
			}
			label := strings.TrimSpace(f.Name + " " + flagPlaceholder(f))
			if len(label) > width {
				fmt.Fprintf(w, "  --%s\n%*s%s\n", label, width+6, "", flagHelp(f))
				continue
			}
			fmt.Fprintf(w, "  --%-*s  %s\n", width, label, flagHelp(f))
		}
		if c.List {
			for _, f := range listFlags {
				fmt.Fprintf(w, "  --%-*s  %s\n", width, f.Name, f.Help)
			}
		}
		if c.Upload != "" {
			fmt.Fprintf(w, "  --%-*s  %s\n", width, "file PATH", "the file to upload")
		}
	}
	fmt.Fprintln(w)
	for _, line := range needsLines(c) {
		fmt.Fprintln(w, line)
	}
	fmt.Fprintf(w, "Calls: %s\n", c.Route)
	if len(c.Examples) > 0 {
		fmt.Fprintln(w, "\nExamples:")
		for _, e := range c.Examples {
			fmt.Fprintf(w, "  %s\n", e)
		}
	}
	fmt.Fprintln(w, "\nTables cut long values (…); --json prints the server's whole answer, --value FIELD one field. -q, -f and -F add other query or body fields.")
}

// needsLines say what a command needs and what it does to the server.
func needsLines(c *Command) []string {
	var out []string
	switch {
	case c.Public:
		out = append(out, "Needs: nothing, it works without a token.")
	case c.Permission != "":
		out = append(out, "Needs: the permission "+c.Permission+".")
	default:
		out = append(out, "Needs: a signed-in account.")
	}
	if c.ReadOnly() {
		out = append(out, "Only reads: works with a read-only token.")
	} else {
		out = append(out, "Changes something: needs a token with read and write access.")
	}
	if c.ChecksFirst {
		out = append(out, "Shows what it would do with each row and asks first; --check stops there, --yes imports at once.")
	}
	if c.Destructive {
		out = append(out, "Deletes or ends something for good: asks first, or pass --yes.")
	}
	if c.Follow != nil {
		out = append(out, "Takes --follow: prints each change of "+c.Follow.Field+" until it is "+strings.Join(c.Follow.Done, ", ")+".")
	}
	if c.Exec {
		out = append(out, "Runs something on the server or a phone (neopbx mcp offers it only with --allow-exec).")
	}
	if c.ChangesAccess {
		out = append(out, "Changes who may do what.")
	}
	if c.Secrets {
		out = append(out, "The answer holds secrets: keep it safe (neopbx mcp offers it only with --allow-secrets).")
	}
	return out
}

// writeMetaHelp is the help of the command line's own commands.
func writeMetaHelp(w io.Writer, name string) {
	switch name {
	case "login":
		writeLines(w, "Save the server's address and an API token, checked against the server.",
			"", "Usage:", "  neopbx login --url URL [--insecure] [--ca-cert FILE] [--allow-http]",
			"", "The token is read from standard input: pipe it in, or paste it when asked (it is not shown).",
			"Make it in the console: account menu, API tokens.",
			"The address and token go into the config file (mode 600) and are used only together.",
			"Plain http:// works only for this machine (localhost) unless you add --allow-http.",
			"--insecure is not saved: give it to each command, or trust the server's certificate with --ca-cert FILE.",
			"", "Examples:", "  neopbx login --url https://pbx.example.com",
			"  neopbx login --url https://pbx.example.com < token.txt")
	case "logout":
		writeLines(w, "Forget the saved token.", "", "Usage:", "  neopbx logout [--revoke]",
			"", "--revoke also revokes the token on the server first.")
	case "whoami":
		writeLines(w, "Show the account and the API token the commands use, what the token may do, and when it expires.",
			"", "Usage:", "  neopbx whoami [--json]")
	case "config":
		writeLines(w, "Show the config file's place, the server's address and where the token comes from. The token itself is never printed.",
			"", "Usage:", "  neopbx config [--json]")
	case "api":
		writeLines(w, "Send any request to the server's API, for what no command covers yet.",
			"", "Usage:", "  neopbx api <METHOD> <PATH> [-q key=value] [-f key=value] [-F key=json] [--data JSON]",
			"", "Examples:", "  neopbx api GET /api/health", "  neopbx api GET /api/i18n/strings/de --output de.json")
	case "describe":
		writeLines(w, "Print every command with its route, arguments, flags, permission and examples.",
			"", "Usage:", "  neopbx describe [--format json|markdown] [group]",
			"", "JSON is the default. The Markdown form is the command reference of the docs.")
	case "mcp":
		writeLines(w, "Serve the commands as MCP tools over standard input and output, for AI agents.",
			"", "Usage:", "  neopbx mcp [--allow-writes [--allow-exec] [--allow-agent-confirm]] [--allow-secrets] [--groups server,...]",
			"", "It uses the saved address and token (or --url and "+EnvURL+" with "+EnvToken+").",
			"Without --allow-writes only commands that read are offered.",
			"--allow-exec adds the commands that run something on the server or a phone.",
			"--allow-secrets adds the commands whose answer holds secrets.",
			"Commands that delete or end something, run something or change who may do what run only after your yes:",
			"an MCP client that can ask you (MCP elicitation) shows you the question. With any other client they are",
			"not offered and are refused, unless --allow-agent-confirm is given: then they run when the agent calls them",
			"with confirm: true, which the agent sets itself. Give such an agent a token with only the permissions it needs.",
			"The token's own permissions and read-only setting still apply on the server.")
	case "completion":
		writeLines(w, "Print a completion script for your shell.", "", "Usage:", "  neopbx completion bash|zsh|fish",
			"", "Examples:", "  source <(neopbx completion bash)", "  neopbx completion zsh > \"${fpath[1]}/_neopbx\"",
			"  neopbx completion fish > ~/.config/fish/completions/neopbx.fish")
	case "local":
		writeLines(w, "Run a command of the server binary on this machine. These read the server's own files and settings and need no token.",
			"", "Usage:", "  neopbx local <command> [arguments]", "", "Run neopbx local for the list.")
	case "version":
		writeLines(w, "Print this command line's version. The server's: neopbx server health.", "", "Usage:", "  neopbx version")
	case "help":
		writeLines(w, "Show help.", "", "Usage:", "  neopbx help [group] [action]")
	}
}

// wrap breaks text into lines of at most width characters.
func wrap(text string, width int) string {
	var out strings.Builder
	for _, para := range strings.Split(text, "\n") {
		line := 0
		for i, word := range strings.Fields(para) {
			if i > 0 && line+1+len(word) > width {
				out.WriteByte('\n')
				line = 0
			} else if i > 0 {
				out.WriteByte(' ')
				line++
			}
			out.WriteString(word)
			line += len(word)
		}
		out.WriteByte('\n')
	}
	return strings.TrimRight(out.String(), "\n")
}
