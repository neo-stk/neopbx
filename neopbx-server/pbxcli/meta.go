package pbxcli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
)

// The routes of API tokens the command line's own commands call: login
// and whoami read the token in use, logout --revoke revokes it. The
// answer of the first is {"api_token":{"id","name","full","read_only",
// "expires_at",...},"account":{"id","username","system_role",
// "memberships",...},"permissions":[...]} (CurrentToken in openapi.json).
const (
	currentTokenPath = "/api/tokens/current"
	tokenPath        = "/api/tokens/"
)

// metaOptions parses the flags of a command of the command line itself,
// which takes the flags every command has.
func metaOptions(env *Env, args []string, name string) (*options, bool, int) {
	o, err := parseOptions(args, nil)
	if err != nil {
		fmt.Fprintln(env.Stderr, "neopbx:", err)
		return nil, false, ExitUsage
	}
	if o.help {
		writeMetaHelp(env.Stdout, name)
		return nil, false, ExitOK
	}
	return o, true, 0
}

// tokenInfo is what the server says about the token in use.
type tokenInfo struct {
	APIToken struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Full      bool   `json:"full"`
		ReadOnly  bool   `json:"read_only"`
		ExpiresAt any    `json:"expires_at"`
	} `json:"api_token"`
	Account struct {
		Username        string `json:"username"`
		SystemRole      string `json:"system_role"`
		SystemRoleLabel string `json:"system_role_label"`
		Memberships     []struct {
			DepartmentName string `json:"department_name"`
			Role           string `json:"role"`
			RoleLabel      string `json:"role_label"`
		} `json:"memberships"`
	} `json:"account"`
	Permissions []string `json:"permissions"`
}

// hint is how the token shows: npt_<id>_…, never its secret.
func (t *tokenInfo) hint() string { return TokenPrefix + t.APIToken.ID + "_…" }

// roles names the account's roles: the system role, then the role in each
// department ("System admin; Manager in Sales"). A role shows by the name the
// server gives it in the request's language; the key stands in when the
// server sends no name.
func (t *tokenInfo) roles() string {
	var parts []string
	if t.Account.SystemRole != "" {
		parts = append(parts, nameOrKey(t.Account.SystemRoleLabel, t.Account.SystemRole))
	}
	for _, m := range t.Account.Memberships {
		parts = append(parts, nameOrKey(m.RoleLabel, m.Role)+" in "+m.DepartmentName)
	}
	if len(parts) == 0 {
		return "no role"
	}
	return strings.Join(parts, "; ")
}

func nameOrKey(name, key string) string {
	if name != "" {
		return name
	}
	return key
}

// currentToken asks the server about the token in use. A refusal comes
// back as the answer, with a nil tokenInfo.
func currentToken(c *conn) (*tokenInfo, *response, error) {
	res, err := c.do(context.Background(), request{method: "GET", path: currentTokenPath})
	if err != nil {
		return nil, nil, err
	}
	if !res.ok() {
		return nil, res, nil
	}
	var body struct {
		Data *tokenInfo `json:"data"`
	}
	if err := json.Unmarshal(res.body, &body); err != nil || body.Data == nil || body.Data.APIToken.ID == "" {
		return nil, res, errors.New("the server sent an answer the command line does not know; is it a NeoPBX server with API tokens?")
	}
	return body.Data, res, nil
}

// runLogin checks a token against the server and saves it with the
// address.
func runLogin(_ *Table, args []string, env *Env) int {
	o, ok, code := metaOptions(env, args, "login")
	if !ok {
		return code
	}
	if len(o.positional) > 0 {
		fmt.Fprintln(env.Stderr, "neopbx: login takes no token as an argument (it would stay in your shell history). Pipe it in or paste it when asked.")
		return ExitUsage
	}
	if o.url == "" && env.Getenv(EnvURL) == "" {
		fmt.Fprintln(env.Stderr, "neopbx: login needs --url, the server's address, like https://pbx.example.com")
		return ExitUsage
	}
	token := o.token
	if token == "" && o.tokenFile != "" {
		data, err := os.ReadFile(o.tokenFile)
		if err != nil {
			fmt.Fprintln(env.Stderr, "neopbx:", err)
			return ExitConfig
		}
		token = string(data)
	}
	if token == "" {
		if env.isTerminal(env.Stdin) && env.ReadSecret != nil {
			fmt.Fprint(env.Stderr, "Paste the API token (it is not shown): ")
			t, err := env.ReadSecret()
			fmt.Fprintln(env.Stderr)
			if err != nil {
				fmt.Fprintln(env.Stderr, "neopbx:", err)
				return ExitUsage
			}
			token = t
		} else {
			line, _ := bufio.NewReader(env.Stdin).ReadString('\n')
			token = line
		}
	}
	token = strings.TrimSpace(token)
	if token == "" {
		fmt.Fprintln(env.Stderr, "neopbx: no token given")
		return ExitUsage
	}
	o.token = token
	// The config file is written, not read: the address and token are given
	path, err := env.configPath(o.config)
	if err != nil {
		fmt.Fprintln(env.Stderr, "neopbx:", err)
		return ExitConfig
	}
	if _, err := loadConfig(path); err != nil {
		fmt.Fprintln(env.Stderr, "neopbx:", err)
		return ExitConfig
	}
	if o.url == "" {
		o.url = env.Getenv(EnvURL)
	}
	c, err := connect(o, env, true)
	if err != nil {
		return reportConnError(env, err)
	}
	info, res, err := currentToken(c)
	if err != nil {
		return reportConnError(env, err)
	}
	if info == nil {
		return show(env, nil, &options{}, res)
	}
	cfg := &Config{URL: c.url, Token: token, CACert: o.caCert, AllowHTTP: o.allowHTTP}
	if o.insecure {
		fmt.Fprintln(env.Stderr, "neopbx: --insecure is not saved: pass it to each command, or save the server's certificate and use --ca-cert FILE")
	}
	if err := saveConfig(path, cfg); err != nil {
		fmt.Fprintln(env.Stderr, "neopbx: save the config:", err)
		return ExitConfig
	}
	fmt.Fprintf(env.Stdout, "Signed in to %s as %s (%s) with the token %q (%s).\nSaved in %s.\n",
		c.url, visible(info.Account.Username), visible(info.roles()), visible(info.APIToken.Name), visible(info.hint()), path)
	return ExitOK
}

// runLogout forgets the saved token, and with --revoke revokes it first.
func runLogout(_ *Table, args []string, env *Env) int {
	revoke := false
	var rest []string
	for _, a := range args {
		if a == "--revoke" {
			revoke = true
			continue
		}
		rest = append(rest, a)
	}
	o, ok, code := metaOptions(env, rest, "logout")
	if !ok {
		return code
	}
	path, err := env.configPath(o.config)
	if err != nil {
		fmt.Fprintln(env.Stderr, "neopbx:", err)
		return ExitConfig
	}
	cfg, err := loadConfig(path)
	if err != nil {
		fmt.Fprintln(env.Stderr, "neopbx:", err)
		return ExitConfig
	}
	if cfg.Token == "" {
		fmt.Fprintln(env.Stdout, "No token is saved.")
		return ExitOK
	}
	if revoke {
		// The saved token, at the address it was saved for: NEOPBX_URL and
		// NEOPBX_TOKEN name another server's token, which is not the one
		// this forgets
		caCert := o.caCert
		if caCert == "" {
			caCert = cfg.CACert
		}
		c, err := connect(&options{url: cfg.URL, token: cfg.Token, timeout: o.timeout, insecure: o.insecure, caCert: caCert, allowHTTP: o.allowHTTP || cfg.AllowHTTP}, env, true)
		if err != nil {
			return reportConnError(env, err)
		}
		info, res, err := currentToken(c)
		if err != nil {
			return reportConnError(env, err)
		}
		if info == nil {
			return show(env, nil, &options{}, res)
		}
		res, err = c.do(context.Background(), request{method: "DELETE", path: tokenPath + url.PathEscape(info.APIToken.ID)})
		if err != nil {
			return reportConnError(env, err)
		}
		if !res.ok() {
			return show(env, nil, &options{}, res)
		}
		fmt.Fprintf(env.Stdout, "Revoked the token %q on %s.\n", visible(info.APIToken.Name), c.url)
	}
	cfg.Token = ""
	if err := saveConfig(path, cfg); err != nil {
		fmt.Fprintln(env.Stderr, "neopbx:", err)
		return ExitConfig
	}
	fmt.Fprintf(env.Stdout, "Forgot the token saved in %s.\n", path)
	return ExitOK
}

// runWhoami shows the account and token in use.
func runWhoami(_ *Table, args []string, env *Env) int {
	o, ok, code := metaOptions(env, args, "whoami")
	if !ok {
		return code
	}
	c, err := connect(o, env, true)
	if err != nil {
		return reportConnError(env, err)
	}
	info, res, err := currentToken(c)
	if err != nil {
		return reportConnError(env, err)
	}
	if info == nil {
		return show(env, nil, o, res)
	}
	if o.json {
		writeJSON(env.Stdout, res.body)
		return ExitOK
	}
	access := "read and write"
	if info.APIToken.ReadOnly {
		access = "read only"
	}
	if info.APIToken.Full {
		access += ", follows the account"
	} else {
		access += ", limited to the token's permissions"
	}
	perms := "none"
	if len(info.Permissions) > 0 {
		perms = visible(strings.Join(info.Permissions, ", "))
	}
	fmt.Fprintf(env.Stdout, "Server:      %s\nAccount:     %s (%s)\nToken:       %s (%s), from %s\nAccess:      %s\nExpires:     %s\nPermissions: %s\n",
		c.url, visible(info.Account.Username), visible(info.roles()), visible(info.APIToken.Name), visible(info.hint()), c.tokenSource,
		access, printerOf(env).cell("expires_at", info.APIToken.ExpiresAt, 0), perms)
	return ExitOK
}

// runConfig shows where the settings come from, never the token.
func runConfig(_ *Table, args []string, env *Env) int {
	if len(args) > 0 && (args[0] == "show" || args[0] == "path") {
		args = args[1:]
	}
	o, ok, code := metaOptions(env, args, "config")
	if !ok {
		return code
	}
	path, err := env.configPath(o.config)
	if err != nil {
		fmt.Fprintln(env.Stderr, "neopbx:", err)
		return ExitConfig
	}
	cfg, loadErr := loadConfig(path)
	if cfg == nil {
		cfg = &Config{}
	}
	out := map[string]any{"config_file": path}
	if loadErr != nil {
		out["config_error"] = loadErr.Error()
	}
	urlSource := "config file"
	switch {
	case o.url != "":
		out["url"], urlSource = o.url, "--url"
	case env.Getenv(EnvURL) != "":
		out["url"], urlSource = env.Getenv(EnvURL), EnvURL
	default:
		out["url"] = cfg.URL
	}
	out["url_from"] = urlSource
	hint, source := "", ""
	switch {
	case o.token != "":
		hint, source = tokenHint(o.token), "--token"
	case o.tokenFile != "":
		hint, source = "(in "+o.tokenFile+")", "--token-file"
	case env.Getenv(EnvToken) != "":
		hint, source = tokenHint(env.Getenv(EnvToken)), EnvToken
	case cfg.Token != "":
		hint, source = tokenHint(cfg.Token), "config file, for "+cfg.URL
	}
	out["token"], out["token_from"] = hint, source
	if o.json {
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Fprintln(env.Stdout, string(b))
	} else {
		keys := make([]string, 0, len(out))
		for k := range out {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(env.Stdout, "%s: %s\n", k, printerOf(env).cell(k, out[k], 0))
		}
	}
	if loadErr != nil {
		return ExitConfig
	}
	return ExitOK
}

// tokenHint shows a token (npt_<id>_<secret>) as npt_<id>_…, never its
// secret.
func tokenHint(token string) string {
	rest, ok := strings.CutPrefix(strings.TrimSpace(token), TokenPrefix)
	id, secret, found := strings.Cut(rest, "_")
	if !ok || !found || id == "" || len(secret) < 16 {
		return "(not a NeoPBX token)"
	}
	return TokenPrefix + visible(id) + "_…"
}

// runAPI sends any request.
func runAPI(_ *Table, args []string, env *Env) int {
	o, ok, code := metaOptions(env, args, "api")
	if !ok {
		return code
	}
	if len(o.positional) != 2 {
		writeMetaHelp(env.Stderr, "api")
		return ExitUsage
	}
	method := strings.ToUpper(o.positional[0])
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE":
	default:
		fmt.Fprintf(env.Stderr, "neopbx: %q is no method; use GET, POST, PUT, PATCH or DELETE\n", o.positional[0])
		return ExitUsage
	}
	path := o.positional[1]
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.Contains(path, "://") {
		fmt.Fprintln(env.Stderr, "neopbx: give the path on the server, like /api/health")
		return ExitUsage
	}
	if o.limit > 0 || o.offset > 0 || o.all {
		fmt.Fprintln(env.Stderr, "neopbx: api takes the list's limit and offset as -q limit=N -q offset=N")
		return ExitUsage
	}
	cmd := &Command{Name: "api call", Route: method + " " + path}
	noArgs := *o
	noArgs.positional = nil
	req, err := buildRequest(&Command{Name: "api call", Route: method + " /"}, &noArgs, env.Stdin)
	if err != nil {
		return reportConnError(env, err)
	}
	if p, q, found := strings.Cut(path, "?"); found {
		path = p
		extra, err := url.ParseQuery(q)
		if err != nil {
			fmt.Fprintln(env.Stderr, "neopbx: the query of the path is not valid")
			return ExitUsage
		}
		for k, vs := range extra {
			for _, v := range vs {
				req.query.Add(k, v)
			}
		}
	}
	req.path = path
	if method == "GET" && req.body != nil {
		fmt.Fprintln(env.Stderr, "neopbx: a GET sends no body: give its options with -q key=value")
		return ExitUsage
	}
	c, err := connect(o, env, false)
	if err != nil {
		return reportConnError(env, err)
	}
	req.save = o.output
	res, err := c.do(context.Background(), req)
	if err != nil {
		return reportConnError(env, err)
	}
	return show(env, cmd, o, res)
}

// runLocal runs a command of the server binary.
func runLocal(_ *Table, args []string, env *Env) int {
	names := make([]string, 0, len(env.Local))
	for n := range env.Local {
		names = append(names, n)
	}
	sort.Strings(names)
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		w := env.Stdout
		if len(args) == 0 {
			w = env.Stderr
		}
		writeLines(w, "Commands of the server binary. They run on this machine, read the server's own files and settings, and need no token.",
			"", "Usage:", "  neopbx local <command> [arguments]", "", "Commands:")
		for _, n := range names {
			fmt.Fprintf(w, "  %s\n", env.Local[n].Usage)
		}
		if len(args) == 0 {
			return ExitUsage
		}
		return ExitOK
	}
	cmd, ok := env.Local[args[0]]
	if !ok {
		fmt.Fprintf(env.Stderr, "neopbx: no local command %q.%s Run neopbx local for the list.\n", args[0], suggest(args[0], names))
		return ExitUsage
	}
	return cmd.Run(args[1:], env.Stdin, env.Stdout, env.Stderr)
}
