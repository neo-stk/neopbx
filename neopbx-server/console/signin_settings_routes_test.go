package console

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// The sign-in settings' stores, found from where the settings live, so a
// new function that writes them is found without changing this test: a
// function that names one of the settings' server_config keys and writes
// server_config, itself or through a function it calls, or one that writes
// the tables of single sign-on providers and backup targets. sessionKeys
// are the settings only a stepped-up session changes (SessionOnly).
//
// Every write of server_config goes through the store's functions
// (configWriters), and only the owner of a provider table writes it with
// SQL (tableOwners), so a key is always a name in the function that calls
// the store and the test can read it. A key taken from a request's body,
// built at run time or kept in a variable is not seen; no route does that
// today, and a settings import would have to be declared by hand.
var (
	signInKeys  = regexp.MustCompile(`^(ldap\.directory|mail\.smtp|apps\.associations|server\.public_host|mailtemplates\.)`)
	sessionKeys = regexp.MustCompile(`^(server\.public_url|auth\.tokens_change_sign_in)$`)
	// written finds the table an SQL statement writes, quoted or not
	written      = regexp.MustCompile("(?is)\\b(?:INSERT\\s+(?:OR\\s+\\w+\\s+)?INTO|UPDATE|DELETE\\s+FROM|REPLACE\\s+INTO|MERGE\\s+INTO|TRUNCATE(?:\\s+TABLE)?)\\s+(?:ONLY\\s+)?[\"`\\[]?(\\w+)")
	signInTables = map[string]bool{"oidc_providers": true, "backup_targets": true}
	// holderWrite finds SQL that changes who holds a system role or what
	// a role holds: an account's system role or status, an account
	// deleted, a role's permissions or panel access (P151c, P151d)
	// holderSignIn finds SQL that changes how one signs in as an account:
	// its mail address, a password link (P151d). A route that reaches it
	// may be declared with AreaRoles; it must, for an account with a
	// system role, which the route's tests hold.
	holderSignIn = regexp.MustCompile("(?is)\\bUPDATE\\s+[\"`]?accounts[\"`]?\\s+SET\\s+email\\s*=|\\bINSERT\\s+INTO\\s+[\"`]?password_links\\b")
	holderWrite  = regexp.MustCompile("(?is)\\bUPDATE\\s+[\"`]?accounts[\"`]?\\s+SET\\b.*\\b(system_role|status)\\s*=|\\bDELETE\\s+FROM\\s+[\"`]?accounts\\b|\\b(INSERT\\s+INTO|UPDATE|DELETE\\s+FROM)\\s+[\"`]?(role_permissions|panel_access)\\b")
)

// configWriters are the store's functions that write server_config.
var configWriters = []string{
	modulePath + "/console/store.PutConfig", modulePath + "/console/store.AddConfig",
	modulePath + "/console/store.SwapConfig", modulePath + "/console/store.DropConfig",
	modulePath + "/console/store.DropConfigIf",
	modulePath + "/console/store.PutConfigProved", modulePath + "/console/store.AddConfigProved",
	modulePath + "/console/store.SwapConfigProved", modulePath + "/console/store.DropConfigProved",
	"(*" + modulePath + "/console/store.DB).SetConfig", "(*" + modulePath + "/console/store.DB).DeleteConfig",
}

// tableOwners are the only packages whose SQL writes these tables.
var tableOwners = map[string][]string{
	"server_config":  {modulePath + "/console/store"},
	"oidc_providers": {modulePath + "/console/identity"},
	"oidc_sign_ins":  {modulePath + "/console/identity"},
	"backup_targets": {modulePath + "/backup", modulePath + "/cmd/devseed"},
}

// notRunning are routes the code adds that the test server does not run,
// each with why.
var notRunning = map[string]string{
	"GET /metrics": "added only when the server has a metrics token",
}

// connectionTests connect with these settings: the directory's bind, a
// mail sent at once through the settings given, a backup target's listing.
var connectionTests = []string{
	modulePath + "/auth/ldap.Test",
	"(*" + modulePath + "/console/mail.Service).SendNow",
	"(*" + modulePath + "/backup.Service).TestTarget",
}

// stateOnly write a store's state, not a setting: what the server notes
// about a provider or a target as it works.
var stateOnly = map[string]string{
	"(*" + modulePath + "/backup.Service).noteUpload":                 "the last upload's result of a backup target",
	"(*" + modulePath + "/console/identity.Service).noteAuthTime":     "when a provider's sign-in last answered",
	"(*" + modulePath + "/console/identity.Service).noteRefreshToken": "whether a provider's last sign-in brought a refresh token",
}

// mappedRoles give the system role that the declared directory or single
// sign-on settings map a person's groups to, as the person signs in.
var mappedRoles = map[string]string{
	modulePath + "/console/identity.apply": "a sign-in gives the role the directory's or provider's group mapping names",
}

// controller is the declaration's own handler: a call of an
// http.Handler reaches it in the graph, and its notice to the owners sends
// mail, but it is no store. The walk does not go into it.
var controller = map[string]bool{
	"(*" + modulePath + "/console/signinsettings.declared).ServeHTTP": true,
	"(*" + modulePath + "/console/signinsettings.change).apply":       true,
}

// declarationCalls work only under a declaration of the route.
var declarationCalls = []string{
	modulePath + "/console/signinsettings.Change",
	modulePath + "/console/signinsettings.ChangeTellingFirst",
	modulePath + "/console/signinsettings.ChangeRoles",
	modulePath + "/console/signinsettings.ProofOf",
}

// undeclared touch these stores and need no declaration.
var undeclared = map[string]string{
	"POST /api/setup":          "makes the first owner and its settings, only while the server has no account",
	"POST /api/backup-targets": "a new target is never a standby's: target ids are never used again",
	"POST /api/roles":          "a new role has no holders; giving it to an account is declared",
	"DELETE /api/roles/{key}":  "a role with holders is not deleted (role_in_use)",
}

// Every route that writes or tests a sign-in setting declares it where it
// is registered, so that one piece of code applies the server setting for
// tokens, the step-up and the owners' notice (decision P151b). The test
// finds what each registered route can reach in the code, and fails for a
// route that reaches these settings' stores without a declaration, and for
// a declaration on a route that reaches none.
func TestEveryRouteThatTouchesASignInSettingDeclaresIt(t *testing.T) {
	g := loadCodeGraph(t)
	s := newServer(t, storetest.Migrated(t), nil)
	running := map[string]bool{}
	declared, areas := map[string]string{}, map[string]string{}
	for _, rt := range s.srv.Deps().Router.Routes() {
		key := rt.Method + " " + rt.Path
		running[key] = true
		if rt.SignInKind != "" {
			declared[key], areas[key] = rt.SignInKind, rt.SignInSetting
		}
	}

	regs, unknown := g.registrations()
	for _, at := range unknown {
		// kit.Router's own Get, Post, ... pass their method on
		if !strings.Contains(at, "/console/kit/router.go:") {
			t.Errorf("a route is added with a method or path the test cannot read: %s", at)
		}
	}
	found := map[string]registration{}
	for _, r := range regs {
		found[r.method+" "+r.path] = r
		// a handler kept in a variable or a mounted ServeMux names no
		// function the test can follow
		if len(r.handler) == 0 {
			t.Errorf("the route %s %s is added with a handler that names no function (%s): pass the method or a function that returns the handler",
				r.method, r.path, r.at)
		}
	}
	for key := range running {
		if _, ok := found[key]; !ok {
			t.Errorf("the route %s runs, but the test does not find where it is added", key)
		}
	}
	for key, r := range found {
		if !running[key] && notRunning[key] == "" {
			t.Errorf("the route %s is added (%s), but the test server does not run it: run it there, or name it in notRunning with why", key, r.at)
		}
	}
	for key, why := range notRunning {
		if _, ok := found[key]; !ok || running[key] {
			t.Errorf("%s is listed as added but not run (%s), but it is not added or it runs", key, why)
		}
	}

	// SQL that writes the settings table or a provider table outside its
	// owner, which the test could not read the keys of
	fns := make([]string, 0, len(g.strings))
	for fn := range g.strings {
		fns = append(fns, fn)
	}
	sort.Strings(fns)
	for _, fn := range fns {
		for _, s := range g.strings[fn] {
			for _, m := range written.FindAllStringSubmatch(s, -1) {
				owners, ok := tableOwners[strings.ToLower(m[1])]
				if ok && !slices.Contains(owners, g.pkg[fn]) {
					t.Errorf("%s writes %s with SQL of its own: use the store's functions (store.PutConfig and the like) or the owner's (%s)",
						strings.ReplaceAll(fn, modulePath+"/", ""), m[1], strings.Join(owners, ", "))
				}
			}
		}
	}

	// The stores
	direct := func(fn string, is func(string) bool) bool {
		if is(fn) {
			return true
		}
		for c := range g.calls[fn] {
			if is(c) {
				return true
			}
		}
		return false
	}
	holds := func(re *regexp.Regexp) func(string) bool { return func(fn string) bool { return g.holds(fn, re) } }
	for _, fn := range configWriters {
		if _, ok := g.calls[fn]; !ok {
			t.Errorf("the store's %s is gone", fn)
		}
	}
	writesConfig := func(fn string) bool {
		return slices.Contains(configWriters, fn) || direct(fn, func(c string) bool { return slices.Contains(configWriters, c) })
	}
	writesTable := func(fn string) bool {
		for _, s := range g.strings[fn] {
			for _, m := range written.FindAllStringSubmatch(s, -1) {
				if signInTables[strings.ToLower(m[1])] {
					return true
				}
			}
		}
		return false
	}
	writes, sessionWrites := map[string]bool{}, map[string]bool{}
	holders, signIns := map[string]bool{}, map[string]bool{}
	for fn := range g.calls {
		if g.holds(fn, holderWrite) && mappedRoles[fn] == "" {
			holders[fn] = true
		}
		// Any write of an account's sign-in, state or role that the
		// stores take proof for (signin_proof_test.go)
		if g.holds(fn, holderSignIn) || proofWrite(g.strings[fn]) != "" {
			signIns[fn] = true
		}
		if (direct(fn, holds(signInKeys)) && direct(fn, writesConfig)) || writesTable(fn) {
			writes[fn] = true
		}
		if direct(fn, holds(sessionKeys)) && direct(fn, writesConfig) {
			sessionWrites[fn] = true
		}
	}
	for fn, why := range mappedRoles {
		if !g.holds(fn, holderWrite) {
			t.Errorf("%s is listed as giving a mapped role (%s), but changes no system role", fn, why)
		}
	}
	for fn, why := range stateOnly {
		if !writes[fn] {
			t.Errorf("%s is listed as writing state only (%s), but writes no sign-in setting's store", fn, why)
		}
		delete(writes, fn)
	}
	tests := map[string]bool{}
	for _, fn := range connectionTests {
		if _, ok := g.calls[fn]; !ok {
			t.Errorf("the connection test %s is gone", fn)
		}
		tests[fn] = true
	}

	keys := make([]string, 0, len(running))
	for key := range running {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		r, ok := found[key]
		if !ok {
			continue
		}
		from := g.reach(r.handler, controller)
		var wrote, tested, session, held []string
		signIn := false
		for fn := range from {
			if holders[fn] {
				held = append(held, trail(from, fn))
			}
			signIn = signIn || signIns[fn]
			if writes[fn] {
				wrote = append(wrote, trail(from, fn))
			}
			if sessionWrites[fn] {
				session = append(session, trail(from, fn))
			}
			if tests[fn] {
				tested = append(tested, trail(from, fn))
			}
		}
		sort.Strings(wrote)
		sort.Strings(tested)
		sort.Strings(session)
		sort.Strings(held)
		kind := declared[key]
		// A route that asks for the declaration's proof or its change
		// declares it: without, the proof is the zero value and the
		// route refuses every write
		var asks []string
		for _, fn := range declarationCalls {
			if _, ok := from[fn]; ok {
				asks = append(asks, trail(from, fn))
			}
		}
		sort.Strings(asks)
		if len(asks) > 0 && kind == "" && undeclared[key] == "" {
			t.Errorf("%s asks for the proof or the change of a declaration it does not make (signinsettings.Changes or ChangesPart where it is registered):\n  %s",
				key, strings.Join(asks, "\n  "))
		}
		switch {
		case undeclared[key] != "":
			if kind != "" || len(wrote)+len(tested)+len(session)+len(held) == 0 {
				t.Errorf("%s is listed as needing no declaration (%s), but it is declared or touches no store", key, undeclared[key])
			}
		case len(held) > 0 && (kind != signinsettings.KindPart || areas[key] != signinsettings.AreaRoles):
			t.Errorf("%s changes who holds a system role, or what one holds, without declaring it (signinsettings.ChangesPart with AreaRoles where it is registered):\n  %s",
				key, strings.Join(held, "\n  "))
		case areas[key] == signinsettings.AreaRoles && len(held) == 0 && !signIn:
			t.Errorf("%s is declared as changing system roles, but reaches none of their stores", key)
		case areas[key] == signinsettings.AreaRoles && len(wrote)+len(tested)+len(session) > 0:
			t.Errorf("%s changes system roles and a sign-in setting: split the route", key)
		case areas[key] == signinsettings.AreaRoles:
		case len(session) > 0 && kind != signinsettings.KindSessionOnly:
			t.Errorf("%s writes the console address or the setting for tokens without declaring it (signinsettings.SessionOnly where it is registered):\n  %s",
				key, strings.Join(session, "\n  "))
		case kind == signinsettings.KindSessionOnly && len(session) == 0:
			t.Errorf("%s is declared as session-only, but writes neither the console address nor the setting for tokens", key)
		case kind == signinsettings.KindSessionOnly && len(wrote)+len(tested) > 0:
			t.Errorf("%s is declared as session-only, but also touches a sign-in setting: declare that instead", key)
		case len(wrote) > 0 && kind != signinsettings.KindChanges && kind != signinsettings.KindPart:
			t.Errorf("%s writes a sign-in setting without declaring it (signinsettings.Changes or ChangesPart where it is registered):\n  %s",
				key, strings.Join(wrote, "\n  "))
		case len(wrote) == 0 && len(tested) > 0 && kind != signinsettings.KindTests:
			t.Errorf("%s tests a sign-in setting's connection without declaring it (signinsettings.Tests where it is registered):\n  %s",
				key, strings.Join(tested, "\n  "))
		case kind == signinsettings.KindTests && len(tested) == 0:
			t.Errorf("%s is declared as a test of a sign-in setting, but reaches no connection test", key)
		case (kind == signinsettings.KindChanges || kind == signinsettings.KindPart) && len(wrote) == 0:
			t.Errorf("%s is declared as changing a sign-in setting, but reaches none of their stores", key)
		}
	}
	for key := range undeclared {
		if !running[key] {
			t.Errorf("%s is listed as needing no declaration, but no such route runs", key)
		}
	}
	if !slices.Contains(keys, "POST /api/settings/ldap/test") || declared["POST /api/settings/ldap/test"] != signinsettings.KindTests {
		t.Error("the directory test is not declared as a test")
	}
	if declared["PATCH /api/settings/accounts"] != signinsettings.KindSessionOnly {
		t.Error("the accounts settings, with the console address and the setting for tokens, are not declared as session-only")
	}
}
