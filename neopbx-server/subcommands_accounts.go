package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"io"
	"os"
	"os/user"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/allowfrom"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/firstowner"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The local commands of the sign-in part (this file sorts after
// subcommands.go, whose init makes the table). They run on the server
// machine with the server's settings and need no sign-in: whoever can run
// them can read the database anyway.

func init() {
	subcommands["reset-password"] = subcommand{
		usage:   "reset-password USERNAME [--password-stdin] [--remove-second-factor] [--sign-in-here]   set a new password and end the account's sessions; --sign-in-here also for an owner who signs in through a provider or the directory: they sign in with the password here from then on",
		run:     runResetPassword,
		asOwner: true,
	}
	subcommands["forget-directory-entry"] = subcommand{
		usage:   "forget-directory-entry USERNAME [--dn DN | --release]   give a directory account the entry its person has now (after the entry moved), or let a disabled account's entry go",
		run:     runForgetDirectoryEntry,
		asOwner: true,
	}
	subcommands["console-allow-from"] = subcommand{
		usage:   "console-allow-from show | clear   show or clear the console's network allow list",
		run:     runConsoleAllowFrom,
		asOwner: true,
	}
}

// localStore opens and migrates the database the settings name.
func localStore(ctx context.Context, stderr io.Writer) (*store.DB, bool) {
	db, _, ok := localStoreAndConfig(ctx, stderr)
	return db, ok
}

// localStoreAndConfig is localStore with the configuration it read.
func localStoreAndConfig(ctx context.Context, stderr io.Writer) (*store.DB, *config.Config, bool) {
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return nil, nil, false
	}
	db, err := openStore(ctx, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return nil, nil, false
	}
	if _, err := db.Migrate(ctx); err != nil {
		db.Close()
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return nil, nil, false
	}
	return db, cfg, true
}

// localActor is who the audit log names for a local command: $USER, or
// the user the process runs as where $USER is not set (docker exec -u).
func localActor() auditlog.Actor {
	name := os.Getenv("USER")
	if name == "" {
		if u, err := user.Current(); err == nil {
			name = u.Username
		}
	}
	if name == "" {
		name = "local"
	}
	return auditlog.Actor{Name: name, Via: auditlog.ViaLocal}
}

// runResetPassword is "reset-password": a new password for a local
// account, from standard input or made up and printed. The account's
// sessions end, its failed sign-ins are forgotten, and with
// --remove-second-factor its second factor is turned off. With
// --sign-in-here an owner of a provider or the directory signs in with that
// password here from then on (identity.SignInHere).
func runResetPassword(args []string, stdout, stderr io.Writer) int {
	return resetPassword(args, os.Stdin, stdout, stderr)
}

func resetPassword(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("reset-password", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fromStdin := fs.Bool("password-stdin", false, "read the new password from standard input")
	dropFactor := fs.Bool("remove-second-factor", false, "turn the account's second factor off")
	signInHere := fs.Bool("sign-in-here", false, "make an owner of a provider or the directory sign in with a password here")
	var username string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		username, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil || username == "" || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["reset-password"].usage)
		return exitUsage
	}
	password := ""
	if *fromStdin {
		line, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			fmt.Fprintf(stderr, "neopbx-server: read the password: %v\n", err)
			return exitFailed
		}
		password = strings.TrimRight(line, "\r\n")
		if err := auth.CheckNewPassword(password); err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
			return exitFailed
		}
	} else {
		var err error
		if password, err = auth.RandomPassword(20); err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
			return exitFailed
		}
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, cfg, ok := localStoreAndConfig(ctx, stderr)
	if !ok {
		return exitFailed
	}
	defer db.Close()
	a, found, err := authn.FindAccount(ctx, db, username)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	if !found {
		fmt.Fprintf(stderr, "neopbx-server: there is no account %q\n", authn.NormalizeUsername(username))
		return exitFailed
	}
	elsewhere := a.IdentitySource != authn.SourceLocal
	through := "the directory"
	if a.IdentitySource == authn.SourceOIDC {
		if through = lifecycle.ProviderName(ctx, db, a.IdentityProviderID); through == "" {
			through = "a provider"
		}
	}
	if elsewhere && a.SystemRole != auth.RoleOwner {
		fmt.Fprintf(stderr, "neopbx-server: %s signs in through %s and has no password here. An owner can change that on the person's page in the console.\n", a.Username, through)
		return exitFailed
	}
	if elsewhere && !*signInHere {
		fmt.Fprintf(stderr, "neopbx-server: %s signs in through %s and has no password here. To let this owner sign in with a password here from now on, add --sign-in-here.\n", a.Username, through)
		return exitSignInHere
	}
	now := time.Now()
	var ended lifecycle.Ended
	forget := func(context.Context) {}
	err = db.InTx(ctx, func(tx *store.Tx) error {
		if elsewhere {
			var err error
			if ended, err = identity.SignInHere(ctx, tx, signinproof.Server(signinproof.CommandLine), a, localActor(), now); err != nil {
				return err
			}
		}
		if err := authn.SetPassword(ctx, tx, signinproof.Server(signinproof.CommandLine), a.ID, hash, now); err != nil {
			return err
		}
		if err := lifecycle.EndAccess(ctx, tx, signinproof.Server(signinproof.CommandLine), a.ID); err != nil {
			return err
		}
		forget = firstowner.Forget(db, cfg.DataDir, localActor(), a.ID, a.Username)
		// The wrong codes of its second factor too
		if _, err := tx.Exec(ctx, `DELETE FROM sign_in_attempts WHERE username = ? AND success <> 1`, a.Username); err != nil {
			return err
		}
		if *dropFactor {
			if err := authn.ProvedFor(ctx, tx, signinproof.Server(signinproof.CommandLine), a.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE accounts SET second_factor = '', totp_secret = '', totp_pending_secret = '', recovery_codes = '' WHERE id = ?`, a.ID); err != nil {
				return err
			}
		}
		return auditlog.WriteForAccount(ctx, tx, localActor(), a.ID, auditlog.Entry{Action: "account.password_reset_locally", TargetType: "account",
			TargetID: fmt.Sprint(a.ID), Details: map[string]any{"username": a.Username, "second_factor_removed": *dropFactor}})
	})
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	forget(ctx)
	if elsewhere {
		fmt.Fprintf(stdout, "%s signs in with a password here from now on, no longer through %s.\n", a.Username, through)
		if ended.Passkeys+ended.Tokens+ended.AppSessions+ended.Invitations > 0 {
			fmt.Fprintf(stdout, "Also ended: %s, %s, %s, %s.\n", count(ended.Passkeys, "passkey"), count(ended.Tokens, "API token"),
				count(ended.AppSessions, "app sign-in"), count(ended.Invitations, "open app invitation"))
		}
		if ended.SecondFactor {
			fmt.Fprintln(stdout, "The second factor was a passkey, so it is off. Set one up again after signing in.")
		}
	}
	if *fromStdin {
		fmt.Fprintf(stdout, "The password of %s is set and its sessions have ended.\n", a.Username)
	} else {
		fmt.Fprintf(stdout, "The new password of %s is: %s\nIts sessions have ended. Change the password after signing in.\n", a.Username, password)
	}
	if a.Status != "active" {
		fmt.Fprintf(stdout, "The account is disabled; enable it in the console to sign in.\n")
	}
	return exitOK
}

// runConsoleAllowFrom is "console-allow-from show" and "console-allow-from
// clear", the way back in for an admin the allow list locked out. A
// running server reads the change within seconds.
func runConsoleAllowFrom(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || (args[0] != "show" && args[0] != "clear") {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["console-allow-from"].usage)
		return exitUsage
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, ok := localStore(ctx, stderr)
	if !ok {
		return exitFailed
	}
	defer db.Close()
	value, _, err := db.GetConfig(ctx, allowfrom.Key)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	if args[0] == "show" {
		if value == "" {
			fmt.Fprintln(stdout, "The console takes requests from every address.")
		} else {
			fmt.Fprintf(stdout, "The console takes requests only from: %s\n", value)
		}
		return exitOK
	}
	err = db.InTx(ctx, func(tx *store.Tx) error {
		if err := store.DropConfig(ctx, tx, allowfrom.Key); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, localActor(), auditlog.Entry{Action: "settings.allow_from_cleared", TargetType: "settings",
			TargetID: "accounts", Details: map[string]any{"was": value}})
	})
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	fmt.Fprintln(stdout, "The allow list is cleared: the console takes requests from every address again.")
	return exitOK
}

// count is "1 passkey" or "2 passkeys".
func count(n int64, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.FormatInt(n, 10) + " " + noun + "s"
}

// runForgetDirectoryEntry is "forget-directory-entry": a directory account
// keeps the DN of the entry it was made for, and a sign-in of another
// entry with the same name is refused. When the person's entry moved to
// another DN, this gives the account the new entry: the one --dn names,
// or, without it, the one entry the directory has for the account's name.
// With more than one such entry it refuses and lists them, so no sign-in
// ever takes the account by its name (identity.BindEntry). The new entry
// may be another person, so every credential of the account ends.
func runForgetDirectoryEntry(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("forget-directory-entry", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dn := fs.String("dn", "", "the DN of the person's entry now")
	releaseEntry := fs.Bool("release", false, "let a disabled account's entry go, so the person whose entry is there now can sign in")
	var username string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		username, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil || username == "" || fs.NArg() != 0 || (*releaseEntry && *dn != "") {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["forget-directory-entry"].usage)
		return exitUsage
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	db, ok := localStore(ctx, stderr)
	if !ok {
		return exitFailed
	}
	defer db.Close()
	if *releaseEntry {
		return releaseDirectoryEntry(ctx, db, username, stdout, stderr)
	}
	secret, err := cfg.LoadSecret()
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	sealer, err := auth.NewSealer(secret)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	r, err := identity.BindEntry(ctx, db, signinproof.Server(signinproof.CommandLine), sealer, username, *dn, localActor(), time.Now())
	var refusal *identity.EntryRefusal
	switch {
	case err == nil && r.Unchanged:
		fmt.Fprintf(stdout, "%s belongs to %s already.\n", r.Username, r.New)
		return exitOK
	case err == nil:
		// Another entry may be another person: what signed in to the
		// account before is gone, and the command says what
		fmt.Fprintf(stdout, "%s now belongs to %s (was %s).\n", r.Username, r.New, r.Old)
		factor := "no second factor"
		if r.Ended.SecondFactor {
			factor = "the second factor"
		}
		fmt.Fprintf(stdout, "Ended, as the entry may be another person's: %s, %s, %s, %s, %s.\n", count(r.Ended.Sessions, "session"),
			count(r.Ended.AppSessions, "app session"), count(r.Ended.Tokens, "API token"), count(r.Ended.Passkeys, "passkey"), factor)
		if r.Ended.VoicemailPIN || r.Ended.HotDeskPIN {
			fmt.Fprintln(stdout, "The PINs of the account's extension for voicemail and shared phones were reset.")
		}
		if len(r.Ended.Phones) > 0 {
			fmt.Fprintf(stdout, "These phones keep their own sign-in; set them up again if they are not the person's: %s.\n",
				lifecycle.PhoneNames(r.Ended.Phones))
		}
		fmt.Fprintln(stdout, "The person signs in with their directory password and sets up passkeys, a second factor and API tokens again.")
		return exitOK
	case errors.Is(err, authn.ErrNoAccount):
		fmt.Fprintf(stderr, "neopbx-server: there is no account %q\n", authn.NormalizeUsername(username))
	case errors.Is(err, identity.ErrNotDirectoryAccount):
		fmt.Fprintf(stderr, "neopbx-server: %s does not sign in through the directory\n", r.Username)
	case errors.As(err, &refusal) && errors.Is(err, identity.ErrSeveralEntries):
		fmt.Fprintf(stderr, "neopbx-server: the directory has %d entries that would sign in as %s:\n", len(refusal.DNs), r.Username)
		for _, d := range refusal.DNs {
			fmt.Fprintf(stderr, "  %s\n", d)
		}
		fmt.Fprintln(stderr, "Name the person's entry: neopbx-server forget-directory-entry "+r.Username+" --dn DN")
	case errors.As(err, &refusal) && errors.Is(err, identity.ErrEntryOfAnotherName):
		fmt.Fprintf(stderr, "neopbx-server: that entry signs in as %s, not %s\n", refusal.Name, r.Username)
	case errors.As(err, &refusal) && errors.Is(err, identity.ErrEntryTaken):
		fmt.Fprintf(stderr, "neopbx-server: that entry belongs to the account %s\n", refusal.Name)
	case errors.Is(err, identity.ErrNoEntry) && *dn != "":
		fmt.Fprintf(stderr, "neopbx-server: the directory has no entry %s that its user filter finds\n", *dn)
	case errors.Is(err, identity.ErrNoEntry):
		fmt.Fprintf(stderr, "neopbx-server: the directory has no entry that signs in as %s\n", r.Username)
	default:
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
	}
	return exitFailed
}

// releaseDirectoryEntry is "forget-directory-entry --release": a disabled
// directory account lets its entry go, so the person whose entry is at
// that DN now (one whose entry moved there) signs in and takes it.
func releaseDirectoryEntry(ctx context.Context, db *store.DB, username string, stdout, stderr io.Writer) int {
	r, err := identity.ReleaseEntry(ctx, db, signinproof.Server(signinproof.CommandLine), username, localActor(), time.Now())
	switch {
	case err == nil:
		fmt.Fprintf(stdout, "%s let go of %s. The person whose entry is there now can sign in; %s stays disabled.\n", r.Username, r.DN, r.Username)
		return exitOK
	case errors.Is(err, authn.ErrNoAccount):
		fmt.Fprintf(stderr, "neopbx-server: there is no account %q\n", authn.NormalizeUsername(username))
	case errors.Is(err, identity.ErrNotDirectoryAccount):
		fmt.Fprintf(stderr, "neopbx-server: %s does not sign in through the directory\n", authn.NormalizeUsername(username))
	case errors.Is(err, identity.ErrNotDisabled):
		fmt.Fprintf(stderr, "neopbx-server: %s is not disabled; only a disabled account lets its entry go\n", authn.NormalizeUsername(username))
	default:
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
	}
	return exitFailed
}
