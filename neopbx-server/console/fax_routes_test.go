package console

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The routes of fax, through the whole pipeline. The server runs without
// Asterisk: faxes to outside numbers wait in the queue, faxes to a fax box
// of the server arrive at once.

func faxPNG() []byte {
	img := image.NewGray(image.Rect(0, 0, 120, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 120; x++ {
			img.SetGray(x, y, color.Gray{Y: uint8(255 * ((y / 20) % 2))})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// sendFax posts the form of POST /api/faxes.
func (c *client) sendFax(fields map[string]string, file []byte) answer {
	c.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	if file != nil {
		fw, _ := mw.CreateFormFile("file", "page.png")
		_, _ = fw.Write(file)
	}
	_ = mw.Close()
	r := httptest.NewRequest("POST", "/api/faxes", &body)
	r.RemoteAddr = c.ip + ":40000"
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if c.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+c.bearer)
	} else {
		tok := c.token()
		for _, ck := range c.cookies {
			r.AddCookie(ck)
		}
		r.Header.Set("X-CSRF-Token", tok)
	}
	rec := httptest.NewRecorder()
	c.s.srv.ServeHTTP(rec, r)
	res := rec.Result()
	raw, _ := io.ReadAll(res.Body)
	out := answer{status: res.StatusCode, header: res.Header, raw: raw}
	_ = json.Unmarshal(raw, &out.body)
	return out
}

func namesOf(items []any) string {
	var out []string
	for _, it := range items {
		out = append(out, it.(map[string]any)["name"].(string))
	}
	return strings.Join(out, ", ")
}

func TestFaxBoxesFaxesAndTheirRules(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		owner.do("POST", "/api/roles", map[string]any{"key": "scripting_user", "name": "Scripting user", "base_role": "user",
			"permissions": []string{"token.create", "fax.view"}}).want(t, 201, "a user who makes API tokens")
		ben := s.addUser(owner, "ben", main, "scripting_user")
		s.addUser(owner, "tina", sales, "user")
		benExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "ben's extension").data()["id"].(string)

		own := owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Ben's fax", "kind": "user", "extension_id": benExt, "fax_number": "+493023125021"}).
			want(t, 201, "ben's box").data()
		salesBox := owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Sales fax", "kind": "department", "department_id": sales, "number": "888"}).
			want(t, 201, "sales box").data()
		if a := owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Twin", "number": "201"}); a.status != 409 || a.code() != "number_taken" {
			t.Errorf("a box on an extension's number: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Odd", "kind": "personal"}); a.status != 422 || a.code() != "fax_kind_invalid" {
			t.Errorf("a box of an unknown kind: %d %s", a.status, a.raw)
		}

		b := s.login("ben", "ben-password", "192.0.2.181")
		tina := s.login("tina", "tina-password", "192.0.2.182")
		if got := namesOf(b.do("GET", "/api/fax/boxes", nil).want(t, 200, "ben's boxes").items()); got != "Head office, Ben's fax" {
			t.Errorf("ben sees %q", got)
		}
		if got := namesOf(tina.do("GET", "/api/fax/boxes", nil).want(t, 200, "tina's boxes").items()); got != "Sales fax" {
			t.Errorf("tina sees %q", got)
		}
		if a := b.do("GET", "/api/fax/boxes/"+salesBox["id"].(string), nil); a.status != 404 {
			t.Errorf("ben reads the sales box: %d", a.status)
		}
		if a := b.do("POST", "/api/fax/boxes", map[string]any{"name": "Mine"}); a.status != 403 {
			t.Errorf("ben adds a box without fax.edit: %d", a.status)
		}

		// Ben sends from his own box without any permission; Asterisk is
		// off, so the fax waits in the queue.
		queued := b.sendFax(map[string]string{"box_id": own["id"].(string), "number": "030 23125950", "subject": "Offer"}, faxPNG()).want(t, 201, "send").data()
		if queued["status"] != "queued" || queued["pages"] != float64(1) || queued["remote_number"] != "03023125950" {
			t.Fatalf("queued fax %v", queued)
		}
		if a := b.sendFax(map[string]string{"box_id": salesBox["id"].(string), "number": "03023125950"}, faxPNG()); a.status != 404 {
			t.Errorf("ben sends from a box he does not read: %d %s", a.status, a.raw)
		}
		if a := b.sendFax(map[string]string{"box_id": own["id"].(string), "number": "03023125950"}, []byte("just text")); a.status != 415 || a.code() != "fax_upload_unsupported" {
			t.Errorf("a text file: %d %s", a.status, a.raw)
		}
		if a := b.sendFax(map[string]string{"box_id": own["id"].(string), "number": "112"}, faxPNG()); a.status != 422 || a.code() != "fax_recipient_emergency" {
			t.Errorf("a fax to 112: %d %s", a.status, a.raw)
		}
		// To the internal number of a box of the server it arrives at once.
		sent := b.sendFax(map[string]string{"box_id": own["id"].(string), "number": "888", "cover": "true", "note": "Please call back"}, faxPNG()).want(t, 201, "internal").data()
		if sent["status"] != "sent" || sent["pages"] != float64(2) || sent["cover"] != true {
			t.Fatalf("internal fax %v", sent)
		}
		inbox := tina.do("GET", "/api/faxes?direction=in&unread=true", nil).want(t, 200, "tina's inbox").items()
		if len(inbox) != 1 {
			t.Fatalf("tina's inbox %v", inbox)
		}
		in := inbox[0].(map[string]any)
		if in["remote_number"] != "+493023125021" || in["status"] != "received" || in["has_document"] != true {
			t.Fatalf("received fax %v", in)
		}
		doc := tina.do("GET", "/api/faxes/"+in["id"].(string)+"/document", nil)
		if doc.status != 200 || doc.header.Get("Content-Type") != "application/pdf" || !bytes.HasPrefix(doc.raw, []byte("%PDF-")) {
			t.Fatalf("document: %d %s", doc.status, doc.header.Get("Content-Type"))
		}
		if got := tina.do("GET", "/api/faxes/"+in["id"].(string), nil).want(t, 200, "read fax").data(); got["read_at"] == nil {
			t.Error("opening the PDF did not mark the fax read")
		}
		if a := b.do("GET", "/api/faxes/"+in["id"].(string), nil); a.status != 404 {
			t.Errorf("ben reads a fax of the sales box: %d", a.status)
		}
		// A fax received whose first page has not begun is nobody's yet.
		inID, _ := strconv.ParseInt(in["id"].(string), 10, 64)
		if _, err := db.Exec(t.Context(), `UPDATE faxes SET status = 'connecting' WHERE id = ?`, inID); err != nil {
			t.Fatal(err)
		}
		if a := tina.do("GET", "/api/faxes/"+in["id"].(string), nil); a.status != 404 {
			t.Errorf("tina reads a fax before its first page: %d", a.status)
		}
		if items := tina.do("GET", "/api/faxes?direction=in", nil).want(t, 200, "tina's inbox").items(); len(items) != 0 {
			t.Errorf("tina's inbox lists a fax before its first page: %v", items)
		}
		if _, err := db.Exec(t.Context(), `UPDATE faxes SET status = 'received' WHERE id = ?`, inID); err != nil {
			t.Fatal(err)
		}

		// Cancel, retry, delete.
		qid := queued["id"].(string)
		if got := b.do("POST", "/api/faxes/"+qid+"/cancel", nil).want(t, 200, "cancel").data(); got["status"] != "cancelled" {
			t.Errorf("cancelled fax %v", got)
		}
		if a := b.do("POST", "/api/faxes/"+qid+"/cancel", nil); a.status != 409 || a.code() != "fax_not_cancellable" {
			t.Errorf("cancel twice: %d %s", a.status, a.raw)
		}
		if got := b.do("POST", "/api/faxes/"+qid+"/retry", nil).want(t, 200, "retry").data(); got["status"] != "queued" {
			t.Errorf("retried fax %v", got)
		}
		// A token of ben's without fax.send neither stops nor resends the fax waiting in his box (#1216)
		script := s.client("192.0.2.183")
		script.bearer = b.do("POST", "/api/tokens", map[string]any{"name": "reader", "permissions": []string{"fax.view"}}).
			want(t, 201, "a token without fax.send").data()["token"].(string)
		for _, c := range []struct {
			name, method, path string
			body               any
		}{
			{"cancel", "POST", "/api/faxes/" + qid + "/cancel", nil},
			{"retry", "POST", "/api/faxes/" + qid + "/retry", nil},
			{"delete", "DELETE", "/api/faxes/" + qid, nil},
			{"bulk delete", "POST", "/api/faxes/delete", map[string]any{"ids": []string{qid}}},
		} {
			if a := script.do(c.method, c.path, c.body); a.status != 403 {
				t.Errorf("a token without fax.send may %s the queued fax: %d %s", c.name, a.status, a.raw)
			}
		}
		// Deleting a fax whose call runs hangs the call up, so it needs the
		// same as cancelling (Asterisk is off: the row alone says sending).
		qn, _ := strconv.ParseInt(qid, 10, 64)
		if _, err := db.Exec(t.Context(), `UPDATE faxes SET status = 'sending' WHERE id = ?`, qn); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			name, method, path string
			body               any
		}{
			{"delete", "DELETE", "/api/faxes/" + qid, nil},
			{"bulk delete", "POST", "/api/faxes/delete", map[string]any{"ids": []string{qid}}},
		} {
			if a := script.do(c.method, c.path, c.body); a.status != 403 {
				t.Errorf("a token without fax.send may %s the fax being sent: %d %s", c.name, a.status, a.raw)
			}
		}
		if _, err := db.Exec(t.Context(), `UPDATE faxes SET status = 'queued' WHERE id = ?`, qn); err != nil {
			t.Fatal(err)
		}
		if a := tina.do("POST", "/api/faxes/delete", map[string]any{"ids": []string{qid}}); a.status != 404 {
			t.Errorf("tina deletes ben's fax: %d", a.status)
		}
		b.do("POST", "/api/faxes/delete", map[string]any{"ids": []string{qid, sent["id"].(string)}}).want(t, 200, "bulk delete")
		if left := b.do("GET", "/api/faxes", nil).want(t, 200, "ben's faxes").items(); len(left) != 0 {
			t.Errorf("faxes left %v", left)
		}

		// Detection on a DID needs number.edit.
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "198.51.100.7"}}).want(t, 201, "trunk")
		{
			tid := trunk.data()["id"].(string)
			did := owner.do("POST", "/api/dids", map[string]any{"number": "+493023125030", "trunk_id": tid}).want(t, 201, "did").data()["id"].(string)
			if a := b.do("PUT", "/api/fax/detection/"+did, map[string]any{"box_id": own["id"]}); a.status != 403 {
				t.Errorf("ben sets detection: %d", a.status)
			}
			got := owner.do("PUT", "/api/fax/detection/"+did, map[string]any{"box_id": own["id"]}).want(t, 200, "detection").data()
			if got["did_number"] != "+493023125030" || got["box_name"] != "Ben's fax" {
				t.Errorf("detection %v", got)
			}
			if items := owner.do("GET", "/api/fax/detection", nil).want(t, 200, "detection list").items(); len(items) != 1 {
				t.Errorf("detection list %v", items)
			}
			owner.do("DELETE", "/api/fax/detection/"+did, nil).want(t, 200, "detection off")
		}

		// Settings.
		if got := owner.do("PATCH", "/api/fax/settings", map[string]any{"attempts": 5, "t38": false}).want(t, 200, "settings").data(); got["attempts"] != float64(5) || got["t38"] != false {
			t.Errorf("settings %v", got)
		}
		if a := owner.do("PATCH", "/api/fax/settings", map[string]any{"max_rate_bps": 7200}); a.status != 422 || a.code() != "fax_settings_invalid" {
			t.Errorf("a rate no fax is held to: %d %s", a.status, a.raw)
		}
		if got := b.do("GET", "/api/fax/limits", nil).want(t, 200, "limits").data(); got["max_pages"] != float64(50) {
			t.Errorf("limits %v", got)
		}

		var audits int
		_ = db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action IN ('fax_box.created', 'fax.queued', 'fax.sent_internal', 'fax.cancelled', 'fax.retried', 'fax.deleted', 'fax_settings.updated')`).Scan(&audits)
		if audits < 9 {
			t.Errorf("%d audit entries", audits)
		}
		owner.do("DELETE", "/api/fax/boxes/"+salesBox["id"].(string), nil).want(t, 200, "delete box")
		if got := owner.do("GET", "/api/numbers/888", nil).want(t, 200, "number").data(); got["free"] != true {
			t.Errorf("the box's number is still taken: %v", got)
		}
	})
}

func TestFaxSendTokenSendsFromItsAccountsOwnBox(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := server.setup()
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/roles", map[string]any{"key": "fax_sender", "name": "Fax sender", "base_role": "receptionist",
			"permissions": []string{"token.create", "fax.send"}}).want(t, 201, "a role that can make a send-only token")
		account := server.addUser(owner, "sam", defaultDepartment(t, owner), "fax_sender")
		extension := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Sam", "account_id": account}).
			want(t, 201, "Sam's extension").data()
		box := owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Sam's fax", "kind": "user", "extension_id": extension["id"]}).
			want(t, 201, "Sam's box").data()
		sam := server.login("sam", "sam-password", "192.0.2.194")
		script := server.client("192.0.2.195")
		script.bearer = sam.do("POST", "/api/tokens", map[string]any{"name": "sender", "permissions": []string{"fax.send"}}).
			want(t, 201, "a token limited to fax.send").data()["token"].(string)
		queued := script.sendFax(map[string]string{"box_id": box["id"].(string), "number": "03023125950"}, faxPNG()).
			want(t, 201, "send from Sam's box").data()
		if queued["status"] != "queued" || queued["box_id"] != box["id"] {
			t.Fatalf("expected a fax queued in Sam's box, got %v", queued)
		}
	})
}

// The boxes a person may send from (GET /api/fax/boxes?sendable=true), in
// two departments: the ones they read themselves and those fax.send
// reaches, and not the ones fax.view alone shows them. The desktop app's
// fax window offers only these.
func TestFaxBoxesOnesMaySendFrom(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		ben := s.addUser(owner, "ben", main, "user")
		benExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "ben's extension").data()["id"].(string)
		owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Ben's fax", "kind": "user", "extension_id": benExt}).want(t, 201, "ben's box")
		owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Office fax", "kind": "department", "department_id": main}).want(t, 201, "office box")
		owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Sales fax", "kind": "department", "department_id": sales}).want(t, 201, "sales box")
		// A team's box in Sales that nobody of the tests is a member of
		owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Invoices", "kind": "shared", "department_id": sales}).want(t, 201, "invoices box")
		// A team's box in the main department, for the role that may send but not look
		owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Board", "kind": "shared", "department_id": main}).want(t, 201, "board box")
		owner.do("POST", "/api/roles", map[string]any{"key": "fax_reader", "name": "Fax reader", "base_role": "receptionist",
			"permissions": []string{"fax.view", "token.create"}}).want(t, 201, "a role that sees faxes but sends none")
		owner.do("POST", "/api/roles", map[string]any{"key": "fax_sender", "name": "Fax sender", "base_role": "receptionist",
			"permissions": []string{"fax.send"}}).want(t, 201, "a role that sends faxes but sees none")
		s.addUser(owner, "vera", sales, "fax_reader")
		s.addUser(owner, "lea", sales, "receptionist")
		s.addUser(owner, "sam", main, "fax_sender")

		b := s.login("ben", "ben-password", "192.0.2.191")
		vera := s.login("vera", "vera-password", "192.0.2.192")
		lea := s.login("lea", "lea-password", "192.0.2.193")
		sam := s.login("sam", "sam-password", "192.0.2.194")
		for _, c := range []struct {
			who        *client
			name       string
			all, sends string
		}{
			{b, "ben, who reads his own box and his department's", "Head office, Office fax, Ben's fax", "Head office, Office fax, Ben's fax"},
			{vera, "vera, who sees the sales faxes and sends only from the box she reads", "Sales fax, Invoices", "Sales fax"},
			{lea, "lea, who may send from every sales box", "Sales fax, Invoices", "Sales fax, Invoices"},
			// The send route takes no box sam cannot see, so the list names none either
			{sam, "sam, who may send but sees only his department's boxes", "Head office, Office fax", "Head office, Office fax"},
			// The owner manages every box with fax.edit, and sends from nobody's own box but their own (P107)
			{owner, "the owner, everywhere", "Head office, Office fax, Sales fax, Board, Invoices, Ben's fax", "Head office, Office fax, Sales fax, Board, Invoices"},
		} {
			if got := namesOf(c.who.do("GET", "/api/fax/boxes", nil).want(t, 200, c.name).items()); got != c.all {
				t.Errorf("%s sees %q, want %q", c.name, got, c.all)
			}
			if got := namesOf(c.who.do("GET", "/api/fax/boxes?sendable=true", nil).want(t, 200, c.name).items()); got != c.sends {
				t.Errorf("%s may send from %q, want %q", c.name, got, c.sends)
			}
		}
		if a := b.do("GET", "/api/fax/boxes?sendable=yes", nil); a.status != 400 || a.code() != "filter_invalid" {
			t.Errorf("sendable=yes: %d %s", a.status, a.raw)
		}
		// A token sends from the boxes its account reads only when it holds fax.send (#1216): vera reads the
		// sales box through her department, and a token she made to read faxes sends from none
		salesBox := ""
		for _, it := range vera.do("GET", "/api/fax/boxes?sendable=true", nil).want(t, 200, "vera's boxes").items() {
			salesBox = it.(map[string]any)["id"].(string)
		}
		for _, c := range []struct {
			name  string
			token map[string]any
			sends string
		}{
			{"a token for reading faxes", map[string]any{"name": "reader", "permissions": []string{"fax.view"}}, ""},
			{"a token that is vera", map[string]any{"name": "vera", "full": true}, "Sales fax"},
		} {
			script := s.client("192.0.2.195")
			script.bearer = vera.do("POST", "/api/tokens", c.token).want(t, 201, c.name).data()["token"].(string)
			if got := namesOf(script.do("GET", "/api/fax/boxes?sendable=true", nil).want(t, 200, c.name).items()); got != c.sends {
				t.Errorf("%s may send from %q, want %q", c.name, got, c.sends)
			}
			a := script.sendFax(map[string]string{"box_id": salesBox, "number": "03023125950"}, faxPNG())
			if refused := a.status == 403; refused != (c.sends == "") {
				t.Errorf("%s sending: %d %s", c.name, a.status, a.raw)
			}
		}
	})
}
