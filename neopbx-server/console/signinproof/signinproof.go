// Package signinproof holds the value a write of a sign-in setting needs
// (decision P151d). The sign-in settings are those of P148 (providers, the
// directory, the mail server and texts, the apps' sign-in settings, the
// certificate's host name, a standby's backup target), the console address
// and the setting for tokens, and everything about an account that holds a
// system role: how one signs in as it, its state, its role and its panel
// access, and what a system role or panel access grants.
//
// The functions that write these take a Proof, and refuse the zero value.
// A Proof comes from two places only:
//
//   - the one check of a request, in package signinsettings, which mints
//     it once the request passed the rules: a browser session's step-up,
//     a token only with the server's setting on and the owners told;
//   - Server, for a write the server makes on its own behalf, with a kind
//     from the list in server.go, each with its reason. A test holds each
//     kind to the packages listed for it.
//
// Whatever route, command, import, sync or job calls these functions, they
// do not write without a Proof. A restore does not go through them: it puts
// a whole backup's database back (kind Restore), and its routes hold it to
// a signed-in person after the step-up or the server's own command. A
// person's own proof (AreaOwnAccount) covers their own account's sign-in
// alone.
package signinproof

import (
	"errors"
	"sync/atomic"
)

// Proof says that a write of a sign-in setting passed the check. Its zero
// value proves nothing.
type Proof struct{ c *claim }

type claim struct {
	area    string // the check's area, or "" for a server kind
	server  string // the server kind's name, or "" for a request
	account int64  // for AreaOwnAccount, the one account it is about
}

// AreaOwnAccount is the area of a proof a person holds for their own
// account (signinsettings.Own): it is good for their own account's own
// sign-in alone (RequireOwnSignIn), never for a role, a membership, panel
// access, the account's state, an account made or a setting (decision
// P151e).
const AreaOwnAccount = "own_account"

// ErrNoProof is the answer of a write of a sign-in setting without a Proof.
var ErrNoProof = errors.New("signinproof: this write changes a sign-in setting and did not pass the sign-in settings check")

// Valid reports whether the proof was made by the check or is a server kind.
func (p Proof) Valid() bool { return p.c != nil }

// Area is the check's area the proof was made for, "" for a server kind.
func (p Proof) Area() string {
	if p.c == nil {
		return ""
	}
	return p.c.area
}

// ServerKind is the server kind's name, "" for a proof of a request.
func (p Proof) ServerKind() string {
	if p.c == nil {
		return ""
	}
	return p.c.server
}

// ByHolder reports whether the proof is the account holder's own word on
// their address: the confirmation through the link mailed to it, or the
// first owner setting the server up (decision P151e).
func (p Proof) ByHolder() bool {
	return p.c != nil && (p.c.server == EmailConfirmation.name || p.c.server == FirstRun.name)
}

// Require is nil for a proof of the check or a server kind, and ErrNoProof
// otherwise. A person's own proof is no proof here.
func Require(p Proof) error {
	if !p.Valid() || p.c.area == AreaOwnAccount {
		return ErrNoProof
	}
	return nil
}

// RequireFor is Require for a write about one account: its role, its
// memberships, its state, how others may sign in as it. A person's own
// proof is no proof here, also for their own account.
func RequireFor(p Proof, account int64) error {
	return Require(p)
}

// RequireOwnSignIn is RequireFor for a write of how one signs in as the
// account (its address, password, second factor and passkeys) and of its
// own sign-ins and devices ending: it also takes the proof a person holds
// for their own account, for that account alone.
func RequireOwnSignIn(p Proof, account int64) error {
	if !p.Valid() || (p.c.area == AreaOwnAccount && p.c.account != account) {
		return ErrNoProof
	}
	return nil
}

var handed atomic.Bool

// Minter hands the check its way to make proofs. It works once: package
// signinsettings takes it when it starts, and any later call panics, so no
// other code can make a proof of a request.
func Minter() func(area string, account int64) Proof {
	if !handed.CompareAndSwap(false, true) {
		panic("signinproof: the minter was taken already")
	}
	return func(area string, account int64) Proof {
		return Proof{c: &claim{area: area, account: account}}
	}
}

// The server_config keys of sign-in settings: the directory, the mail
// server, the apps' sign-in settings, the certificate's host name, the mail
// texts (every key under mailtemplates.), the console address and the
// setting for tokens.
var (
	guardedKeys     = []string{"ldap.directory", "mail.smtp", "apps.associations", "server.public_host", "server.public_url", "auth.tokens_change_sign_in"}
	guardedPrefixes = []string{"mailtemplates."}
)

// GuardedKey reports whether key is a sign-in setting's key in server_config.
func GuardedKey(key string) bool {
	for _, k := range guardedKeys {
		if key == k {
			return true
		}
	}
	for _, p := range guardedPrefixes {
		if len(key) > len(p) && key[:len(p)] == p {
			return true
		}
	}
	return false
}
