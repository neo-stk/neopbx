package console

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/access"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// One address is confirmed on one local account only: an admin's mark,
// the admin's new address and the mailed link never confirm it a second
// time, and the person behind the link does not learn whose account has
// it. Duplicates from before show on the Admin home and in People (#996).
func TestAnAddressIsConfirmedOnOneAccountOnly(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, owner, p, id, mails := confirmingServer(t, db, nil)
		dept := defaultDepartment(t, owner)
		miraID := s.addUser(owner, "mira", dept, "user")
		owner.do("PATCH", "/api/users/"+miraID, map[string]any{"email": mira.Email}).want(t, 200, "mira's address")
		eve := s.addUser(owner, "eve", dept, "user")

		// The admin sets the address on a second account: it stays
		// unconfirmed, and marking it confirmed is refused with the reason
		if u := owner.do("PATCH", "/api/users/"+eve, map[string]any{"email": strings.ToUpper(mira.Email)}).want(t, 200, "eve").data(); u["email_confirmed"] != false {
			t.Fatalf("an address confirmed on mira's account was confirmed on eve's: %v", u)
		}
		if a := owner.do("PATCH", "/api/users/"+eve, map[string]any{"email_confirmed": true}); a.status != http.StatusConflict ||
			a.code() != "email_confirmed_elsewhere" {
			t.Fatalf("mark as confirmed: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/users", map[string]any{"username": "eve2", "password": "eve2-password-1", "role": "user",
			"department_id": dept, "email": mira.Email}).want(t, 201, "new account").data(); a["user"].(map[string]any)["email_confirmed"] != false {
			t.Fatalf("a new account got the address confirmed: %v", a)
		}

		// Ben asks for mira's address by mail; Mira reads the mail and
		// presses Confirm: refused, without naming the account
		benID := s.addUser(owner, "ben", dept, "user")
		bc := s.login("ben", "ben-password", "192.0.2.200")
		bc.stepUp("ben-password")
		mails()
		bc.do("PATCH", "/api/me", map[string]any{"email": mira.Email}).want(t, 200, "ben asks")
		got := mails()
		if len(got) != 1 || !strings.Contains(got[0].text, "single sign-on") {
			t.Fatalf("the mail does not say what confirming allows: %+v", got)
		}
		token := confirmLinkInMail.FindStringSubmatch(got[0].text)[1]
		reader := s.client("198.51.100.201")
		reader.do("GET", "/api/auth/email-confirmations/"+token, nil).want(t, 200, "peek")
		a := reader.do("POST", "/api/auth/email-confirmations/"+token, nil)
		if a.status != http.StatusConflict || a.code() != "email_confirmed_elsewhere" || strings.Contains(string(a.raw), "mira") {
			t.Fatalf("confirm: %d %s", a.status, a.raw)
		}
		if a := reader.do("GET", "/api/auth/email-confirmations/"+token, nil); a.status != 404 {
			t.Errorf("the refused link still works: %d", a.status)
		}
		if me := bc.do("GET", "/api/me", nil).want(t, 200, "ben").data(); me["email"] != "" || me["email_pending"] != "" {
			t.Errorf("ben after the refusal: %v", me)
		}
		var refused int
		_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'profile.email_confirmation_refused' AND target_id = ?`,
			benID).Scan(&refused)
		if refused != 1 {
			t.Errorf("audit entries of the refusal: %d", refused)
		}

		// Mira's provider sign-in still links her account
		mc := s.client("192.0.2.202")
		providerSignIn(t, mc, p, id, mira)
		if me := mc.do("GET", "/api/me", nil).want(t, 200, "linked").data(); me["id"] != miraID {
			t.Fatalf("linked %v, want mira's account", me["id"])
		}

		// Two accounts with one confirmed address from before: the
		// Admin home says so and People lists both
		max := s.addUser(owner, "max", dept, "user")
		lea := s.addUser(owner, "lea", dept, "user")
		setEmail(t, db, "max", ben.Email)
		setEmail(t, db, "lea", strings.ToUpper(ben.Email))
		row := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["emails_duplicate"]
		if row == nil || row["count"] != float64(2) || row["href"] != "/admin/people?flag=email_duplicate" {
			t.Fatalf("home row %v", row)
		}
		if ids := peopleIDs(t, owner, "email_duplicate"); strings.Join(ids, ",") != strings.Join(sorted(max, lea), ",") {
			t.Errorf("People with a shared address: %v, want %s and %s", ids, max, lea)
		}
		owner.do("PATCH", "/api/users/"+lea, map[string]any{"email_confirmed": false}).want(t, 200, "lea's taken back")
		if row := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).data())["emails_duplicate"]; row != nil {
			t.Errorf("the row stayed: %v", row)
		}
	})
}

func sorted(ids ...string) []string {
	sort.Strings(ids)
	return ids
}

// peopleIDs lists the ids of People under an address filter, sorted.
func peopleIDs(t *testing.T, c *client, filter string) []string {
	t.Helper()
	var ids []string
	for _, it := range c.do("GET", "/api/people?flag="+filter, nil).want(t, 200, "people "+filter).items() {
		ids = append(ids, it.(map[string]any)["user"].(map[string]any)["id"].(string))
	}
	sort.Strings(ids)
	return ids
}

// The addresses from before migration 0050 link nobody until they are
// confirmed. Admins who may change accounts see how many on the Admin
// home while a provider links by address, find them in People and mark
// many confirmed at once, each audited, only for accounts they may
// manage, in their departments or companies (#994).
func TestAdminsFindAndConfirmTheAddressesThatLinkNobody(t *testing.T) {
	for _, multi := range []bool{false, true} {
		name := "departments"
		if multi {
			name = "companies"
		}
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) { addressesThatLinkNobody(t, db, multi) })
		})
	}
}

func addressesThatLinkNobody(t *testing.T, db *store.DB, multi bool) {
	s, owner, _, providerID, _ := confirmingServer(t, db, nil)
	ctx := context.Background()
	if multi {
		if err := db.SetConfig(ctx, access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
	}
	head := defaultDepartment(t, owner)
	branch := s.department(owner, "Branch")
	a1 := s.addUser(owner, "anna", head, "user")
	a2 := s.addUser(owner, "arne", head, "user")
	b1 := s.addUser(owner, "bea", branch, "user")
	s.addUser(owner, "gina", head, "group_admin")
	gbID := s.addUser(owner, "gabi", branch, "group_admin")
	s.addUser(owner, "rita", head, "receptionist")
	o2 := s.addUser(owner, "otto", head, "user")
	owner.do("PUT", "/api/users/"+o2+"/system-role", map[string]any{"role": "owner"}).want(t, 200, "second owner")
	for _, u := range []struct{ name, email string }{
		{"anna", "anna@fernhill.test"}, {"arne", "arne@fernhill.test"}, {"bea", "bea@fernhill.test"},
		{"gabi", "gabi@fernhill.test"}, {"otto", "otto@fernhill.test"},
	} {
		if _, err := db.Exec(ctx, `UPDATE accounts SET email = ?, email_confirmed = 0 WHERE username = ?`, u.email, u.name); err != nil {
			t.Fatal(err)
		}
	}
	row := func(c *client) map[string]any {
		t.Helper()
		return homeAttentionMap(t, c.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["emails_unconfirmed"]
	}
	// The owner's count leaves out the owners, whose address never links
	if r := row(owner); r == nil || r["count"] != float64(4) || r["href"] != "/admin/people?flag=email_unconfirmed" || r["severity"] != "warning" {
		t.Fatalf("owner's row %v", r)
	}
	gina := s.login("gina", "gina-password", "192.0.2.210")
	gabi := s.login("gabi", "gabi-password", "192.0.2.211")
	rita := s.login("rita", "rita-password", "192.0.2.212")
	if r := row(gina); r == nil || r["count"] != float64(2) {
		t.Errorf("gina's row %v, want her department's two", r)
	}
	if r := row(gabi); r == nil || r["count"] != float64(2) {
		t.Errorf("gabi's row %v, want bea and gabi herself", r)
	}
	if r := row(rita); r != nil {
		t.Errorf("a receptionist, who may not change accounts, sees %v", r)
	}
	if ids := peopleIDs(t, gina, "email_unconfirmed"); strings.Join(ids, ",") != strings.Join(sorted(a1, a2), ",") {
		t.Errorf("gina's People: %v", ids)
	}
	if a := gina.do("GET", "/api/people?flag=nonsense", nil); a.status != 400 {
		t.Errorf("an unknown filter: %d", a.status)
	}

	// The row follows the setting
	owner.stepUp(ownerPassword)
	owner.do("PATCH", "/api/settings/oidc/providers/"+providerID, map[string]any{"link_by_email": false}).want(t, 200, "link off")
	if r := row(owner); r != nil {
		t.Errorf("the row with the link off: %v", r)
	}
	owner.do("PATCH", "/api/settings/oidc/providers/"+providerID, map[string]any{"link_by_email": true}).want(t, 200, "link on")

	// Many at once: a step-up first; only accounts the admin may manage
	ids := map[string]any{"user_ids": []string{a1, b1, gbID}}
	if a := gabi.do("POST", "/api/users/email-confirmations", ids); a.code() != "step_up_required" {
		t.Fatalf("without a step-up: %d %s", a.status, a.raw)
	}
	gabi.stepUp("gabi-password")
	got := gabi.do("POST", "/api/users/email-confirmations", ids).want(t, 200, "gabi confirms").data()
	if c := got["confirmed_ids"].([]any); len(c) != 1 || c[0] != b1 {
		t.Errorf("gabi confirmed %v, want bea only", c)
	}
	skipped := map[string]string{}
	for _, it := range got["skipped"].([]any) {
		m := it.(map[string]any)
		skipped[m["user_id"].(string)] = m["code"].(string)
	}
	if skipped[a1] != "account_not_found" || skipped[gbID] != "cannot_manage_account" {
		t.Errorf("gabi's skipped %v", skipped)
	}
	owner.stepUp(ownerPassword)
	got = owner.do("POST", "/api/users/email-confirmations", map[string]any{"user_ids": []string{a1, a2, o2, b1}}).want(t, 200, "owner").data()
	if c := got["confirmed_ids"].([]any); len(c) != 2 {
		t.Errorf("the owner confirmed %v, want anna and arne", c)
	}
	skipped = map[string]string{}
	for _, it := range got["skipped"].([]any) {
		m := it.(map[string]any)
		skipped[m["user_id"].(string)] = m["code"].(string)
	}
	if skipped[o2] != "owner_account" || skipped[b1] != "email_already_confirmed" {
		t.Errorf("the owner's skipped %v", skipped)
	}
	var audited int
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'account.updated' AND details LIKE '%"many":true%'`).Scan(&audited)
	if audited != 3 {
		t.Errorf("audit entries of the confirmations: %d, want one per account", audited)
	}
	// Gabi's own address is left; it goes with her own mailed link
	if r := row(owner); r == nil || r["count"] != float64(1) {
		t.Errorf("owner's row after: %v", r)
	}
	if r := row(gina); r != nil {
		t.Errorf("gina's row after hers were confirmed: %v", r)
	}
}

// The rule is the server's (an address is confirmed on one account), but
// an admin learns nothing of the account that has it when they may not
// see that account: no name, no id, no department in any answer, and the
// Admin home and People count a shared address only when the admin sees
// both accounts (#1039).
func TestAdminsLearnNothingOfAnAccountTheyMayNotSee(t *testing.T) {
	for _, multi := range []bool{false, true} {
		name := "departments"
		if multi {
			name = "companies"
		}
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) { hiddenHolder(t, db, multi) })
		})
	}
}

func hiddenHolder(t *testing.T, db *store.DB, multi bool) {
	s, owner, _, _, _ := confirmingServer(t, db, nil)
	ctx := context.Background()
	if multi {
		if err := db.SetConfig(ctx, access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
	}
	head := defaultDepartment(t, owner)
	branch := s.department(owner, "Branch")
	annaID := s.addUser(owner, "anna", head, "user")
	beaID := s.addUser(owner, "bea", branch, "user")
	s.addUser(owner, "gina", head, "group_admin")
	s.addUser(owner, "gabi", branch, "group_admin")
	const shared = "shared.mailbox@fernhill.test"
	owner.stepUp(ownerPassword)
	owner.do("PATCH", "/api/users/"+annaID, map[string]any{"email": shared}).want(t, 200, "anna's address")
	gabi := s.login("gabi", "gabi-password", "192.0.2.220")
	gabi.stepUp("gabi-password")
	gina := s.login("gina", "gina-password", "192.0.2.221")
	gina.stepUp("gina-password")
	// Nothing in an answer points at Anna
	quiet := func(what string, a answer) {
		t.Helper()
		raw := strings.ToLower(string(a.raw))
		for _, leak := range []string{"anna", `"id":"` + annaID + `"`, `"user_id":"` + annaID + `"`, `"department_id":"` + head + `"`} {
			if strings.Contains(raw, leak) {
				t.Errorf("%s names %q: %s", what, leak, a.raw)
			}
		}
	}

	// Gabi of Branch gives Bea the address: it stays unconfirmed
	a := gabi.do("PATCH", "/api/users/"+beaID, map[string]any{"email": shared}).want(t, 200, "bea's address")
	if a.data()["email_confirmed"] != false {
		t.Errorf("an address confirmed elsewhere came out confirmed: %s", a.raw)
	}
	quiet("the answer to setting the address", a)
	// Marking it confirmed is refused, with a reason that names nobody
	a = gabi.do("PATCH", "/api/users/"+beaID, map[string]any{"email_confirmed": true})
	if a.status != 409 || a.code() != "email_confirmed_elsewhere" {
		t.Fatalf("marking the address: %d %s", a.status, a.raw)
	}
	quiet("the refusal of the mark", a)
	// A new account with it starts unconfirmed
	a = gabi.do("POST", "/api/users", map[string]any{"username": "ben", "password": "ben-password-1", "role": "user",
		"department_id": branch, "email": shared}).want(t, 201, "ben")
	if a.data()["user"].(map[string]any)["email_confirmed"] != false {
		t.Errorf("a new account with the address: %s", a.raw)
	}
	quiet("the new account", a)
	// Many at once skip it with the reason alone
	a = gabi.do("POST", "/api/users/email-confirmations", map[string]any{"user_ids": []string{beaID}}).want(t, 200, "many")
	quiet("the many at once", a)
	if !strings.Contains(string(a.raw), `"email_confirmed_elsewhere"`) {
		t.Errorf("many at once: %s", a.raw)
	}

	// An address confirmed on both from before: the owner sees both;
	// each admin, who sees one of them, neither
	if _, err := db.Exec(ctx, `UPDATE accounts SET email_confirmed = 1 WHERE id = ?`, beaID); err != nil {
		t.Fatal(err)
	}
	row := func(c *client) map[string]any {
		t.Helper()
		return homeAttentionMap(t, c.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["emails_duplicate"]
	}
	if r := row(owner); r == nil || r["count"] != float64(2) {
		t.Errorf("the owner's row: %v", r)
	}
	if ids := peopleIDs(t, owner, "email_duplicate"); strings.Join(ids, ",") != strings.Join(sorted(annaID, beaID), ",") {
		t.Errorf("the owner's People: %v", ids)
	}
	for name, c := range map[string]*client{"gabi": gabi, "gina": gina} {
		if r := row(c); r != nil {
			t.Errorf("%s's row counts an account of the other side: %v", name, r)
		}
		if ids := peopleIDs(t, c, "email_duplicate"); len(ids) != 0 {
			t.Errorf("%s's People: %v", name, ids)
		}
	}
	// Two accounts Gabi sees, she is told of
	if _, err := db.Exec(ctx, `UPDATE accounts SET email = ?, email_confirmed = 1 WHERE username = 'ben'`, "bea.two@fernhill.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE accounts SET email = ?, email_confirmed = 1 WHERE id = ?`, "BEA.two@fernhill.test", beaID); err != nil {
		t.Fatal(err)
	}
	if r := row(gabi); r == nil || r["count"] != float64(2) {
		t.Errorf("gabi's row of her own two: %v", r)
	}
}
