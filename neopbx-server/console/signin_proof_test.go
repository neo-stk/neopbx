package console

import (
	"go/ast"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// Decision P151d: every write of a sign-in setting takes a proof that only
// the sign-in settings check (or a named server kind) makes. This test
// finds the writes from their SQL, not from a list of routes:
//
//   - every function of the module whose SQL writes one of these tables, or
//     one of the accounts' columns below, must check a proof itself: call
//     signinproof.Require or RequireFor directly, or one of the module's
//     functions that do (authn.ProvedFor, the store's guard of
//     server_config). The few writes of state only are listed with their
//     reason;
//   - a function whose only check is the one that takes a person's own
//     proof (signinproof.RequireOwnSignIn, access.ProvedForOwnSignIn)
//     writes nothing but how one signs in as an account and its sign-ins
//     ending: never a role, a membership, panel access, the account's
//     state, an account made or removed, or a setting (decision P151e);
//   - signinproof.Minter is called by package signinsettings alone;
//   - each server kind is named only in the packages listed for it;
//   - signinproof.ForTest and authn.WithPrincipal are named in no file but
//     tests: a principal comes only from authn's middleware, since a
//     person's own proof rests on it.
//
// The SQL is read from the string literals and constants a function holds,
// so a new function, a new package or a write through any route, command,
// job or import is found without changing the test.
var (
	// proofTables are written only after a proof check
	proofTables = regexp.MustCompile("(?is)\\b(?:INSERT\\s+(?:OR\\s+\\w+\\s+)?INTO|UPDATE|DELETE\\s+FROM|REPLACE\\s+INTO)\\s+[\"`]?(server_config|oidc_providers|backup_targets|memberships|panel_access|role_permissions|custom_roles|passkeys|password_links|app_invitations)\\b")
	// accountRows are a new account or one removed
	accountRows = regexp.MustCompile("(?is)\\b(?:INSERT\\s+INTO|DELETE\\s+FROM)\\s+[\"`]?accounts\\b")
	// confirmations are an address waiting for its holder's link
	confirmations = regexp.MustCompile("(?is)\\bINSERT\\s+INTO\\s+[\"`]?email_confirmations\\b")
	// endsSessions end an account's browser or app sign-ins
	endsSessions = regexp.MustCompile("(?is)\\bDELETE\\s+FROM\\s+[\"`]?(sessions|app_sessions)\\b")
	// accountUpdate is an UPDATE of accounts, with what it sets
	accountUpdate = regexp.MustCompile("(?is)\\bUPDATE\\s+[\"`]?accounts[\"`]?\\s+SET\\b(.*?)(?:\\bWHERE\\b|$)")
	setColumn     = regexp.MustCompile(`(?i)\b(\w+)\s*=`)
)

// proofColumns are the accounts' columns of signing in, state and role:
// address, password, second factor, state, system role, the sign-in
// method (provider or directory entry) and the app sign-ins' version.
var proofColumns = []string{"email", "email_confirmed", "email_confirmed_by_holder", "password_hash", "password_changed_at", "second_factor",
	"totp_secret", "totp_pending_secret", "recovery_codes", "status", "disabled_at", "system_role", "identity_source",
	"identity_provider_id", "external_id", "directory_entry_id", "directory_dn_key", "app_auth_version"}

// proofHelpers take a proof and check it; a writer may call one of them
// instead of signinproof itself.
var proofHelpers = []string{
	modulePath + "/console/store.guard",
	modulePath + "/console/access.ProvedFor",
	modulePath + "/console/access.ProvedForRole",
	modulePath + "/console/access.ProvedForSystemRole",
	modulePath + "/console/authn.ProvedFor",
	"(*" + modulePath + "/backup.Service).provedForStandby",
}

// ownHelpers also take a person's own proof, for their own account's sign-in
var ownHelpers = []string{
	modulePath + "/console/access.ProvedForOwnSignIn",
	modulePath + "/console/authn.ProvedForOwnSignIn",
}

// ownWrites are what a person's own proof may write: how one signs in as
// the account, and its own sign-ins and the ways in it opened ending.
var ownWrites = map[string]bool{
	"accounts.email": true, "accounts.email_confirmed": true, "accounts.email_confirmed_by_holder": true, "accounts.password_hash": true,
	"accounts.password_changed_at": true, "accounts.second_factor": true, "accounts.totp_secret": true,
	"accounts.totp_pending_secret": true, "accounts.recovery_codes": true, "accounts.app_auth_version": true,
	"table passkeys": true, "sign-ins ended (sessions)": true, "sign-ins ended (app_sessions)": true,
	"an address waiting for its link": true,
}

// stateWrites write state only, each with why.
var stateWrites = map[string]string{
	"(*" + modulePath + "/console/appsession.Store).create":              "a new app sign-in of the account itself replaces its install's earlier one",
	"(*" + modulePath + "/console/appsession.Store).Refresh":             "a refresh token used twice ends its own app sign-in",
	modulePath + "/console/access.UpdateCustomRole":                      "a custom role's name and description",
	modulePath + "/console/access.DeleteCustomRole":                      "a custom role nobody holds, with its rows",
	modulePath + "/console/invitations.Take":                             "an invitation made with proof used up by its holder",
	modulePath + "/console/invitations.SetMailed":                        "whether an invitation went out by mail",
	modulePath + "/console/invitations.Withdraw":                         "an invitation withdrawn: one way in less",
	modulePath + "/console/invitations.endOpen":                          "open invitations end when the account's sign-in changes",
	modulePath + "/console/invitations.logExpired":                       "expired invitations noted as such",
	"(*" + modulePath + "/console/routes/signin.handlers).useInvitation": "open password links end once an invitation set the password",
	modulePath + "/console/lifecycle.FirstSystemRole":                    "ways in others set up end when an account gets its first system role (P151e)",
	modulePath + "/console/passwordlinks.Use":                            "a link used up; what it sets takes its own proof",
	modulePath + "/console/passkeys.Rename":                              "a passkey's name",
	"(*" + modulePath + "/console/passkeys.Store).used":                  "a passkey's use count after a sign-in with it",
	"(*" + modulePath + "/console/session.Store).dropEnded":              "a session that has ended already: expired or idle too long",
	"(*" + modulePath + "/console/session.Store).EndEnding":              "a session whose person signed out already, during an emergency call: it touches no other one",
	"(*" + modulePath + "/console/session.Store).Create":                 "a new sign-in of the account itself pushes its oldest sessions past the limit out",
	"(*" + modulePath + "/backup.Service).noteUpload":                    "a target's last upload result",
	"(*" + modulePath + "/backup.Service).CreateTarget":                  "a new target, which no standby restores from yet",
	"(*" + modulePath + "/console/identity.Service).noteAuthTime":        "whether a provider's ID tokens carry auth_time",
	"(*" + modulePath + "/console/identity.Service).noteRefreshToken":    "whether a provider's last sign-in brought a refresh token",
	modulePath + "/console/access.CreateCustomRole":                      "a new role, which no account holds yet",
	modulePath + "/console/emailconfirm.Again":                           "the link again for the address the account has or waits for, set or asked for with proof",
}

// kindPackages are the packages that may name each server kind.
var kindPackages = map[string][]string{
	"FirstRun":          {modulePath + "/console/routes/signin"},
	"SignIn":            {modulePath + "/console/authn"},
	"SignOut":           {modulePath + "/console/routes/signin", modulePath + "/console/routes/appsignin"},
	"PasswordLink":      {modulePath + "/console/passwordlinks", modulePath + "/console/routes/signin", modulePath + "/console/routes/appsignin"},
	"EmailConfirmation": {modulePath + "/console/emailconfirm", modulePath + "/console/routes/signin"},
	"DirectorySync":     {modulePath + "/console/identity"},
	"ProviderSignIn":    {modulePath + "/console/identity"},
	"ProviderLogout":    {modulePath + "/console/identity"},
	"CommandLine":       {modulePath},
	"Restore":           {modulePath},
	"DevSeed":           {modulePath + "/cmd/devseed"},
	"OtherMailTexts":    {modulePath + "/mailtemplates"},
	"MailSender":        {modulePath + "/console/mail"},
}

func TestEveryWriteOfASignInSettingDemandsAProof(t *testing.T) {
	g := loadCodeGraph(t)
	proofPkg := modulePath + "/console/signinproof"
	require := map[string]bool{proofPkg + ".Require": true, proofPkg + ".RequireFor": true, proofPkg + ".RequireOwnSignIn": true}
	strict := map[string]bool{proofPkg + ".Require": true, proofPkg + ".RequireFor": true}
	strictCheckers := map[string]bool{}
	// checkers call Require or RequireFor themselves
	checkers := map[string]bool{}
	for fn, calls := range g.calls {
		if g.pkg[fn] == proofPkg {
			continue
		}
		for c := range calls {
			if require[c] {
				checkers[fn] = true
			}
			if strict[c] {
				strictCheckers[fn] = true
			}
		}
	}
	if len(checkers) < 5 {
		t.Fatalf("only %d functions check a proof: the graph is wrong", len(checkers))
	}

	for _, h := range append(slices.Clone(proofHelpers), ownHelpers...) {
		hands := false
		for _, o := range append(slices.Clone(proofHelpers), ownHelpers...) {
			hands = hands || (o != h && g.calls[h][o] && checkers[o])
		}
		if !checkers[h] && !hands {
			t.Errorf("%s is listed as checking a proof, but calls neither signinproof.Require, RequireFor nor a helper that does", h)
		}
	}
	var unchecked []string
	writers := 0
	for fn, calls := range g.calls {
		what := proofWrite(g.strings[fn])
		if what == "" || g.pkg[fn] == proofPkg {
			continue
		}
		writers++
		helped, ownOnly := false, false
		for _, h := range proofHelpers {
			helped = helped || calls[h]
		}
		if !helped && !strictCheckers[fn] {
			for _, h := range ownHelpers {
				ownOnly = ownOnly || calls[h]
			}
			ownOnly = ownOnly || checkers[fn]
		}
		if ownOnly && stateWrites[fn] == "" {
			for _, w := range proofWrites(g.strings[fn]) {
				if !ownWrites[w] {
					t.Errorf("%s checks only a person's own proof, which covers their own sign-in, and writes %s", fn, w)
				}
			}
		}
		if stateWrites[fn] != "" || checkers[fn] || helped || ownOnly {
			continue
		}
		unchecked = append(unchecked, fn+": "+what)
	}
	sort.Strings(unchecked)
	for _, u := range unchecked {
		t.Errorf("writes a sign-in setting without checking a proof (signinproof.Require, RequireFor or authn.ProvedFor): %s", u)
	}
	if writers < 40 {
		t.Errorf("found only %d writers of sign-in settings: the patterns are wrong", writers)
	}
	for fn, why := range stateWrites {
		if _, ok := g.calls[fn]; !ok || proofWrite(g.strings[fn]) == "" {
			t.Errorf("%s is listed as writing state only (%s), but it is gone or writes none of these", fn, why)
		}
	}

	// A check counts only where its error stops the write: returned, or
	// tested and returned on at once
	all := map[string]bool{}
	for c := range require {
		all[c] = true
	}
	for _, h := range append(slices.Clone(proofHelpers), ownHelpers...) {
		all[h] = true
	}
	for _, at := range g.droppedChecks(all, proofPkg) {
		t.Errorf("a proof check whose error does not stop what follows (return it, or test it and return at once): %s", at)
	}

	// A proof lives in a request or a call, never in a package variable,
	// where other code could take it up
	for path, pkg := range g.pkgs {
		if path == proofPkg {
			continue
		}
		for _, name := range pkg.Scope().Names() {
			if v, ok := pkg.Scope().Lookup(name).(*types.Var); ok && strings.TrimPrefix(v.Type().String(), "*") == proofPkg+".Proof" {
				t.Errorf("%s.%s is a package variable that holds a proof", path, name)
			}
		}
	}

	// Who mints, who names a server kind, who uses the test proof
	for fn, calls := range g.calls {
		pkg := g.pkg[fn]
		if calls[proofPkg+".Minter"] && pkg != modulePath+"/console/signinsettings" {
			t.Errorf("%s takes the minter; only package signinsettings may", fn)
		}
		if calls[proofPkg+".ForTest"] {
			t.Errorf("%s names signinproof.ForTest outside a test", fn)
		}
		if calls[modulePath+"/console/authn.WithPrincipal"] {
			t.Errorf("%s names authn.WithPrincipal outside a test", fn)
		}
		if calls[modulePath+"/console/signinsettings.LoseProofsForTest"] {
			t.Errorf("%s names signinsettings.LoseProofsForTest outside a test", fn)
		}
		for _, v := range g.varUses[fn] {
			if v.Pkg() == nil || v.Pkg().Path() != proofPkg || v.Type().String() != proofPkg+".Kind" {
				continue
			}
			allowed, known := kindPackages[v.Name()]
			if !known {
				if pkg != proofPkg {
					t.Errorf("%s names signinproof.%s, a kind this test does not list", fn, v.Name())
				}
				continue
			}
			if pkg != proofPkg && !slices.Contains(allowed, pkg) {
				t.Errorf("%s (package %s) names the server kind %s, which only %v may", fn, pkg, v.Name(), allowed)
			}
		}
	}
}

// proofWrite says what of these a function's SQL writes, "" for none.
func proofWrite(texts []string) string {
	if w := proofWrites(texts); len(w) > 0 {
		return w[0]
	}
	return ""
}

// proofWrites are all the writes of sign-in settings in the texts.
func proofWrites(texts []string) []string {
	var out []string
	for _, s := range texts {
		for _, m := range proofTables.FindAllStringSubmatch(s, -1) {
			out = append(out, "table "+m[1])
		}
		if accountRows.MatchString(s) {
			out = append(out, "an account added or removed")
		}
		if confirmations.MatchString(s) {
			out = append(out, "an address waiting for its link")
		}
		for _, m := range endsSessions.FindAllStringSubmatch(s, -1) {
			out = append(out, "sign-ins ended ("+m[1]+")")
		}
		for _, m := range accountUpdate.FindAllStringSubmatch(s, -1) {
			for _, c := range setColumn.FindAllStringSubmatch(m[1], -1) {
				if slices.Contains(proofColumns, strings.ToLower(c[1])) {
					out = append(out, "accounts."+strings.ToLower(c[1]))
				}
			}
		}
	}
	return out
}

// droppedChecks are the calls of the checkers whose error the calling
// function lets go: not returned, and not tested with a return at once
// (if err := check(); err != nil { return ... }, or err := check()
// followed by that if).
func (g *codeGraph) droppedChecks(checkers map[string]bool, skip string) []string {
	var out []string
	for path, files := range g.files {
		if path == skip {
			continue
		}
		info := g.infos[path]
		isCheck := func(e ast.Expr) bool {
			call, ok := ast.Unparen(e).(*ast.CallExpr)
			if !ok {
				return false
			}
			var id *ast.Ident
			switch f := ast.Unparen(call.Fun).(type) {
			case *ast.Ident:
				id = f
			case *ast.SelectorExpr:
				id = f.Sel
			}
			fn, ok := info.Uses[id].(*types.Func)
			return ok && checkers[fn.Origin().FullName()]
		}
		// returnsOn: the statement tests name != nil and returns in its body
		returnsOn := func(st ast.Stmt, name string) bool {
			is, ok := st.(*ast.IfStmt)
			if !ok {
				return false
			}
			b, ok := is.Cond.(*ast.BinaryExpr)
			if !ok || b.Op != token.NEQ {
				return false
			}
			x, ok := b.X.(*ast.Ident)
			if !ok || x.Name != name {
				return false
			}
			if y, ok := b.Y.(*ast.Ident); !ok || y.Name != "nil" {
				return false
			}
			for _, s := range is.Body.List {
				if _, ok := s.(*ast.ReturnStmt); ok {
					return true
				}
			}
			return false
		}
		for _, f := range files {
			ok := map[ast.Expr]bool{}
			ast.Inspect(f, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.ReturnStmt:
					for _, r := range n.Results {
						if isCheck(r) {
							ok[ast.Unparen(r)] = true
						}
					}
				case *ast.IfStmt:
					// if ... && check() == nil { write }
					for _, c := range conjuncts(n.Cond) {
						if b, isBin := c.(*ast.BinaryExpr); isBin && b.Op == token.EQL && isCheck(b.X) {
							if y, isID := b.Y.(*ast.Ident); isID && y.Name == "nil" {
								ok[ast.Unparen(b.X)] = true
							}
						}
					}
					if as, isAssign := n.Init.(*ast.AssignStmt); isAssign && len(as.Lhs) == 1 && len(as.Rhs) == 1 && isCheck(as.Rhs[0]) {
						if id, isID := as.Lhs[0].(*ast.Ident); isID && returnsOn(n, id.Name) {
							ok[ast.Unparen(as.Rhs[0])] = true
						}
					}
				case *ast.BlockStmt:
					for i, st := range n.List {
						as, isAssign := st.(*ast.AssignStmt)
						if !isAssign || len(as.Lhs) != 1 || len(as.Rhs) != 1 || !isCheck(as.Rhs[0]) || i+1 >= len(n.List) {
							continue
						}
						if id, isID := as.Lhs[0].(*ast.Ident); isID && id.Name != "_" && returnsOn(n.List[i+1], id.Name) {
							ok[ast.Unparen(as.Rhs[0])] = true
						}
					}
				}
				return true
			})
			ast.Inspect(f, func(n ast.Node) bool {
				if call, isCall := n.(*ast.CallExpr); isCall && isCheck(call) && !ok[call] {
					out = append(out, g.fset.Position(call.Pos()).String())
				}
				return true
			})
		}
	}
	sort.Strings(out)
	return out
}

// conjuncts are the operands of a chain of &&.
func conjuncts(e ast.Expr) []ast.Expr {
	if b, ok := ast.Unparen(e).(*ast.BinaryExpr); ok && b.Op == token.LAND {
		return append(conjuncts(b.X), conjuncts(b.Y)...)
	}
	return []ast.Expr{ast.Unparen(e)}
}
