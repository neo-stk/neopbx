package console

import (
	"net/http"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/internal/fakeoidc"
)

// The e-mail address a provider sends: it follows the provider at each
// sign-in only when the provider says it is verified, and only a verified
// address links a local account.

func TestProviderAddressReplacesTheAccountsOnlyWhenVerified(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		c := s.client("192.0.2.120")
		providerSignIn(t, c, p, id, mira)
		if me := c.do("GET", "/api/me", nil).want(t, 200, "me").data(); me["email"] != "mira.novak@fernhill.test" {
			t.Fatalf("first sign-in: %v", me["email"])
		}
		// The provider lets Mira type any address and says it is not verified
		unverified := mira
		unverified.Email, unverified.EmailVerified = "mira@elsewhere.test", false
		c = s.client("192.0.2.121")
		if a := providerSignIn(t, c, p, id, unverified); a.status != http.StatusFound || a.header.Get("Location") != "/users" {
			t.Fatalf("sign-in with an unverified address: %d %s", a.status, a.header.Get("Location"))
		}
		if me := c.do("GET", "/api/me", nil).want(t, 200, "me").data(); me["email"] != "mira.novak@fernhill.test" {
			t.Errorf("an unverified address replaced the account's: %v", me["email"])
		}
		// A verified new address follows the provider
		moved := mira
		moved.Email = "mira.novak@fernhill-it.test"
		c = s.client("192.0.2.122")
		providerSignIn(t, c, p, id, moved)
		if me := c.do("GET", "/api/me", nil).want(t, 200, "me").data(); me["email"] != "mira.novak@fernhill-it.test" {
			t.Errorf("a verified address did not follow the provider: %v", me["email"])
		}
	})
}

// A userinfo answer that names another address without email_verified
// does not borrow the ID token's verified flag, so it links nothing.
func TestUserinfoAddressWithoutItsOwnVerificationLinksNoAccount(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		dept := defaultDepartment(t, owner)
		p := idp(t, s)
		id := addProvider(t, owner, p, map[string]any{"auto_provision": false, "link_by_email": true})
		victim := s.addUser(owner, "sam", dept, "user")
		owner.do("PATCH", "/api/users/"+victim, map[string]any{"email": fakeoidc.OtherEmail}).want(t, 200, "email")
		p.SpoilNext(fakeoidc.UserinfoOtherEmail)
		c := s.client("192.0.2.125")
		if a := providerSignIn(t, c, p, id, ben); a.header.Get("Location") != "/login?error=no_account" || c.cookies["neopbx.sid"] != nil {
			t.Fatalf("an unverified userinfo address linked an account: %d %s", a.status, a.header.Get("Location"))
		}
		if v := owner.do("GET", "/api/users/"+victim, nil).want(t, 200, "victim").data(); v["identity_source"] != "local" {
			t.Errorf("the local account was linked: %v", v["identity_source"])
		}
	})
}

// With the address read from another claim, email_verified (which speaks
// of the email claim) verifies it only when it is that address.
func TestAnAddressFromAnotherClaimIsVerifiedOnlyWhenItIsTheEmailClaim(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		dept := defaultDepartment(t, owner)
		p := idp(t, s)
		id := addProvider(t, owner, p, map[string]any{"auto_provision": false, "link_by_email": true, "claim_email": "preferred_username"})
		victim := s.addUser(owner, "sam", dept, "user")
		owner.do("PATCH", "/api/users/"+victim, map[string]any{"email": "sam.vogel@fernhill.test"}).want(t, 200, "email")
		// Someone whose provider name is Sam's address, with an own verified address
		chooser := fakeoidc.Person{Subject: "sub-chooser", Username: "sam.vogel@fernhill.test", Email: "chooser@fernhill.test",
			EmailVerified: true, Name: "Chooser"}
		c := s.client("192.0.2.126")
		if a := providerSignIn(t, c, p, id, chooser); a.header.Get("Location") != "/login?error=no_account" || c.cookies["neopbx.sid"] != nil {
			t.Fatalf("an address from another claim linked an account: %d %s", a.status, a.header.Get("Location"))
		}
		// Where the claim holds the verified address, it links
		sam := fakeoidc.Person{Subject: "sub-sam", Username: "sam.vogel@fernhill.test", Email: "sam.vogel@fernhill.test",
			EmailVerified: true, Name: "Sam Vogel"}
		c = s.client("192.0.2.127")
		providerSignIn(t, c, p, id, sam)
		if me := c.do("GET", "/api/me", nil).want(t, 200, "linked").data(); me["id"] != victim || me["identity_source"] != "oidc" {
			t.Errorf("the verified address did not link: %v", me)
		}
	})
}
