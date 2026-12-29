package console

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// GET /api/tokens/current describes the token a request is signed with:
// the token, its account and what the request may use now. A browser
// session has no token.
func TestTheCurrentTokenDescribesItself(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := s.department(owner, "Sales")
		s.addUser(owner, "mia", dept, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.90")
		made := mia.do("POST", "/api/tokens", map[string]any{
			"name": "reader", "permissions": []string{"account.view", "department.view"}, "read_only": true,
		}).want(t, 201, "scoped token").data()
		item := made["item"].(map[string]any)

		c := s.client("192.0.2.91")
		c.bearer = made["token"].(string)
		a := c.do("GET", "/api/tokens/current", nil).want(t, 200, "current")
		tok := a.data()["api_token"].(map[string]any)
		if tok["id"] != item["id"] || tok["name"] != "reader" || tok["read_only"] != true || tok["full"] != false {
			t.Errorf("api_token: %v", tok)
		}
		account := a.data()["account"].(map[string]any)
		if account["username"] != "mia" {
			t.Errorf("account: %v", account)
		}
		ms, _ := account["memberships"].([]any)
		if len(ms) != 1 || ms[0].(map[string]any)["role"] != "manager" || ms[0].(map[string]any)["department_name"] != "Sales" {
			t.Errorf("memberships: %v", account["memberships"])
		}
		if _, leaked := account["password_hash"]; leaked {
			t.Error("the account view holds the password hash")
		}
		// The scoped token's set, not the manager's many permissions
		if got, want := a.data()["permissions"], []any{"account.view", "department.view"}; !reflect.DeepEqual(got, want) {
			t.Errorf("permissions %v, want %v", got, want)
		}
		// The creator loses department.view: the token loses it too
		owner.do("PUT", "/api/departments/"+dept+"/members/"+item["user_id"].(string), map[string]any{"role": "user"}).want(t, 200, "demote")
		if got := c.do("GET", "/api/tokens/current", nil).want(t, 200, "after the demotion").data()["permissions"]; !reflect.DeepEqual(got, []any{}) {
			t.Errorf("permissions after the creator lost them: %v", got)
		}

		if a := owner.do("GET", "/api/tokens/current", nil); a.status != 404 || a.code() != "no_token" {
			t.Errorf("a browser session: %d %s", a.status, a.raw)
		}
		if a := s.client("192.0.2.92").do("GET", "/api/tokens/current", nil); a.status != 401 {
			t.Errorf("signed out: %d %s", a.status, a.raw)
		}
	})
}

// A token revokes itself, a read-only one too; it revokes the other
// tokens of its account only when it carries token.create.
func TestATokenRevokesItself(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		s.addUser(owner, "mia", dept, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.93")
		newToken := func(body map[string]any) (*client, string) {
			d := mia.do("POST", "/api/tokens", body).want(t, 201, "token").data()
			c := s.client("192.0.2.94")
			c.bearer = d["token"].(string)
			return c, d["item"].(map[string]any)["id"].(string)
		}
		ro, roID := newToken(map[string]any{"name": "ro", "full": true, "read_only": true})
		scoped, scopedID := newToken(map[string]any{"name": "scoped", "permissions": []string{"account.view"}})
		full, fullID := newToken(map[string]any{"name": "full", "full": true})

		if a := scoped.do("DELETE", "/api/tokens/"+fullID, nil); a.status != 404 {
			t.Errorf("a token without token.create revokes a sibling: %d %s", a.status, a.raw)
		}
		if a := ro.do("DELETE", "/api/tokens/"+fullID, nil); a.status != 403 || a.code() != "token_read_only" {
			t.Errorf("a read-only token revokes a sibling: %d %s", a.status, a.raw)
		}
		ro.do("DELETE", "/api/tokens/"+roID, nil).want(t, 200, "a read-only token revokes itself")
		if a := ro.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("the revoked read-only token: %d", a.status)
		}
		scoped.do("DELETE", "/api/tokens/"+scopedID, nil).want(t, 200, "a scoped token revokes itself")
		if a := scoped.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("the revoked scoped token: %d", a.status)
		}
		_, otherID := newToken(map[string]any{"name": "other", "full": true})
		full.do("DELETE", "/api/tokens/"+otherID, nil).want(t, 200, "a full token with token.create revokes a sibling")
		var entries int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'token.revoked'`).Scan(&entries); err != nil {
			t.Fatal(err)
		}
		if entries != 3 {
			t.Errorf("%d token.revoked entries, want 3", entries)
		}
	})
}

// An account that lost token.create still lists and revokes its own
// tokens (#89), and still cannot make new ones or touch other accounts'.
func TestOwnTokensStayManageableWithoutTokenCreate(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		mid := s.addUser(owner, "mia", dept, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.95")
		id := mia.do("POST", "/api/tokens", map[string]any{"name": "old", "full": true}).want(t, 201, "token").data()["item"].(map[string]any)["id"].(string)
		ownerTok := owner.do("POST", "/api/tokens", map[string]any{"name": "owner's", "full": true}).want(t, 201, "owner token").data()["item"].(map[string]any)["id"].(string)
		owner.do("PUT", "/api/departments/"+dept+"/members/"+mid, map[string]any{"role": "user"}).want(t, 200, "demote")

		items := mia.do("GET", "/api/tokens", nil).want(t, 200, "list without token.create").items()
		if len(items) != 1 || items[0].(map[string]any)["id"] != id {
			t.Errorf("own tokens: %v", items)
		}
		if a := mia.do("GET", "/api/tokens?all=1", nil); a.status != 403 {
			t.Errorf("everyone's tokens without token.manage: %d", a.status)
		}
		if a := mia.do("POST", "/api/tokens", map[string]any{"name": "new", "full": true}); a.status != 403 {
			t.Errorf("a new token without token.create: %d", a.status)
		}
		if a := mia.do("DELETE", "/api/tokens/"+ownerTok, nil); a.status != 404 {
			t.Errorf("another account's token: %d", a.status)
		}
		mia.do("DELETE", "/api/tokens/"+id, nil).want(t, 200, "revoke without token.create")
		if got := mia.do("GET", "/api/tokens", nil).items()[0].(map[string]any)["revoked_at"]; got == nil {
			t.Error("the token was not revoked")
		}
		// The owner sees everyone's with all=true as well as all=1
		if n := len(owner.do("GET", "/api/tokens?all=true", nil).want(t, 200, "all=true").items()); n != 2 {
			t.Errorf("all=true listed %d tokens, want 2", n)
		}
	})
}

// A token without token.create lists only itself, as it revokes only
// itself, and "sign in as" reaches the viewed account's tokens only when
// that account holds token.create (#118). Accounts of two departments, and
// of two companies in multi-company mode, never see each other's tokens.
func TestATokenListsOnlyItselfWithoutTokenCreate(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		miaID := s.addUser(owner, "mia", sales, "manager")
		s.addUser(owner, "noah", support, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.150")
		noah := s.login("noah", "noah-password", "192.0.2.151")
		newToken := func(by *client, body map[string]any) (*client, string) {
			d := by.do("POST", "/api/tokens", body).want(t, 201, "token").data()
			c := s.client("192.0.2.152")
			c.bearer = d["token"].(string)
			return c, d["item"].(map[string]any)["id"].(string)
		}
		scoped, scopedID := newToken(mia, map[string]any{"name": "journal", "permissions": []string{"call.view"}})
		ro, roID := newToken(mia, map[string]any{"name": "reader", "permissions": []string{"account.view"}, "read_only": true})
		full, _ := newToken(mia, map[string]any{"name": "full", "full": true})
		newToken(noah, map[string]any{"name": "noah's", "full": true})
		ids := func(c *client, stage string) []string {
			t.Helper()
			var out []string
			for _, it := range c.do("GET", "/api/tokens", nil).want(t, 200, stage).items() {
				out = append(out, it.(map[string]any)["id"].(string))
			}
			return out
		}

		check := func(stage string) {
			t.Helper()
			if got := ids(scoped, stage+": scoped"); !reflect.DeepEqual(got, []string{scopedID}) {
				t.Errorf("%s: the scoped token lists %v, want only itself", stage, got)
			}
			if got := ids(ro, stage+": read-only"); !reflect.DeepEqual(got, []string{roID}) {
				t.Errorf("%s: the read-only token lists %v, want only itself", stage, got)
			}
			if a := scoped.do("GET", "/api/tokens?offset=1", nil).want(t, 200, stage+": second page"); len(a.items()) != 0 || a.data()["total"] != float64(1) {
				t.Errorf("%s: the second page of the scoped token: %s", stage, a.raw)
			}
			if a := scoped.do("GET", "/api/tokens?all=1", nil); a.status != 403 {
				t.Errorf("%s: everyone's tokens through a scoped token: %d %s", stage, a.status, a.raw)
			}
			// token.create lists the account's tokens, never Noah's.
			if got := ids(full, stage+": full"); len(got) != 3 {
				t.Errorf("%s: the full token lists %v, want Mia's three", stage, got)
			}
			if got := ids(mia, stage+": mia's session"); len(got) != 3 {
				t.Errorf("%s: Mia's session lists %v, want her three", stage, got)
			}
		}
		check("one company")
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		check("two companies")
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "0"); err != nil {
			t.Fatal(err)
		}

		// The owner signs in as Mia, a manager with token.create: her tokens.
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": miaID, "reason": "Ticket 42"}).want(t, 200, "sign in as mia")
		owner.headers["X-NeoPBX-Viewing-As"] = "1"
		if got := ids(owner, "as mia"); len(got) != 3 {
			t.Errorf("signed in as Mia the owner lists %v, want her three", got)
		}
		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop")
		delete(owner.headers, "X-NeoPBX-Viewing-As")

		// Mia becomes a user, without token.create: signed in as her, the
		// owner neither lists nor revokes her tokens, while she still does.
		owner.do("PUT", "/api/departments/"+sales+"/members/"+miaID, map[string]any{"role": "user"}).want(t, 200, "demote")
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": miaID, "reason": "Ticket 43"}).want(t, 200, "sign in as mia again")
		owner.headers["X-NeoPBX-Viewing-As"] = "1"
		if a := owner.do("GET", "/api/tokens", nil); a.status != 403 {
			t.Errorf("signed in as Mia without token.create the owner lists: %d %s", a.status, a.raw)
		}
		if a := owner.do("DELETE", "/api/tokens/"+scopedID, nil); a.status != 404 {
			t.Errorf("signed in as Mia without token.create the owner revokes: %d %s", a.status, a.raw)
		}
		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop")
		delete(owner.headers, "X-NeoPBX-Viewing-As")
		if got := ids(mia, "mia without token.create"); len(got) != 3 {
			t.Errorf("Mia without token.create lists %v, want her three (#89)", got)
		}
		mia.do("DELETE", "/api/tokens/"+scopedID, nil).want(t, 200, "mia revokes her own")
	})
}

// Making an API token takes a step-up of the last minutes. The token goes on
// working after them.
func TestMakingAnAPITokenAsksForAStepUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.ownStepUp = true
		body := map[string]any{"name": "script", "full": true}
		if a := owner.do("POST", "/api/tokens", body); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		script := s.client("192.0.2.97")
		script.bearer = owner.do("POST", "/api/tokens", body).want(t, 201, "after the step-up").data()["token"].(string)
		s.clock.Add(authn.StepUpWindow + time.Second)
		if a := owner.do("POST", "/api/tokens", body); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("once the step-up is over: %d %s", a.status, a.raw)
		}
		script.do("GET", "/api/users", nil).want(t, 200, "the token goes on")
		if n := len(owner.do("GET", "/api/tokens", nil).want(t, 200, "tokens").items()); n != 1 {
			t.Errorf("%d tokens, want 1", n)
		}
	})
}
