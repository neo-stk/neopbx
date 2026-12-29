package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/admintoken"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/webui"
	"github.com/neodeskapp/neopbx/neopbx-server/mailtemplates"
)

// The local commands for API tokens. Tokens are otherwise made only in a
// browser session (POST /api/tokens is session-only), which a job that
// sets up a server over ssh does not have. docs/accounts.md has the rule:
// whoever can run these can read the server's database, the token is
// scoped to named permissions the account holds, it always ends, it goes
// into a file of mode 0600 and never to the terminal, and the audit log
// names the local user.

func init() {
	subcommands["api-token"] = subcommand{
		usage: "api-token create USERNAME --name NAME --permission P [--permission P ...] --expires-in DURATION --out FILE | api-token revoke ID   make a scoped API token into a file, or revoke one",
		run:   runAPIToken,
	}
}

func runAPIToken(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["api-token"].usage)
		return exitUsage
	}
	switch args[0] {
	case "create":
		return createAPIToken(args[1:], time.Now, stdout, stderr)
	case "revoke":
		return revokeAPIToken(args[1:], stdout, stderr)
	}
	fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["api-token"].usage)
	return exitUsage
}

// multiFlag is a flag that may be given more than once.
type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }

func (m *multiFlag) Set(v string) error {
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			*m = append(*m, p)
		}
	}
	return nil
}

// parseLifetime reads a duration such as 720h or 30d.
func parseLifetime(s string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("%q is no number of days", s)
		}
		// More does not fit into a duration, and is over every limit
		n = min(n, int(math.MaxInt64/(24*time.Hour)))
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%q is no duration such as 720h or 30d", s)
	}
	return d, nil
}

func createAPIToken(args []string, now func() time.Time, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("api-token create", flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "", "the token's name, as the console lists it")
	var perms multiFlag
	fs.Var(&perms, "permission", "a permission the token holds; repeat it or separate with commas")
	expiresIn := fs.String("expires-in", "", "how long the token works, such as 720h or 30d (at most 366d)")
	out := fs.String("out", "", "the file the token goes into, made with mode 0600")
	replace := fs.Bool("replace", false, "replace the file when it exists")
	readOnly := fs.Bool("read-only", false, "the token only reads")
	var username string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		username, args = args[0], args[1:]
	}
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "neopbx-server: "+format+"\n", a...)
		return exitFailed
	}
	if err := fs.Parse(args); err != nil || username == "" || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["api-token"].usage)
		return exitUsage
	}
	switch {
	case strings.TrimSpace(*name) == "":
		fmt.Fprintln(stderr, "neopbx-server: --name is required")
		return exitUsage
	case len(perms) == 0:
		fmt.Fprintln(stderr, "neopbx-server: name the token's permissions with --permission; a token made here never follows the whole account")
		return exitUsage
	case *expiresIn == "":
		fmt.Fprintln(stderr, "neopbx-server: --expires-in is required; a token made here always ends")
		return exitUsage
	case *out == "":
		fmt.Fprintln(stderr, "neopbx-server: --out is required; the token never goes to the terminal")
		return exitUsage
	}
	life, err := parseLifetime(*expiresIn)
	if err != nil {
		return fail("--expires-in: %v", err)
	}
	if life > admintoken.MaxLifetime {
		return fail("--expires-in: a token works at most %d days", int(admintoken.MaxLifetime.Hours()/24))
	}
	// Check the file's place before anything is made
	dir := filepath.Dir(*out)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return fail("--out: the folder %s does not exist", dir)
	}
	if _, err := os.Lstat(*out); err == nil && !*replace {
		return fail("--out: %s exists; give --replace to replace it", *out)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, ok := localStore(ctx, stderr)
	if !ok {
		return exitFailed
	}
	defer db.Close()
	a, found, err := authn.FindAccount(ctx, db, username)
	if err != nil {
		return fail("%v", err)
	}
	if !found {
		return fail("there is no account %q", authn.NormalizeUsername(username))
	}
	if a.Status != "active" {
		return fail("the account %s is disabled", a.Username)
	}
	g, err := access.Load(ctx, db, a.ID)
	if err != nil {
		return fail("%v", err)
	}
	holds := g.Permissions()
	var missing []string
	for _, p := range perms {
		if !g.Has(p) {
			missing = append(missing, p)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fail("%s does not hold %s, or there is no such permission (docs/accounts.md lists them)", a.Username, strings.Join(missing, ", "))
	}
	tokens := admintoken.NewStore(db, now)
	full, tok, err := tokens.Create(ctx, admintoken.New{
		AccountID: a.ID, Name: *name, Permissions: perms, ReadOnly: *readOnly,
		ExpiresAt: now().Add(life), Holds: holds,
	})
	if err != nil {
		return fail("%v", err)
	}
	// The token reaches the file before the audit entry is written; a
	// file that cannot be written revokes the token again.
	if err := writeSecretFile(*out, full+"\n", *replace); err != nil {
		_ = tokens.Revoke(ctx, tok.ID)
		return fail("--out: %v; the token is revoked", err)
	}
	err = db.InTx(ctx, func(tx *store.Tx) error {
		return auditlog.Write(ctx, tx, localActor(), auditlog.Entry{Action: "token.created_locally", TargetType: "token", TargetID: tok.ID,
			Details: map[string]any{"name": tok.Name, "account": a.Username, "permissions": tok.Permissions, "read_only": tok.ReadOnly,
				"expires_at": tok.ExpiresAt}})
	})
	if err != nil {
		_ = tokens.Revoke(ctx, tok.ID)
		_ = os.Remove(*out)
		return fail("the audit entry: %v; the token is revoked", err)
	}
	if err := queueLocalTokenNotice(ctx, db, a, tok.Name, now()); err != nil {
		fmt.Fprintln(stderr, "neopbx-server: the token was created but the notice could not be queued. Check the server's mail settings and notify the account owner.")
	}
	fmt.Fprintf(stdout, "Made the API token %s (%s) of %s, ending %s, into %s.\nIt holds: %s\n",
		tok.ID, tok.Name, a.Username, tok.ExpiresAt.Time.UTC().Format(time.RFC3339), *out, strings.Join(tok.Permissions, ", "))
	return exitOK
}

func queueLocalTokenNotice(ctx context.Context, db *store.DB, account authn.Account, name string, at time.Time) error {
	if account.Email == "" {
		return nil
	}
	saved, err := db.AllConfig(ctx)
	if err != nil || saved[pbxmail.SettingsKey] == "" {
		return err
	}
	cfg, err := config.Load(os.Getenv, saved)
	if err != nil {
		return err
	}
	secret, err := cfg.LoadSecret()
	if err != nil {
		return err
	}
	sealer, err := auth.NewSealer(secret)
	if err != nil {
		return err
	}
	files, err := static.Files(cfg.StaticDir)
	if err != nil {
		return err
	}
	bundle := i18n.New(static.Sub(files, "lang"))
	bundle.SetDefault(cfg.DefaultLanguage)
	if err := bundle.Load(); err != nil {
		return err
	}
	// The link leads to the console's base path, as the running server's do
	ui, err := webui.New(webui.Options{Dir: cfg.WebUIDir})
	if err != nil {
		return err
	}
	links := &kit.Deps{UIBase: ui.Base}
	sender := securitymail.Sender{Console: links.ConsoleURL, Mail: pbxmail.New(pbxmail.Options{Store: db, Sealer: sealer}), I18n: bundle,
		Zone: cfg.TimeZone, DefaultLanguage: func() string { return cfg.DefaultLanguage }}
	language := sender.Language(account)
	changed, err := mailtemplates.Changed(ctx, db, language)
	if err != nil {
		return err
	}
	bundle.SetOverrides(language, changed)
	_, err = sender.Queue(ctx, db, securitymail.Notice{Kind: securitymail.KindTokenCreated, Account: account,
		Name: name, At: at, BaseURL: cfg.PublicURL})
	return err
}

// writeSecretFile writes data into a new file of mode 0600. With replace,
// an existing file is replaced through a temporary file in the same
// folder, so the old one is never half written; without it, an existing
// file (or link) is refused.
func writeSecretFile(path, data string, replace bool) error {
	if !replace {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		if _, err := f.WriteString(data); err != nil {
			f.Close()
			os.Remove(path)
			return err
		}
		if err := f.Sync(); err != nil {
			f.Close()
			os.Remove(path)
			return err
		}
		return f.Close()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".token-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func revokeAPIToken(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["api-token"].usage)
		return exitUsage
	}
	id := args[0]
	if full, ok := strings.CutPrefix(id, admintoken.Prefix); ok {
		// A whole token was given: take only its public id, and say
		// nothing of the rest
		id, _, _ = strings.Cut(full, "_")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, ok := localStore(ctx, stderr)
	if !ok {
		return exitFailed
	}
	defer db.Close()
	tokens := admintoken.NewStore(db, nil)
	tok, found, err := tokens.Get(ctx, id)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	if !found {
		fmt.Fprintf(stderr, "neopbx-server: there is no token %q\n", id)
		return exitFailed
	}
	if err := tokens.Revoke(ctx, tok.ID); err != nil {
		if errors.Is(err, admintoken.ErrNotFound) {
			fmt.Fprintf(stdout, "The token %s was revoked already.\n", tok.ID)
			return exitOK
		}
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	err = db.InTx(ctx, func(tx *store.Tx) error {
		return auditlog.Write(ctx, tx, localActor(), auditlog.Entry{Action: "token.revoked_locally", TargetType: "token", TargetID: tok.ID,
			Details: map[string]any{"name": tok.Name, "account": tok.Username}})
	})
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: the audit entry: %v\n", err)
		return exitFailed
	}
	fmt.Fprintf(stdout, "Revoked the API token %s (%s) of %s.\n", tok.ID, tok.Name, tok.Username)
	return exitOK
}
