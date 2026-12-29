package console

import (
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/livepush"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys/passkeytest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/sipws"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/apptest"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeoidc"
	"github.com/neodeskapp/neopbx/neopbx-server/mobilepush"
	"github.com/neodeskapp/neopbx/relay"
	"github.com/neodeskapp/neopbx/relay/protocol"
	"github.com/neodeskapp/neopbx/relay/pushfake"
)

var appInstall = map[string]string{"name": "NeoPBX on Pixel 9", "kind": "mobile"}

type phoneApp struct {
	*client
	key *ecdsa.PrivateKey
}

func newPhoneApp(s *server) *phoneApp {
	s.t.Helper()
	key, err := apptest.NewKey()
	if err != nil {
		s.t.Fatal(err)
	}
	return &phoneApp{client: secureClient(s, "198.51.100.74"), key: key}
}

// dpop produces the same proof a native install signs with its platform key.
func (a *phoneApp) dpop(method, target, token string) string {
	a.t.Helper()
	proof, err := apptest.Proof(a.key, a.s.clock.Now(), method, target, token)
	if err != nil {
		a.t.Fatal(err)
	}
	return proof
}

func (a *phoneApp) request(method, path, access, refresh string, body any) answer {
	a.t.Helper()
	a.headers["X-NeoPBX-App-Version"] = "1"
	token := access
	if refresh != "" {
		token = refresh
	}
	a.headers["DPoP"] = a.dpop(method, pbxOrigin+path, token)
	delete(a.headers, "Authorization")
	if access != "" {
		a.headers["Authorization"] = "DPoP " + access
	}
	return a.send(method, path, body, "")
}

func (a *phoneApp) password(username, password string) answer {
	return a.request(http.MethodPost, "/api/app/sign-in/password", "", "", map[string]any{
		"username": username, "password": password, "install": appInstall,
	})
}

func (a *phoneApp) refresh(token string) answer {
	return a.request(http.MethodPost, "/api/app/refresh", "", token, map[string]string{"refresh_token": token})
}

func phoneTokens(t *testing.T, data map[string]any) appsession.Pair {
	t.Helper()
	raw, _ := json.Marshal(data)
	var pair appsession.Pair
	if err := json.Unmarshal(raw, &pair); err != nil || pair.AccessToken == "" || pair.RefreshToken == "" || pair.SessionID == "" || pair.TokenType != "DPoP" {
		t.Fatal("expected an app token pair")
	}
	return pair
}

func passwordTokens(t *testing.T, answer answer) appsession.Pair {
	t.Helper()
	answer.want(t, 200, "app password sign-in")
	data, _ := answer.data()["session"].(map[string]any)
	if strings.Contains(answer.header.Get("Set-Cookie"), "neopbx.sid") {
		t.Fatal("app sign-in issued a browser session")
	}
	return phoneTokens(t, data)
}

func TestAppSessionRotationAndProof(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		a := newPhoneApp(s)
		pair := passwordTokens(t, a.password("olivia", ownerPassword))
		n := newPhoneApp(s)
		n.request("GET", "/api/me", pair.AccessToken, "", nil).want(t, 401, "another install with a copied access token")
		n.refresh(pair.RefreshToken).want(t, 401, "another install with a copied refresh token")
		a.headers = map[string]string{"Authorization": "DPoP " + pair.AccessToken}
		a.send("GET", "/api/me", nil, "").want(t, 401, "without proof")
		a.request("GET", "/api/me", pair.AccessToken, "", nil).want(t, 200, "access")
		a.send("GET", "/api/me", nil, "").want(t, 401, "replay of the signed request")
		a.headers["DPoP"] = a.dpop("POST", pbxOrigin+"/api/me", pair.AccessToken)
		a.send("GET", "/api/me", nil, "").want(t, 401, "proof for another method")
		a.headers["DPoP"] = a.dpop("GET", pbxOrigin+"/api/other", pair.AccessToken)
		a.send("GET", "/api/me", nil, "").want(t, 401, "proof for another address")
		s.clock.Add(2 * time.Minute)
		a.request("GET", "/api/me", pair.AccessToken, "", nil).want(t, 200, "touch")
		list := owner.do("GET", "/api/me/app-sessions?limit=1&offset=0", nil).want(t, 200, "app sessions").items()
		row := list[0].(map[string]any)
		if row["name"] != appInstall["name"] || row["last_used_at"] == row["created_at"] {
			t.Fatalf("incorrect session name or activity: %v", row)
		}

		next := phoneTokens(t, a.refresh(pair.RefreshToken).want(t, 200, "rotation").data())
		if next.AccessToken == pair.AccessToken || next.RefreshToken == pair.RefreshToken || next.SessionID != pair.SessionID {
			t.Fatal("rotation must replace both tokens for the same install")
		}
		a.request("GET", "/api/me", pair.AccessToken, "", nil).want(t, 401, "old access token")
		n.refresh(pair.RefreshToken).want(t, 401, "copied spent refresh token without the key")
		a.request("GET", "/api/me", next.AccessToken, "", nil).want(t, 200, "invalid proof did not revoke the session")
		a.refresh(pair.RefreshToken).want(t, 401, "reuse by the install")
		a.request("GET", "/api/me", next.AccessToken, "", nil).want(t, 401, "reuse ended access")
		a.refresh(next.RefreshToken).want(t, 401, "reuse ended renewal")
		audit := owner.do("GET", "/api/audit-log?action=app_session.refresh_reused", nil).want(t, 200, "audit").items()
		if len(audit) != 1 || audit[0].(map[string]any)["target_id"] != pair.SessionID {
			t.Fatalf("missing reuse audit entry: %v", audit)
		}

		pair = passwordTokens(t, a.password("olivia", ownerPassword))
		s.clock.Add(appsession.AccessLifetime)
		a.request("GET", "/api/me", pair.AccessToken, "", nil).want(t, 401, "access expiry")
		pair = phoneTokens(t, a.refresh(pair.RefreshToken).want(t, 200, "refresh after access expiry").data())
		s.clock.Add(appsession.RefreshLifetime)
		a.refresh(pair.RefreshToken).want(t, 401, "refresh expiry")

		// Regular refreshes extend the sliding 90-day window, but never past the 365-day absolute lifetime.
		pair = passwordTokens(t, a.password("olivia", ownerPassword))
		for range 4 {
			s.clock.Add(80 * 24 * time.Hour)
			pair = phoneTokens(t, a.refresh(pair.RefreshToken).want(t, 200, "sliding refresh inside absolute lifetime").data())
		}
		s.clock.Add(50 * 24 * time.Hour)
		a.refresh(pair.RefreshToken).want(t, 401, "absolute 365-day cap")
	})
}

func TestAppSessionConcurrentRotationAndLimit(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		phone := newPhoneApp(s)
		orig := passwordTokens(t, phone.password("olivia", ownerPassword))

		// Concurrent refreshes of one token, as many as the server answers
		// one token, must keep the session live and leave exactly one usable
		// token pair.
		const concurrent = 1 + appsession.MaxReissues
		start := make(chan struct{})
		results := make(chan answer, concurrent)
		var wg sync.WaitGroup
		for range concurrent {
			app := newPhoneApp(s)
			app.key = phone.key
			wg.Go(func() {
				<-start
				results <- app.refresh(orig.RefreshToken)
			})
		}
		close(start)
		wg.Wait()
		close(results)

		pairs := make([]appsession.Pair, 0, concurrent)
		for res := range results {
			res.want(t, 200, "concurrent refresh of one token")
			pairs = append(pairs, phoneTokens(t, res.data()))
		}
		var winners []appsession.Pair
		var losers []appsession.Pair
		for _, p := range pairs {
			res := phone.request("GET", "/api/me", p.AccessToken, "", nil)
			switch res.status {
			case 200:
				winners = append(winners, p)
			case 401:
				losers = append(losers, p)
			default:
				t.Fatalf("unexpected /api/me status after concurrent refresh: %d %s", res.status, res.raw)
			}
		}
		if len(winners) != 1 || len(losers) != concurrent-1 {
			t.Fatalf("usable pairs after %d concurrent refreshes = %d, want 1", concurrent, len(winners))
		}
		next := phoneTokens(t, phone.refresh(winners[0].RefreshToken).want(t, 200, "winning pair still refreshes").data())
		phone.request("GET", "/api/me", next.AccessToken, "", nil).want(t, 200, "session stays live after concurrent refreshes")
		if audit := owner.do("GET", "/api/audit-log?action=app_session.refresh_reused", nil).want(t, 200, "audit").items(); len(audit) != 0 {
			t.Fatalf("unexpected reuse audit entry after concurrent refreshes: %v", audit)
		}

		old := passwordTokens(t, phone.password("olivia", ownerPassword))
		s.clock.Add(time.Second)
		for range appsession.MaxSessions {
			passwordTokens(t, newPhoneApp(s).password("olivia", ownerPassword))
		}
		phone.request("GET", "/api/me", old.AccessToken, "", nil).want(t, 401, "evicted oldest install")
		if total := owner.do("GET", "/api/me/app-sessions?limit=2", nil).data()["total"]; total != float64(appsession.MaxSessions) {
			t.Fatalf("wrong session total: %v", total)
		}
	})
}

// refreshRow is a refresh token's row as the server keeps it.
type refreshRow struct {
	Spent, Superseded, Reissues int
	ReplacedBy                  string
}

// refreshRows reads every refresh token row of a session by its token.
func refreshRows(t *testing.T, db *store.DB, session string, tokens ...string) map[string]refreshRow {
	t.Helper()
	rows := map[string]refreshRow{}
	for _, tok := range tokens {
		var row refreshRow
		var replaced *string
		err := db.QueryRow(context.Background(), `SELECT spent, superseded, reissues, replaced_by FROM app_refresh_tokens
			WHERE hash = ? AND session_id = ?`, tokenHash(tok), session).
			Scan(&row.Spent, &row.Superseded, &row.Reissues, &replaced)
		if err != nil {
			continue
		}
		if replaced != nil {
			row.ReplacedBy = *replaced
		}
		rows[tok] = row
	}
	return rows
}

func tokenHash(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// TestAppSessionRefreshReissue covers the answers of #1832 to a refresh:
// each answer and what it leaves in app_refresh_tokens.
func TestAppSessionRefreshReissue(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		entries := func(action, sessionID string) []any {
			return owner.do("GET", "/api/audit-log?action="+action+"&target_id="+sessionID, nil).
				want(t, 200, "audit").items()
		}
		live := func(sessionID string) bool {
			var n int
			if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM app_sessions WHERE id = ?`, sessionID).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n == 1
		}

		// Never used: a normal rotation.
		a := newPhoneApp(s)
		a0 := passwordTokens(t, a.password("olivia", ownerPassword))
		a1 := phoneTokens(t, a.refresh(a0.RefreshToken).want(t, 200, "rotation").data())
		if got := refreshRows(t, db, a0.SessionID, a0.RefreshToken, a1.RefreshToken); got[a0.RefreshToken] != (refreshRow{Spent: 1, ReplacedBy: tokenHash(a1.RefreshToken)}) ||
			got[a1.RefreshToken] != (refreshRow{}) {
			t.Fatalf("rows after a rotation: %+v", got)
		}

		// Rotated and re-issuable, a day later: a fresh pair, the unused one
		// kept as superseded, an audit entry.
		s.clock.Add(24 * time.Hour)
		a2 := phoneTokens(t, a.refresh(a0.RefreshToken).want(t, 200, "re-issue a day later").data())
		owner = s.login("olivia", ownerPassword, "198.51.100.10")
		if a2.RefreshToken == a1.RefreshToken || a2.SessionID != a0.SessionID {
			t.Fatal("a re-issue must mint a fresh pair for the same session")
		}
		if got := refreshRows(t, db, a0.SessionID, a0.RefreshToken, a1.RefreshToken, a2.RefreshToken); got[a0.RefreshToken] != (refreshRow{Spent: 1, Reissues: 1, ReplacedBy: tokenHash(a2.RefreshToken)}) ||
			got[a1.RefreshToken] != (refreshRow{Superseded: 1}) || got[a2.RefreshToken] != (refreshRow{}) {
			t.Fatalf("rows after a re-issue: %+v", got)
		}
		a.request("GET", "/api/me", a1.AccessToken, "", nil).want(t, 401, "superseded access token")
		if got := entries("app_session.refresh_reissued", a0.SessionID); len(got) != 1 {
			t.Fatalf("re-issue audit entries: %v", got)
		}

		// A superseded token with the session's key: the session ends.
		res := a.refresh(a1.RefreshToken).want(t, 401, "superseded token")
		if res.code() != "refresh_reused" || live(a0.SessionID) || len(entries("app_session.refresh_reused", a0.SessionID)) != 1 {
			t.Fatalf("superseded token: code %q, session live %v", res.code(), live(a0.SessionID))
		}
		a.request("GET", "/api/me", a2.AccessToken, "", nil).want(t, 401, "newest pair ended with the session")
		if got := refreshRows(t, db, a0.SessionID, a0.RefreshToken, a1.RefreshToken, a2.RefreshToken); len(got) != 0 {
			t.Fatalf("rows after the session ended: %+v", got)
		}

		// Ended: token_invalid, nothing more written.
		res = a.refresh(a2.RefreshToken).want(t, 401, "token of an ended session")
		if res.code() != "token_invalid" || len(entries("app_session.refresh_reused", a0.SessionID)) != 1 {
			t.Fatalf("ended session: code %q", res.code())
		}
		// Unknown.
		if res := a.refresh("npr_"+strings.Repeat("x", 64)).want(t, 401, "unknown token"); res.code() != "token_invalid" {
			t.Fatalf("unknown token: code %q", res.code())
		}

		// Child used, then the parent: the session ends.
		c := newPhoneApp(s)
		c0 := passwordTokens(t, c.password("olivia", ownerPassword))
		c1 := phoneTokens(t, c.refresh(c0.RefreshToken).want(t, 200, "first refresh").data())
		c.request("GET", "/api/me", c1.AccessToken, "", nil).want(t, 200, "use produced pair on API call")
		if res := c.refresh(c0.RefreshToken).want(t, 401, "parent after its child was used"); res.code() != "refresh_reused" {
			t.Fatalf("parent after use: code %q", res.code())
		}
		if live(c0.SessionID) || len(entries("app_session.refresh_reused", c0.SessionID)) != 1 {
			t.Fatal("a parent after its child was used must end the session with an audit entry")
		}

		// An older ancestor while the newest pair is unused: the session ends.
		e := newPhoneApp(s)
		e0 := passwordTokens(t, e.password("olivia", ownerPassword))
		e1 := phoneTokens(t, e.refresh(e0.RefreshToken).want(t, 200, "first refresh").data())
		phoneTokens(t, e.refresh(e1.RefreshToken).want(t, 200, "second refresh").data())
		if res := e.refresh(e0.RefreshToken).want(t, 401, "ancestor"); res.code() != "refresh_reused" || live(e0.SessionID) {
			t.Fatalf("ancestor: code %q", res.code())
		}

		// Another install's key: token_invalid, nothing revoked, rows unchanged.
		k := newPhoneApp(s)
		k0 := passwordTokens(t, k.password("olivia", ownerPassword))
		k1 := phoneTokens(t, k.refresh(k0.RefreshToken).want(t, 200, "first refresh").data())
		before := refreshRows(t, db, k0.SessionID, k0.RefreshToken, k1.RefreshToken)
		for _, tok := range []string{k0.RefreshToken, k1.RefreshToken} {
			if res := newPhoneApp(s).refresh(tok).want(t, 401, "another key"); res.code() != "token_invalid" {
				t.Fatalf("another key: code %q", res.code())
			}
		}
		if after := refreshRows(t, db, k0.SessionID, k0.RefreshToken, k1.RefreshToken); fmt.Sprint(after) != fmt.Sprint(before) || !live(k0.SessionID) {
			t.Fatalf("another key changed the rows: %+v, want %+v", after, before)
		}
		k.request("GET", "/api/me", k1.AccessToken, "", nil).want(t, 200, "session kept after another key")
		if got := entries("app_session.refresh_reused", k0.SessionID); len(got) != 0 {
			t.Fatalf("another key wrote a reuse entry: %v", got)
		}

		// The produced pair used on a socket upgrade counts as used.
		d := newPhoneApp(s)
		d0 := passwordTokens(t, d.password("olivia", ownerPassword))
		d1 := phoneTokens(t, d.refresh(d0.RefreshToken).want(t, 200, "first refresh").data())
		web := httptest.NewServer(s.srv)
		defer web.Close()
		wsCtx, wsCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer wsCancel()
		wsConn, _, err := websocket.Dial(wsCtx, "ws"+strings.TrimPrefix(web.URL, "http")+livepush.Path, &websocket.DialOptions{
			HTTPHeader: http.Header{
				"Authorization": {"DPoP " + d1.AccessToken},
				"DPoP":          {d.dpop("GET", web.URL+livepush.Path, d1.AccessToken)},
			},
		})
		if err != nil {
			t.Fatalf("live socket upgrade with produced pair: %v", err)
		}
		_ = wsConn.CloseNow()
		s.clock.Add(time.Second)
		d.refresh(d0.RefreshToken).want(t, 401, "retry after socket upgrade ends session")
		d.request("GET", "/api/me", d1.AccessToken, "", nil).want(t, 401, "access ended after socket-use reuse")
		if got := entries("app_session.refresh_reused", d0.SessionID); len(got) != 1 {
			t.Fatalf("expected 1 reuse audit entry after socket upgrade, got %v", got)
		}

		// A request without a valid proof never ends a session, even for a spent token whose child was used.
		f := newPhoneApp(s)
		f0 := passwordTokens(t, f.password("olivia", ownerPassword))
		firstProof := f.dpop("POST", pbxOrigin+"/api/app/refresh", f0.RefreshToken)
		f.headers = map[string]string{"X-NeoPBX-App-Version": "1", "DPoP": firstProof}
		f1 := phoneTokens(t, f.send("POST", "/api/app/refresh", map[string]string{"refresh_token": f0.RefreshToken}, "").want(t, 200, "first refresh").data())
		f.request("GET", "/api/me", f1.AccessToken, "", nil).want(t, 200, "use f1")
		s.clock.Add(30 * time.Second)
		// Missing proof
		f.headers = map[string]string{"X-NeoPBX-App-Version": "1"}
		f.send("POST", "/api/app/refresh", map[string]string{"refresh_token": f0.RefreshToken}, "").want(t, 401, "missing proof")
		// Different install key
		newPhoneApp(s).refresh(f0.RefreshToken).want(t, 401, "wrong install key")
		// Own key, wrong ath
		f.headers = map[string]string{"X-NeoPBX-App-Version": "1", "DPoP": f.dpop("POST", pbxOrigin+"/api/app/refresh", f1.RefreshToken)}
		f.send("POST", "/api/app/refresh", map[string]string{"refresh_token": f0.RefreshToken}, "").want(t, 401, "wrong ath")
		// Own key, wrong htu
		f.headers = map[string]string{"X-NeoPBX-App-Version": "1", "DPoP": f.dpop("POST", pbxOrigin+"/api/me", f0.RefreshToken)}
		f.send("POST", "/api/app/refresh", map[string]string{"refresh_token": f0.RefreshToken}, "").want(t, 401, "wrong htu")
		// Own key, replayed jti of the exact first refresh proof
		f.headers = map[string]string{"X-NeoPBX-App-Version": "1", "DPoP": firstProof}
		f.send("POST", "/api/app/refresh", map[string]string{"refresh_token": f0.RefreshToken}, "").want(t, 401, "replayed proof")

		// Session f must still be completely alive!
		f.request("GET", "/api/me", f1.AccessToken, "", nil).want(t, 200, "session survived invalid proofs")
		f2 := phoneTokens(t, f.refresh(f1.RefreshToken).want(t, 200, "session still refreshes after invalid proofs").data())
		f.request("GET", "/api/me", f2.AccessToken, "", nil).want(t, 200, "rotated session alive")
		if got := entries("app_session.refresh_reused", f0.SessionID); len(got) != 0 {
			t.Fatalf("invalid proofs wrote reuse audit entry: %v", got)
		}
	})
}

// TestAppSessionRefreshLateFirstRequest: a request that arrives after its
// own retry was answered and the new pair used ends the session as reuse,
// while its proof is still inside the server's window. The app therefore
// sends a token again only once every proof sent with it is stale (#1832).
func TestAppSessionRefreshLateFirstRequest(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		s.setup()
		a := newPhoneApp(s)
		p0 := passwordTokens(t, a.password("olivia", ownerPassword))
		s.clock.Add(time.Minute)
		late := a.dpop("POST", pbxOrigin+"/api/app/refresh", p0.RefreshToken)
		s.clock.Add(10 * time.Second)
		p1 := phoneTokens(t, a.refresh(p0.RefreshToken).want(t, 200, "the retry, answered first").data())
		a.request("GET", "/api/me", p1.AccessToken, "", nil).want(t, 200, "the new pair in use")
		a.headers = map[string]string{"X-NeoPBX-App-Version": "1", "DPoP": late}
		res := a.send("POST", "/api/app/refresh", map[string]string{"refresh_token": p0.RefreshToken}, "").
			want(t, 401, "the first request, late")
		if res.code() != "refresh_reused" {
			t.Fatalf("late first request: code %q", res.code())
		}
		a.request("GET", "/api/me", p1.AccessToken, "", nil).want(t, 401, "the session ended")
	})
}

// TestAppSessionRefreshReissueBound: a token is answered again at most
// MaxReissues times while none of its pairs is used; once more ends the
// session with its own code (#1832).
func TestAppSessionRefreshReissueBound(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		a := newPhoneApp(s)
		p0 := passwordTokens(t, a.password("olivia", ownerPassword))
		phoneTokens(t, a.refresh(p0.RefreshToken).want(t, 200, "rotation").data())
		for i := range appsession.MaxReissues {
			s.clock.Add(time.Minute)
			phoneTokens(t, a.refresh(p0.RefreshToken).want(t, 200, fmt.Sprintf("re-issue %d", i+1)).data())
		}
		s.clock.Add(time.Minute)
		if res := a.refresh(p0.RefreshToken).want(t, 401, "one re-issue too many"); res.code() != "session_not_kept" {
			t.Fatalf("one re-issue too many: code %q", res.code())
		}
		var n int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM app_sessions WHERE id = ?`, p0.SessionID).Scan(&n); err != nil || n != 0 {
			t.Fatalf("session after one re-issue too many: %d %v", n, err)
		}
		audit := func(action string) int {
			return len(owner.do("GET", "/api/audit-log?action="+action+"&target_id="+p0.SessionID, nil).want(t, 200, "audit").items())
		}
		if audit("app_session.not_kept") != 1 || audit("app_session.refresh_reissued") != appsession.MaxReissues || audit("app_session.refresh_reused") != 0 {
			t.Fatalf("audit: not_kept %d, reissued %d, reused %d", audit("app_session.not_kept"), audit("app_session.refresh_reissued"), audit("app_session.refresh_reused"))
		}
	})
}

func TestAppSessionRevocationAndStepUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		dept := defaultDepartment(t, owner)
		extID := owner.do("POST", "/api/extensions", map[string]any{"number": "204", "name": "Desk", "department_id": dept}).
			want(t, 201, "extension").data()["id"].(string)
		deskID := owner.do("POST", "/api/devices", map[string]any{"extension_id": extID, "name": "Lobby phone", "kind": "desk_phone"}).
			want(t, 201, "desk device").data()["id"].(string)
		if err := db.SetConfig(t.Context(), "nat.external_address", "203.0.113.10"); err != nil {
			t.Fatal(err)
		}
		bridgeID := owner.do("POST", "/api/bridges", map[string]any{"name": "Branch PBX", "prefix": "8", "exposed": "200-299"}).
			want(t, 201, "bridge").data()["id"].(string)
		siteID := owner.do("POST", "/api/sites", map[string]any{"name": "Branch site"}).
			want(t, 201, "site").data()["id"].(string)

		a := newPhoneApp(s)
		p := passwordTokens(t, a.password("olivia", ownerPassword))
		const settings = "/api/settings/apps"
		if res := a.request("PATCH", settings, p.AccessToken, "", map[string]any{}); res.status != 403 || res.code() != "step_up_required" {
			t.Fatalf("app sign-in satisfied step-up: %d %s", res.status, res.raw)
		}
		stepRoutes := []string{
			"/api/devices/" + deskID + "/password/reveal",
			"/api/bridges/" + bridgeID + "/code",
			"/api/bridges/" + bridgeID + "/password",
			"/api/sites/" + siteID + "/code",
		}
		for _, path := range stepRoutes {
			if res := a.request("POST", path, p.AccessToken, "", nil); res.status != 403 || res.code() != "step_up_required" {
				t.Fatalf("app sign-in bypassed step-up on %s: %d %s", path, res.status, res.raw)
			}
		}
		a.request("POST", "/api/app/step-up", p.AccessToken, "", map[string]string{"password": "wrong"}).
			want(t, 403, "wrong step-up password")
		a.request("POST", "/api/app/step-up", p.AccessToken, "", map[string]string{"password": ownerPassword}).
			want(t, 200, "step-up with password")
		a.request("PATCH", settings, p.AccessToken, "", map[string]any{}).want(t, 200, "settings after step-up")
		for _, path := range stepRoutes {
			a.request("POST", path, p.AccessToken, "", nil).want(t, 200, path+" after step-up")
		}
		s.clock.Add(5*time.Minute + time.Second)
		a.request("PATCH", settings, p.AccessToken, "", map[string]any{}).want(t, 403, "step-up timed out")
		for _, path := range stepRoutes {
			if res := a.request("POST", path, p.AccessToken, "", nil); res.status != 403 || res.code() != "step_up_required" {
				t.Fatalf("expired app step-up accepted on %s: %d %s", path, res.status, res.raw)
			}
		}

		owner.do("PUT", "/api/me/password", map[string]string{"current_password": ownerPassword, "new_password": "updated-password"}).
			want(t, 200, "change password in browser")
		a.refresh(p.RefreshToken).want(t, 401, "password change ended the other session")
		owner.do("GET", "/api/me", nil).want(t, 200, "password change kept this browser session")
		id := s.addUser(owner, "phoneuser", "", "user")
		b := newPhoneApp(s)
		p = passwordTokens(t, b.password("phoneuser", "phoneuser-password"))
		b.request("PATCH", settings, p.AccessToken, "", map[string]any{}).want(t, 403, "ordinary user has no server rights")
		if list := owner.do("GET", "/api/users/"+id+"/app-sessions", nil).want(t, 200, "admin sessions").items(); len(list) != 1 {
			t.Fatalf("admin sessions: %v", list)
		}
		owner.do("DELETE", "/api/users/"+id+"/app-sessions/"+p.SessionID, nil).want(t, 200, "admin removes app session")
		b.refresh(p.RefreshToken).want(t, 401, "removed session")
		p = passwordTokens(t, b.password("phoneuser", "phoneuser-password"))
		owner.do("POST", "/api/users/"+id+"/disable", nil).want(t, 200, "disable")
		b.request("GET", "/api/me", p.AccessToken, "", nil).want(t, 401, "disabled account's access")
		owner.do("POST", "/api/users/"+id+"/enable", nil).want(t, 200, "enable")
		b.refresh(p.RefreshToken).want(t, 401, "enable did not restore old app session")

		// Logout-everywhere from a browser ends the person's app sessions too.
		p = passwordTokens(t, b.password("phoneuser", "phoneuser-password"))
		uBrowser := secureClient(s, "192.0.2.155")
		uBrowser.do("POST", "/api/auth/login", map[string]string{"username": "phoneuser", "password": "phoneuser-password"}).want(t, 200, "user browser login")
		uBrowser.do("POST", "/api/auth/logout-everywhere", nil).want(t, 200, "logout everywhere")
		b.request("GET", "/api/me", p.AccessToken, "", nil).want(t, 401, "logout everywhere ended app access")
		b.refresh(p.RefreshToken).want(t, 401, "logout everywhere ended app refresh")

		// Admin ending all sessions of an account ends app sessions too.
		p = passwordTokens(t, b.password("phoneuser", "phoneuser-password"))
		owner.do("DELETE", "/api/users/"+id+"/sessions", nil).want(t, 200, "admin end all sessions")
		b.request("GET", "/api/me", p.AccessToken, "", nil).want(t, 401, "admin end sessions ended app access")
		b.refresh(p.RefreshToken).want(t, 401, "admin end sessions ended app refresh")

		// Deleting an account ends its app sessions.
		p = passwordTokens(t, b.password("phoneuser", "phoneuser-password"))
		owner.stepUp("updated-password")
		owner.do("DELETE", "/api/users/"+id, nil).want(t, 200, "delete user")
		b.request("GET", "/api/me", p.AccessToken, "", nil).want(t, 401, "deleted account app access")
		b.refresh(p.RefreshToken).want(t, 401, "deleted account app refresh")
	})
}

func TestAppPasswordLockoutAndCodes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_LOGIN_MAX_FAILURES": "2"})
		owner := s.setup()
		owner.https = true
		s.addUser(owner, "blocked", "", "user")
		a := newPhoneApp(s)
		for range 2 {
			wrong := a.password("blocked", "wrong").want(t, 401, "bad password")
			missing := a.password("does-not-exist", "wrong").want(t, 401, "unknown account")
			if string(wrong.raw) != string(missing.raw) {
				t.Fatal("password response discloses account existence")
			}
		}
		a.password("blocked", "blocked-password").want(t, 429, "existing account lockout")
		a.password("does-not-exist", "wrong").want(t, 429, "unknown account lockout uses the same limit")
		totp := owner.do("POST", "/api/me/second-factor/totp", nil).want(t, 200, "TOTP setup").data()["secret"].(string)
		code, _ := auth.TOTPCode(totp, s.clock.Now())
		confirm := owner.do("POST", "/api/me/second-factor/totp/confirm", map[string]string{"code": code}).want(t, 200, "confirm TOTP")
		recovery := confirm.data()["recovery_codes"].([]any)[0].(string)
		s.clock.Add(30 * time.Second)
		code, _ = auth.TOTPCode(totp, s.clock.Now())
		challenge := a.password("olivia", ownerPassword).want(t, 200, "password before TOTP").data()["challenge"]
		finish := func(app *phoneApp, challenge any, code string) answer {
			return app.request("POST", "/api/app/sign-in/second-factor", "", "",
				map[string]any{"challenge": challenge, "code": code, "install": appInstall})
		}
		newPhoneApp(s).request("POST", "/api/app/sign-in/second-factor", "", "",
			map[string]any{"challenge": challenge, "code": code, "install": appInstall}).want(t, 401, "another install")
		phoneTokens(t, finish(a, challenge, code).want(t, 200, "TOTP").data())
		finish(a, challenge, code).want(t, 401, "challenge only works once")
		challenge = a.password("olivia", ownerPassword).data()["challenge"]
		finish(a, challenge, code).want(t, 401, "TOTP already spent")
		phoneTokens(t, finish(a, challenge, recovery).want(t, 200, "recovery code").data())
		challenge = a.password("olivia", ownerPassword).data()["challenge"]
		finish(a, challenge, recovery).want(t, 401, "recovery code already spent")
	})
}

func TestAppPasskeyAndAssociations(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		passkey := passkeytest.New(pbxOrigin)
		addPasskey(t, owner, passkey, "Laptop").want(t, 201, "register a passkey")
		cert := sha256.Sum256([]byte("test Android certificate"))
		fingerprint := fmt.Sprintf("%X", cert)
		owner.do("PATCH", "/api/settings/apps", map[string]any{"android_sha256_fingerprints": []string{fingerprint},
			"return_urls": []string{pbxOrigin + "/app/return"}}).want(t, 200, "configure association")
		links := owner.do("GET", "/.well-known/assetlinks.json", nil).want(t, 200, "Android association")
		if !strings.Contains(string(links.raw), "get_login_creds") || !strings.Contains(string(links.raw), "org.neopbx.app") {
			t.Fatalf("wrong Android association: %s", links.raw)
		}
		apple := owner.do("GET", "/.well-known/apple-app-site-association", nil).want(t, 200, "Apple association")
		if !strings.Contains(string(apple.raw), `"apps":[]`) {
			t.Fatalf("Apple association must be empty without a team ID: %s", apple.raw)
		}
		a := newPhoneApp(s)
		data := map[string]any{"install": appInstall}
		token, opts := ceremonyOf(t, a.request("POST", "/api/app/sign-in/passkey/options", "", "", data).want(t, 200, "native options"))
		origin := "android:apk-key-hash:" + base64.RawURLEncoding.EncodeToString(cert[:])
		credential, err := passkey.Sign(optsChallenge(t, opts), "pbx.example", origin)
		if err != nil {
			t.Fatal(err)
		}
		data["ceremony"], data["credential"] = token, json.RawMessage(credential)
		newPhoneApp(s).request("POST", "/api/app/sign-in/passkey", "", "", data).want(t, 401, "assertion from a different install")
		p := phoneTokens(t, a.request("POST", "/api/app/sign-in/passkey", "", "", data).want(t, 200, "Android native passkey").data())
		a.request("POST", "/api/app/sign-in/passkey", "", "", data).want(t, 401, "spent ceremony")
		token, opts = ceremonyOf(t, a.request("POST", "/api/app/step-up/passkey/options", p.AccessToken, "", nil).want(t, 200, "step-up options"))
		credential, err = passkey.Sign(optsChallenge(t, opts), "pbx.example", origin)
		if err != nil {
			t.Fatal(err)
		}
		a.request("POST", "/api/app/step-up", p.AccessToken, "", map[string]any{
			"passkey": map[string]any{"ceremony": token, "credential": json.RawMessage(credential)},
		}).want(t, 200, "app passkey step-up")
	})
}

func TestAppProviderSignInWithPKCE(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		provider := idp(t, s)
		id := addProvider(t, owner, provider, nil)
		a := newPhoneApp(s)
		verifier := strings.Repeat("x", 43)
		digest := sha256.Sum256([]byte(verifier))
		const scheme = "org.neopbx.app:/sign-in"
		const state = "test-state-for-provider-sign-in"
		body := map[string]any{"provider_id": id, "return_url": "https://outside.example/app/return",
			"state": state, "code_challenge": base64.RawURLEncoding.EncodeToString(digest[:]), "install": appInstall}
		a.request("POST", "/api/app/sign-in/provider/start", "", "", body).want(t, 400, "return to unregistered URL")
		body["return_url"] = scheme
		start := a.request("POST", "/api/app/sign-in/provider/start", "", "", body).want(t, 200, "provider app start")
		u, err := url.Parse(start.data()["browser_url"].(string))
		if err != nil {
			t.Fatal(err)
		}
		browser := secureClient(s, "192.0.2.132")
		next := browser.do("GET", u.RequestURI(), nil).want(t, 302, "browser goes to provider")
		if authorize, _ := url.Parse(next.header.Get("Location")); authorize.Query().Get("prompt") != "login" {
			t.Fatalf("app sign-in does not ask the provider for a fresh sign-in: %s", authorize.RawQuery)
		}
		provider.Next(mira)
		callback := browse(t, next.header.Get("Location"))
		page := browser.do("GET", callback.RequestURI(), nil).want(t, 200, "browser asks before returning to phone")
		if page.header.Get("Location") != "" || strings.Contains(string(page.raw), "code=") ||
			strings.Contains(page.header.Get("Set-Cookie"), "neopbx.sid") {
			t.Fatal("the code left the server before the person confirmed")
		}
		raw := confirmProviderSignIn(t, browser, page, true)
		if !strings.HasPrefix(raw, scheme+"#") {
			t.Fatalf("confirmation did not return to the app: %s", raw)
		}
		params, err := url.ParseQuery(strings.TrimPrefix(raw, scheme+"#"))
		if err != nil || params.Get("state") != state || params.Get("code") == "" {
			t.Fatal("return link does not carry the one-time exchange code and state")
		}
		body = map[string]any{"return_url": scheme, "state": state, "code": params.Get("code"), "code_verifier": strings.Repeat("y", 43)}
		exchange := func(app *phoneApp) answer {
			return app.request("POST", "/api/app/sign-in/provider/exchange", "", "", body)
		}
		exchange(a).want(t, 401, "wrong PKCE verifier")
		body["code_verifier"] = verifier
		exchange(newPhoneApp(s)).want(t, 401, "wrong installation key")
		body["state"] = "test-state-for-another-sign-in"
		exchange(a).want(t, 401, "wrong state")
		body["state"] = state
		p := phoneTokens(t, exchange(a).want(t, 200, "provider code exchange").data())
		me := a.request("GET", "/api/me", p.AccessToken, "", nil).want(t, 200, "provider identity").data()
		if me["username"] != mira.Username {
			t.Fatalf("provider identity %v", me["username"])
		}
		exchange(a).want(t, 401, "used provider code")
	})
}

func TestAppEnrolmentAndSIPDevice(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		id := s.addUser(owner, "qrperson", "", "user")
		browser := secureClient(s, "192.0.2.122")
		browser.do("POST", "/api/auth/login", map[string]string{"username": "qrperson", "password": "qrperson-password"}).want(t, 200, "browser login")
		owner.do("POST", "/api/extensions", map[string]any{
			"number": "207", "name": "QR person", "department_id": defaultDepartment(t, owner), "account_id": id,
		}).want(t, 201, "extension for app")
		issue := func() string {
			res := browser.do("POST", "/api/me/app-enrolments", map[string]string{"name": "NeoPBX on phone"}).
				want(t, 201, "issue QR").data()
			u, err := url.Parse(res["link"].(string))
			if err != nil {
				t.Fatal(err)
			}
			params, err := url.ParseQuery(u.Fragment)
			if err != nil || len(params) != 3 || params.Get("v") != "1" || params.Get("server") != pbxOrigin {
				t.Fatalf("invalid QR format: %v", err)
			}
			return params.Get("secret")
		}
		a := newPhoneApp(s)
		redeem := func(secret string) answer {
			return a.request("POST", "/api/app/sign-in/enrolment", "", "", map[string]any{"secret": secret, "install": appInstall})
		}
		old := issue()
		s.clock.Add(appsession.EnrolLifetime)
		redeem(old).want(t, 401, "five-minute expiry")
		old = issue()
		secret := issue()
		redeem(old).want(t, 401, "another link replaced the first")
		p := phoneTokens(t, redeem(secret).want(t, 200, "QR sign-in").data())
		redeem(secret).want(t, 401, "enrolment is spent")
		if got := a.request("GET", "/api/me", p.AccessToken, "", nil).data()["id"]; got != id {
			t.Fatalf("QR sign-in selected account %v, want %s", got, id)
		}
		credential := a.request("POST", "/api/app/sip-credentials", p.AccessToken, "", nil).
			want(t, 200, "SIP credentials for install").data()
		row := browser.do("GET", "/api/me/app-sessions", nil).items()[0].(map[string]any)
		if row["name"] != "NeoPBX on phone" || row["device_id"] != credential["device_id"] {
			t.Fatalf("session and calling device did not join: %v", row)
		}
		b := newPhoneApp(s)
		another := passwordTokens(t, b.password("qrperson", "qrperson-password"))
		c2 := b.request("POST", "/api/app/sip-credentials", another.AccessToken, "", nil).want(t, 200, "second install").data()
		if credential["device_id"] == c2["device_id"] || credential["password"] == c2["password"] {
			t.Fatal("installs shared SIP credentials")
		}
		a.request("DELETE", "/api/me/app-sessions/"+p.SessionID, p.AccessToken, "", nil).want(t, 200, "remove own app session")
		var n int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM devices WHERE id = ?`, credential["device_id"]).Scan(&n); err != nil || n != 0 {
			t.Fatalf("SIP device survived session removal: %d, %v", n, err)
		}
		a.request("POST", "/api/app/sip-credentials", p.AccessToken, "", nil).want(t, 401, "revoked credentials")
	})
}

func TestAppLiveEventsRequiresInstallProof(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		app := newPhoneApp(s)
		p := passwordTokens(t, app.password("olivia", ownerPassword))
		web := httptest.NewServer(s.srv)
		defer web.Close()
		h := http.Header{"Authorization": {"DPoP " + p.AccessToken}}
		upgrade := "ws" + strings.TrimPrefix(web.URL, "http") + livepush.Path
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, res, err := websocket.Dial(ctx, upgrade, &websocket.DialOptions{HTTPHeader: h})
		if err == nil || res == nil || res.StatusCode != 401 {
			t.Fatalf("live socket accepted a copied access token: %v", err)
		}
		h.Set("DPoP", app.dpop("GET", web.URL+livepush.Path, p.AccessToken))
		conn, _, err := websocket.Dial(ctx, upgrade, &websocket.DialOptions{HTTPHeader: h})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.CloseNow()
		owner.do("DELETE", "/api/me/app-sessions/"+p.SessionID, nil).want(t, 200, "remove app with socket")
		h.Set("DPoP", app.dpop("GET", web.URL+livepush.Path, p.AccessToken))
		_, res, err = websocket.Dial(ctx, upgrade, &websocket.DialOptions{HTTPHeader: h})
		if err == nil || res == nil || res.StatusCode != 401 {
			t.Fatal("removed app could still open a live socket")
		}
	})
}

// An app that renews its access token keeps its live socket, one that does not
// loses it when the token ends, and one that was signed out at once (#3425).
func TestAnAppsLiveSocketLastsAsLongAsItsNewestAccessToken(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		ls.setup()
		app := newPhoneApp(ls.server)
		open := func(p appsession.Pair) *sock {
			t.Helper()
			target := "http" + strings.TrimPrefix(ls.url, "ws")
			s, status := ls.dialWithHeaders(ls.url, http.Header{"Authorization": {"DPoP " + p.AccessToken}, "DPoP": {app.dpop("GET", target, p.AccessToken)}})
			if s == nil {
				t.Fatalf("refused with %d", status)
			}
			return s
		}
		stays := func(s *sock, why string) {
			t.Helper()
			for end := time.Now().Add(4 * livePushCheckEvery); time.Now().Before(end); {
				if _, closed, reason := next(t, s, livePushCheckEvery); closed {
					t.Fatalf("%s: closed (%s)", why, reason)
				}
			}
		}
		p := passwordTokens(t, app.password("olivia", ownerPassword))
		s := open(p)
		for range 3 {
			ls.clock.Add(appsession.AccessLifetime - time.Minute)
			p = phoneTokens(t, app.refresh(p.RefreshToken).want(t, 200, "renewed").data())
			stays(s, "renewed a minute before the end")
		}
		ls.clock.Add(appsession.AccessLifetime)
		waitClosed(t, s, "after the newest token ended")

		p = phoneTokens(t, app.refresh(p.RefreshToken).want(t, 200, "renewed after the end").data())
		s = open(p)
		app.request("DELETE", "/api/me/app-sessions/"+p.SessionID, p.AccessToken, "", nil).want(t, 200, "signed out")
		waitClosed(t, s, "after the sign-out")
	})
}

func TestAppAssociationsShareSettingsUntilAChange(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServer(t, db, nil)
		owner := server.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		visitor := secureClient(server, "192.0.2.24")
		var reads atomic.Int32
		defer db.SetQueryHook(func(_ context.Context, query string) {
			if strings.Contains(query, "SELECT value FROM server_config WHERE key =") {
				reads.Add(1)
			}
		})()
		apple := func() string {
			return string(visitor.do("GET", "/.well-known/apple-app-site-association", nil).want(t, 200, "Apple association").raw)
		}
		apple()
		visitor.do("GET", "/.well-known/assetlinks.json", nil).want(t, 200, "Android association")
		apple()
		if count := reads.Load(); count != 1 {
			t.Errorf("expected one settings read for both apps, got %d", count)
		}
		owner.do("PATCH", "/api/settings/apps", map[string]any{"ios_team_id": "AB12CD34EF"}).want(t, 200, "change app settings")
		if !strings.Contains(apple(), "AB12CD34EF.org.neopbx.app") {
			t.Error("the Apple association missed the saved change")
		}
		if err := store.PutConfigProved(t.Context(), db, signinproof.ForTest(), "apps.associations", `{"ios_team_id":"CD34EF56GH"}`, time.Now()); err != nil {
			t.Fatal(err)
		}
		server.clock.Add(4 * time.Second)
		if !strings.Contains(apple(), "CD34EF56GH.org.neopbx.app") {
			t.Error("the Apple association stayed stale beyond the cache lifetime")
		}
	})
}

func TestAppDiscoveryAndAssociations(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		provider := idp(t, s)
		addProvider(t, owner, provider, nil)

		plain := s.client("198.51.100.75").do("GET", "/api/app/discovery", nil).want(t, 200, "http discovery").data()
		if plain["product"] != "NeoPBX" || plain["password"] != false || len(plain["providers"].([]any)) != 0 {
			t.Fatalf("plain HTTP discovery should refuse password and providers: %v", plain)
		}

		cert := sha256.Sum256([]byte("test Android certificate 2"))
		owner.do("PATCH", "/api/settings/apps", map[string]any{
			"ios_team_id":                 "AB12CD34EF",
			"android_sha256_fingerprints": []string{fmt.Sprintf("%X", cert)},
			"return_urls":                 []string{"org.neopbx.app:/sign-in", pbxOrigin + "/app/return"},
		}).want(t, 200, "save iOS and Android associations")

		sec := secureClient(s, "198.51.100.76")
		disc := sec.do("GET", "/api/app/discovery", nil).want(t, 200, "https discovery").data()
		if disc["product"] != "NeoPBX" || disc["password"] != true || disc["passkey"] != true {
			t.Fatalf("unexpected HTTPS discovery: %v", disc)
		}
		if len(disc["providers"].([]any)) != 1 {
			t.Fatalf("expected 1 provider in discovery: %v", disc["providers"])
		}
		platforms := fmt.Sprint(disc["passkey_platforms"])
		for _, want := range []string{"desktop", "ios", "android"} {
			if !strings.Contains(platforms, want) {
				t.Fatalf("missing platform %s in %s", want, platforms)
			}
		}
		apple := sec.do("GET", "/.well-known/apple-app-site-association", nil).want(t, 200, "apple association")
		if !strings.Contains(string(apple.raw), "AB12CD34EF.org.neopbx.app") || !strings.Contains(string(apple.raw), `"/app/return"`) {
			t.Fatalf("unexpected AASA: %s", apple.raw)
		}
		android := sec.do("GET", "/.well-known/assetlinks.json", nil).want(t, 200, "android association")
		if !strings.Contains(string(android.raw), "delegate_permission/common.handle_all_urls") {
			t.Fatalf("Android association missing App Links relation: %s", android.raw)
		}
	})
}

var confirmAttr = regexp.MustCompile(`data-(ticket|csrf)="([^"]*)"`)

// confirmProviderSignIn answers the confirmation page of an app sign-in
// through a provider in the browser that shows it, as its script does, and
// returns where the browser goes next.
func confirmProviderSignIn(t *testing.T, browser *client, page answer, approve bool) string {
	t.Helper()
	attrs := map[string]string{}
	for _, m := range confirmAttr.FindAllStringSubmatch(string(page.raw), -1) {
		attrs[m[1]] = html.UnescapeString(m[2])
	}
	if attrs["ticket"] == "" || attrs["csrf"] == "" {
		t.Fatalf("no confirmation in the page: %s", page.raw)
	}
	res := browser.send("POST", "/api/app/sign-in/provider/confirm", map[string]any{"ticket": attrs["ticket"], "approve": approve}, attrs["csrf"])
	res.want(t, 200, "confirm app sign-in")
	return res.data()["location"].(string)
}

// The browser half of an app sign-in through a provider never finishes on
// its own: the provider is asked for a fresh sign-in, and the person sees
// which install is signing in and says yes before the code goes out.
func TestAppProviderSignInWaitsForThePersonsConfirmation(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		provider := idp(t, s)
		id := addProvider(t, owner, provider, nil)
		const scheme = "org.neopbx.app:/sign-in"
		start := func(state string) (*phoneApp, string) {
			a := newPhoneApp(s)
			digest := sha256.Sum256([]byte(strings.Repeat("w", 43)))
			res := a.request("POST", "/api/app/sign-in/provider/start", "", "", map[string]any{
				"provider_id": id, "return_url": scheme, "state": state,
				"code_challenge": base64.RawURLEncoding.EncodeToString(digest[:]), "install": appInstall,
			}).want(t, 200, "provider start")
			u, _ := url.Parse(res.data()["browser_url"].(string))
			return a, u.RequestURI()
		}
		fragment := func(loc string) url.Values {
			t.Helper()
			if !strings.HasPrefix(loc, scheme+"#") {
				t.Fatalf("not the app's return address: %s", loc)
			}
			v, _ := url.ParseQuery(strings.TrimPrefix(loc, scheme+"#"))
			return v
		}

		// The browser link works once.
		_, link := start("state-confirm-single-use")
		browser := secureClient(s, "192.0.2.141")
		next := browser.do("GET", link, nil).want(t, 302, "browser goes to provider")
		if loc := secureClient(s, "192.0.2.142").do("GET", link, nil).want(t, 302, "second use of the link").header.Get("Location"); !strings.HasPrefix(loc, "/login?error=") {
			t.Fatalf("a used browser link went on to %s", loc)
		}

		// The page names the install and the account, and has no code in it.
		provider.Next(mira)
		page := browser.do("GET", browse(t, next.header.Get("Location")).RequestURI(), nil).want(t, 200, "confirmation page")
		body := string(page.raw)
		if !strings.Contains(body, appInstall["name"]) || !strings.Contains(body, mira.Username) {
			t.Fatalf("the page does not say which install and account sign in: %s", body)
		}
		if csp := page.header.Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
			t.Fatalf("the page can be framed: %q", csp)
		}

		// Cancel: the app hears so, and the ticket is used up.
		params := fragment(confirmProviderSignIn(t, browser, page, false))
		if params.Get("error") != "sign_in_cancelled" || params.Get("state") != "state-confirm-single-use" || params.Has("code") {
			t.Fatalf("cancel answered %v", params)
		}
		ticket := confirmAttr.FindStringSubmatch(body)[2]
		browser.send("POST", "/api/app/sign-in/provider/confirm", map[string]any{"ticket": ticket, "approve": true},
			confirmAttr.FindAllStringSubmatch(body, -1)[1][2]).want(t, 400, "a used confirmation")

		// A write without the page's CSRF token is refused.
		_, link = start("state-confirm-csrf")
		browser = secureClient(s, "192.0.2.143")
		next = browser.do("GET", link, nil).want(t, 302, "browser goes to provider")
		provider.Next(mira)
		page = browser.do("GET", browse(t, next.header.Get("Location")).RequestURI(), nil).want(t, 200, "confirmation page")
		attrs := confirmAttr.FindAllStringSubmatch(string(page.raw), -1)
		browser.send("POST", "/api/app/sign-in/provider/confirm", map[string]any{"ticket": attrs[0][2], "approve": true}, "").
			want(t, 403, "confirmation without a CSRF token")

		// The confirmation expires after five minutes.
		s.clock.Add(5*time.Minute + time.Second)
		browser.send("POST", "/api/app/sign-in/provider/confirm", map[string]any{"ticket": attrs[0][2], "approve": true}, attrs[1][2]).
			want(t, 400, "an expired confirmation")

		// The browser link expires after two minutes.
		_, link = start("state-confirm-late-link")
		s.clock.Add(2*time.Minute + time.Second)
		if loc := secureClient(s, "192.0.2.145").do("GET", link, nil).want(t, 302, "late link").header.Get("Location"); !strings.HasPrefix(loc, "/login?error=") {
			t.Fatalf("an expired browser link went on to %s", loc)
		}
	})
}

func TestAppProviderFailureReturnsToRegisteredApp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		provider := idp(t, s)
		id := addProvider(t, owner, provider, nil)
		a := newPhoneApp(s)
		verifier := strings.Repeat("z", 43)
		digest := sha256.Sum256([]byte(verifier))
		const scheme = "org.neopbx.app:/sign-in"
		const state = "test-state-provider-refused"
		start := a.request("POST", "/api/app/sign-in/provider/start", "", "", map[string]any{
			"provider_id": id, "return_url": scheme, "state": state,
			"code_challenge": base64.RawURLEncoding.EncodeToString(digest[:]), "install": appInstall,
		}).want(t, 200, "provider start")
		u, _ := url.Parse(start.data()["browser_url"].(string))
		browser := secureClient(s, "192.0.2.133")
		next := browser.do("GET", u.RequestURI(), nil).want(t, 302, "browser goes to provider")
		providerURL, _ := url.Parse(next.header.Get("Location"))
		oidcState := providerURL.Query().Get("state")
		cb := browser.do("GET", "/api/auth/oidc/callback?error=access_denied&state="+url.QueryEscape(oidcState), nil).want(t, 302, "provider denied")
		loc := cb.header.Get("Location")
		if !strings.HasPrefix(loc, scheme+"#") {
			t.Fatalf("provider denial did not return to registered app: %s", loc)
		}
		params, _ := url.ParseQuery(strings.TrimPrefix(loc, scheme+"#"))
		if params.Get("error") != "provider_refused" || params.Get("state") != state {
			t.Fatalf("unexpected denial fragment: %s", loc)
		}
	})
}

func TestAppEnrolmentSecondFactorImpersonationAndToken(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_LOGIN_MAX_FAILURES": "2"})
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		targetID := s.addUser(owner, "alice", "", "user")

		// Reject SIP-unsafe install names at sign-in.
		badApp := newPhoneApp(s)
		badApp.request("POST", "/api/app/sign-in/password", "", "", map[string]any{
			"username": "alice", "password": "alice-password",
			"install": map[string]string{"name": `Bad "Phone";`, "kind": "mobile"},
		}).want(t, 400, "unsafe install name")

		// Impersonating an admin cannot create an enrolment or manage the target's app sessions.
		owner.do("POST", "/api/impersonation/start", map[string]string{"user_id": targetID, "reason": "support"}).want(t, 200, "start impersonation")
		owner.do("POST", "/api/me/app-enrolments", map[string]string{}).want(t, 403, "impersonation cannot enrol")
		owner.do("GET", "/api/me/app-sessions", nil).want(t, 403, "impersonation cannot list own app sessions")
		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop impersonation")

		// API token enrolment needs a full writable token and password confirmation, and enforces lockout.
		fullTok := owner.do("POST", "/api/tokens", map[string]any{"name": "cli", "full": true}).want(t, 201, "full token").data()["token"].(string)
		scopedTok := owner.do("POST", "/api/tokens", map[string]any{"name": "scoped", "permissions": []string{"account.view"}}).want(t, 201, "scoped token").data()["token"].(string)
		scoped := secureClient(s, "198.51.100.78")
		scoped.bearer = scopedTok
		scoped.do("POST", "/api/me/app-enrolments", map[string]string{"password": ownerPassword}).want(t, 403, "scoped token refused")
		cli := secureClient(s, "198.51.100.79")
		cli.bearer = fullTok
		cli.do("POST", "/api/me/app-enrolments", map[string]string{"password": ownerPassword, "name": "CLI phone"}).want(t, 201, "full token enrol")
		s.clock.Add(time.Second)
		for range 2 {
			cli.do("POST", "/api/me/app-enrolments", map[string]string{"password": "wrong"}).want(t, 403, "wrong password")
		}
		locked := cli.do("POST", "/api/me/app-enrolments", map[string]string{"password": ownerPassword}).want(t, 429, "locked out")
		if locked.header.Get("Retry-After") == "" {
			t.Fatal("missing Retry-After on step-up lockout")
		}

		// Require second factor blocks local accounts without one on password sign-in, enrolment issue and redemption.
		s.clock.Add(20 * time.Minute)
		owner.stepUp(ownerPassword)
		aliceBrowser := secureClient(s, "192.0.2.141")
		aliceBrowser.do("POST", "/api/auth/login", map[string]string{"username": "alice", "password": "alice-password"}).want(t, 200, "alice login")
		preLink := aliceBrowser.do("POST", "/api/me/app-enrolments", map[string]string{}).want(t, 201, "pre-policy enrolment").data()["link"].(string)
		u, _ := url.Parse(preLink)
		preParams, _ := url.ParseQuery(u.Fragment)

		owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": true}).want(t, 200, "require 2fa")
		a := newPhoneApp(s)
		a.password("alice", "alice-password").want(t, 403, "password sign-in needs 2fa enrolment")
		aliceBrowser.do("POST", "/api/me/app-enrolments", map[string]string{}).want(t, 403, "issue enrolment needs 2fa")
		a.request("POST", "/api/app/sign-in/enrolment", "", "", map[string]any{"secret": preParams.Get("secret"), "install": appInstall}).
			want(t, 401, "redeem pre-policy enrolment blocked when 2fa required")
	})
}

func TestAppSIPSocketRequiresProofAndEndsOnRemoval(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"sip"}})
			if err != nil {
				return
			}
			for {
				typ, data, err := c.Read(context.Background())
				if err != nil {
					return
				}
				_ = c.Write(context.Background(), typ, append([]byte("ok "), data...))
			}
		}))
		defer ast.Close()

		s := newServerWith(t, db, nil, func(o *Options) {
			o.WebCaller = sipws.Options{Upstream: "ws" + strings.TrimPrefix(ast.URL, "http") + "/ws", CheckEvery: 20 * time.Millisecond}
		})
		owner := s.setup()
		owner.https = true
		ownerID := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{
			"number": "208", "name": "Olivia", "department_id": defaultDepartment(t, owner), "account_id": ownerID,
		}).want(t, 201, "extension")

		app := newPhoneApp(s)
		p := passwordTokens(t, app.password("olivia", ownerPassword))
		cred := app.request("POST", "/api/app/sip-credentials", p.AccessToken, "", nil).want(t, 200, "app sip creds").data()
		deviceID := cred["device_id"].(string)

		web := httptest.NewServer(s.srv)
		defer web.Close()
		target := web.URL + sipws.Path
		dialURL := "ws" + strings.TrimPrefix(web.URL, "http") + sipws.Path + "?device=" + deviceID
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		// Without DPoP proof: refused 401.
		_, resp, err := websocket.Dial(ctx, dialURL, &websocket.DialOptions{
			Subprotocols: []string{"sip"},
			HTTPHeader:   http.Header{"Authorization": {"DPoP " + p.AccessToken}},
		})
		if err == nil || resp == nil || resp.StatusCode != 401 {
			t.Fatalf("SIP socket without proof: err=%v resp=%v", err, resp)
		}

		// With valid DPoP proof: connects and proxies SIP keepalive.
		h := http.Header{
			"Authorization": {"DPoP " + p.AccessToken},
			"DPoP":          {app.dpop("GET", target, p.AccessToken)},
		}
		conn, _, err := websocket.Dial(ctx, dialURL, &websocket.DialOptions{Subprotocols: []string{"sip"}, HTTPHeader: h})
		if err != nil {
			t.Fatalf("SIP socket dial: %v", err)
		}
		defer conn.CloseNow()
		if err := conn.Write(ctx, websocket.MessageText, []byte("\r\n\r\n")); err != nil {
			t.Fatal(err)
		}
		_, msg, err := conn.Read(ctx)
		if err != nil || string(msg) != "ok \r\n\r\n" {
			t.Fatalf("unexpected SIP proxy echo: %q, %v", msg, err)
		}

		// Removing the app session closes the open SIP socket and blocks reconnects.
		owner.do("DELETE", "/api/me/app-sessions/"+p.SessionID, nil).want(t, 200, "remove app session")
		if _, _, err := conn.Read(ctx); websocket.CloseStatus(err) != sipws.CloseSignedOut && websocket.CloseStatus(err) != sipws.CloseDeviceGone {
			t.Fatalf("expected SIP socket close on removal, got %v", err)
		}
		h.Set("DPoP", app.dpop("GET", target, p.AccessToken))
		_, resp, err = websocket.Dial(ctx, dialURL, &websocket.DialOptions{Subprotocols: []string{"sip"}, HTTPHeader: h})
		if err == nil || resp == nil || resp.StatusCode != 401 {
			t.Fatalf("revoked app reopened SIP socket: err=%v resp=%v", err, resp)
		}
	})
}

func TestAppSessionAndOwnDeviceAreOne(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		ownerID := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{
			"number": "209", "name": "Olivia", "department_id": defaultDepartment(t, owner), "account_id": ownerID,
		}).want(t, 201, "extension")

		mobileApp := newPhoneApp(s)
		mp := passwordTokens(t, mobileApp.request("POST", "/api/app/sign-in/password", "", "", map[string]any{
			"username": "olivia", "password": ownerPassword,
			"install": map[string]string{"name": "Olivia Pixel", "kind": "mobile"},
		}))
		mCred := mobileApp.request("POST", "/api/app/sip-credentials", mp.AccessToken, "", nil).want(t, 200, "mobile sip creds").data()
		if mCred["device_name"] != "Olivia Pixel" || mCred["client_kind"] != "mobile" {
			t.Fatalf("unexpected mobile sip credentials metadata: %v", mCred)
		}
		mDevID := mCred["device_id"].(string)

		desktopApp := newPhoneApp(s)
		dp := passwordTokens(t, desktopApp.request("POST", "/api/app/sign-in/password", "", "", map[string]any{
			"username": "olivia", "password": ownerPassword,
			"install": map[string]string{"name": "Olivia Laptop", "kind": "desktop"},
		}))
		dCred := desktopApp.request("POST", "/api/app/sip-credentials", dp.AccessToken, "", nil).want(t, 200, "desktop sip creds").data()
		if dCred["device_name"] != "Olivia Laptop" || dCred["client_kind"] != "desktop" {
			t.Fatalf("unexpected desktop sip credentials metadata: %v", dCred)
		}
		dDevID := dCred["device_id"].(string)

		// Both app installs appear as own devices in /api/me/devices (readable from browser and app token).
		findDev := func(items []any, id string) map[string]any {
			for _, raw := range items {
				row := raw.(map[string]any)
				if row["id"] == id {
					return row
				}
			}
			return nil
		}
		devs := mobileApp.request("GET", "/api/me/devices", mp.AccessToken, "", nil).want(t, 200, "list own devices from app").items()
		mRow := findDev(devs, mDevID)
		if mRow == nil || mRow["own"] != true || mRow["kind"] != "app" || mRow["client_kind"] != "mobile" || mRow["name"] != "Olivia Pixel" || mRow["last_seen_at"] == nil {
			t.Fatalf("mobile app missing or wrong in /api/me/devices: %v", mRow)
		}
		dRow := findDev(devs, dDevID)
		if dRow == nil || dRow["own"] != true || dRow["kind"] != "web" || dRow["client_kind"] != "desktop" || dRow["name"] != "Olivia Laptop" || dRow["last_seen_at"] == nil {
			t.Fatalf("desktop app missing or wrong in /api/me/devices: %v", dRow)
		}

		// Renaming the device under /api/me/devices updates the linked app session's name too.
		owner.do("PATCH", "/api/me/devices/"+mDevID, map[string]string{"name": "Work Phone"}).want(t, 200, "rename app device")
		sessions := owner.do("GET", "/api/me/app-sessions", nil).want(t, 200, "app sessions after rename").items()
		foundRenamed := false
		for _, raw := range sessions {
			row := raw.(map[string]any)
			if row["id"] == mp.SessionID {
				foundRenamed = row["name"] == "Work Phone" && row["device_id"] == mDevID
			}
		}
		if !foundRenamed {
			t.Fatalf("renaming /api/me/devices did not rename app session: %v", sessions)
		}

		// A browser session cannot fetch or rotate an app install's SIP credentials via app_<session_id>.
		if res := owner.do("POST", "/api/webcaller/credentials", map[string]any{
			"client_id": "app_" + mp.SessionID, "client_kind": "web", "client_name": "Web",
		}); res.status != 400 || res.code() != "client_invalid" {
			t.Fatalf("browser session claimed app_<session_id> credentials: %d %s", res.status, res.raw)
		}

		// Signing in again on the same install key preserves the device's renamed label on both views.
		mp = passwordTokens(t, mobileApp.request("POST", "/api/app/sign-in/password", "", "", map[string]any{
			"username": "olivia", "password": ownerPassword,
			"install": map[string]string{"name": "Olivia Pixel", "kind": "mobile"},
		}))
		for _, raw := range owner.do("GET", "/api/me/app-sessions", nil).want(t, 200, "sessions after re-sign-in").items() {
			row := raw.(map[string]any)
			if row["id"] == mp.SessionID && row["name"] != "Work Phone" {
				t.Fatalf("re-sign-in overwrote renamed device label on app session: %v", row)
			}
		}

		// A browser session cannot open the SIP socket of an app-session-bound device.
		web := httptest.NewServer(s.srv)
		defer web.Close()
		var cookieParts []string
		for _, ck := range owner.cookies {
			cookieParts = append(cookieParts, ck.Name+"="+ck.Value)
		}
		jar := http.Header{"Cookie": {strings.Join(cookieParts, "; ")}, "Origin": {web.URL}}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(web.URL, "http")+sipws.Path+"?device="+mDevID, &websocket.DialOptions{
			Subprotocols: []string{"sip"}, HTTPHeader: jar,
		})
		if err == nil || resp == nil || resp.StatusCode == 101 {
			t.Fatalf("browser cookie opened app session SIP device: err=%v resp=%v", err, resp)
		}

		// Removing the device via /api/me/devices ends the linked app session, revokes its tokens and writes an audit entry.
		owner.do("DELETE", "/api/me/devices/"+mDevID, nil).want(t, 200, "remove app via /api/me/devices")
		mobileApp.request("GET", "/api/me", mp.AccessToken, "", nil).want(t, 401, "access ended when device removed")
		mobileApp.refresh(mp.RefreshToken).want(t, 401, "refresh ended when device removed")
		if findDev(owner.do("GET", "/api/me/devices", nil).want(t, 200, "devices after delete").items(), mDevID) != nil {
			t.Fatal("removed mobile device still listed")
		}
		for _, raw := range owner.do("GET", "/api/me/app-sessions", nil).want(t, 200, "sessions after device delete").items() {
			if raw.(map[string]any)["id"] == mp.SessionID {
				t.Fatal("app session survived /api/me/devices deletion")
			}
		}
		removedAudit := owner.do("GET", "/api/audit-log?action=app_session.removed&target_id="+mp.SessionID, nil).want(t, 200, "device removal audit").items()
		if len(removedAudit) != 1 {
			t.Fatalf("missing app_session.removed audit entry after /api/me/devices delete: %v", removedAudit)
		}

		// A lower-ranked admin with device.edit cannot delete the owner's app-linked device to end their session.
		s.addUser(owner, "deptadmin", "", "group_admin")
		adminBrowser := secureClient(s, "192.0.2.170")
		adminBrowser.do("POST", "/api/auth/login", map[string]string{"username": "deptadmin", "password": "deptadmin-password"}).want(t, 200, "group admin login")
		adminBrowser.do("DELETE", "/api/devices/"+dDevID, nil).want(t, 403, "lower-ranked admin cannot kill owner app session via device delete")
		desktopApp.request("GET", "/api/me", dp.AccessToken, "", nil).want(t, 200, "owner desktop app survived refused delete")

		// Admin rename via /api/devices updates the linked app session's name too.
		owner.do("PATCH", "/api/devices/"+dDevID, map[string]string{"name": "Desk Mac"}).want(t, 200, "admin rename app device")
		renamedByAdmin := false
		for _, raw := range owner.do("GET", "/api/me/app-sessions", nil).want(t, 200, "sessions after admin device rename").items() {
			row := raw.(map[string]any)
			if row["id"] == dp.SessionID && row["name"] == "Desk Mac" {
				renamedByAdmin = true
			}
		}
		if !renamedByAdmin {
			t.Fatal("PATCH /api/devices did not update linked app session name")
		}

		// Removing the app session via /api/me/app-sessions removes the linked device from /api/me/devices.
		owner.do("DELETE", "/api/me/app-sessions/"+dp.SessionID, nil).want(t, 200, "remove desktop app session")
		if findDev(owner.do("GET", "/api/me/devices", nil).want(t, 200, "devices after session delete").items(), dDevID) != nil {
			t.Fatal("desktop device survived /api/me/app-sessions deletion")
		}

		// Owner deleting a managed user's app-linked device via /api/devices ends their app session and writes app_session.removed.
		userID := s.addUser(owner, "memberapp", "", "user")
		memberExtID := owner.do("POST", "/api/extensions", map[string]any{
			"number": "210", "name": "Member", "department_id": defaultDepartment(t, owner), "account_id": userID,
		}).want(t, 201, "member extension").data()["id"].(string)
		memberApp := newPhoneApp(s)
		up := passwordTokens(t, memberApp.password("memberapp", "memberapp-password"))
		uDevID := memberApp.request("POST", "/api/app/sip-credentials", up.AccessToken, "", nil).want(t, 200, "member sip creds").data()["device_id"].(string)
		owner.do("DELETE", "/api/devices/"+uDevID, nil).want(t, 200, "owner deletes user app device")
		memberApp.request("GET", "/api/me", up.AccessToken, "", nil).want(t, 401, "user app access ended on admin device delete")
		memberApp.refresh(up.RefreshToken).want(t, 401, "user app refresh ended on admin device delete")
		if len(owner.do("GET", "/api/audit-log?action=app_session.removed&target_id="+up.SessionID, nil).want(t, 200, "admin device delete audit").items()) != 1 {
			t.Fatal("missing app_session.removed audit entry after admin /api/devices delete")
		}

		// Reassigning an extension to another person removes the previous person's app calling device without ending their app session.
		up2 := passwordTokens(t, memberApp.password("memberapp", "memberapp-password"))
		movedDevID := memberApp.request("POST", "/api/app/sip-credentials", up2.AccessToken, "", nil).want(t, 200, "member sip creds before move").data()["device_id"].(string)
		otherID := s.addUser(owner, "otherapp", "", "user")
		owner.do("PATCH", "/api/extensions/"+memberExtID, map[string]any{"account_id": otherID}).want(t, 200, "reassign extension")
		otherBrowser := secureClient(s, "192.0.2.171")
		otherBrowser.do("POST", "/api/auth/login", map[string]string{"username": "otherapp", "password": "otherapp-password"}).want(t, 200, "other user login")
		if findDev(otherBrowser.do("GET", "/api/me/devices", nil).want(t, 200, "other user own devices").items(), movedDevID) != nil {
			t.Fatal("reassigned extension leaked previous user's app calling device to new user")
		}
		memberApp.request("GET", "/api/me", up2.AccessToken, "", nil).want(t, 200, "previous user's app session stays signed in")
		owner.do("POST", "/api/extensions", map[string]any{
			"number": "211", "name": "Member New", "department_id": defaultDepartment(t, owner), "account_id": userID,
		}).want(t, 201, "new extension for previous user")
		newDevID := memberApp.request("POST", "/api/app/sip-credentials", up2.AccessToken, "", nil).want(t, 200, "member sip creds on new extension").data()["device_id"].(string)
		if newDevID == movedDevID {
			t.Fatalf("expected fresh calling device on new extension, got old %s", newDevID)
		}
	})
}

func TestAppStepUpSecondFactorLockout(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_LOGIN_MAX_FAILURES": "2"})
		owner := s.setup()
		owner.https = true
		totp := owner.do("POST", "/api/me/second-factor/totp", nil).want(t, 200, "TOTP setup").data()["secret"].(string)
		code, _ := auth.TOTPCode(totp, s.clock.Now())
		owner.do("POST", "/api/me/second-factor/totp/confirm", map[string]string{"code": code}).want(t, 200, "confirm TOTP")
		s.clock.Add(30 * time.Second)

		app := newPhoneApp(s)
		ch := app.password("olivia", ownerPassword).want(t, 200, "app password").data()["challenge"]
		code, _ = auth.TOTPCode(totp, s.clock.Now())
		p := phoneTokens(t, app.request("POST", "/api/app/sign-in/second-factor", "", "",
			map[string]any{"challenge": ch, "code": code, "install": appInstall}).want(t, 200, "app 2fa").data())
		s.clock.Add(30 * time.Second)

		// Wrong second-factor codes with the right password must accumulate toward per-account lockout.
		for range 2 {
			app.request("POST", "/api/app/step-up", p.AccessToken, "",
				map[string]string{"password": ownerPassword, "code": "000000"}).want(t, 403, "wrong TOTP code on step-up")
		}
		validCode, _ := auth.TOTPCode(totp, s.clock.Now())
		locked := app.request("POST", "/api/app/step-up", p.AccessToken, "",
			map[string]string{"password": ownerPassword, "code": validCode}).want(t, 429, "locked out after repeated wrong 2fa codes")
		if locked.header.Get("Retry-After") == "" {
			t.Fatal("missing Retry-After on 2fa step-up lockout")
		}
	})
}

func TestAppSessionPushRegistrationLifecycleAndRemoval(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		_, apns := pushfake.Apple(t, nil)
		google, fcm := pushfake.Google(t, nil)
		nowFn := time.Now
		r, err := relay.New(relay.Options{MasterKey: make([]byte, 32), APNS: apns, FCM: fcm, Now: func() time.Time { return nowFn() }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
		if err != nil {
			t.Fatal(err)
		}
		up := httptest.NewTLSServer(r.Handler())
		t.Cleanup(up.Close)
		var mobile *mobilepush.Service
		s := newServerWith(t, db, nil, func(o *Options) {
			nowFn = o.Now
			var err error
			mobile, err = mobilepush.New(mobilepush.Options{DB: db, Secret: o.Secret, Now: o.Now, HTTP: up.Client()})
			if err != nil {
				t.Fatal(err)
			}
			o.MobilePush = mobile
		})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); mobile.Run(ctx) }()
		t.Cleanup(func() { cancel(); <-done })
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		owner.do("PATCH", pushSettingsPath, map[string]any{"mode": "own", "url": up.URL, "register": true}).want(t, 200, "register relay")

		department := defaultDepartment(t, owner)
		benID := s.addUser(owner, "ben", department, "user")
		owner.do("POST", "/api/extensions", map[string]any{
			"number": "215", "name": "Ben", "department_id": department, "account_id": benID,
		}).want(t, 201, "ben extension")
		chatID := owner.do("POST", "/api/chat/conversations", map[string]any{"kind": "direct", "account_id": benID}).want(t, 201, "chat").data()["id"].(string)

		// Helper to sign in a mobile install, fetch its SIP own-device, and register mobile push.
		enrolPush := func(name, tokChar string) (*phoneApp, appsession.Pair, string, string, string) {
			app := newPhoneApp(s)
			p := passwordTokens(t, app.request("POST", "/api/app/sign-in/password", "", "",
				map[string]any{"username": "ben", "password": "ben-password", "install": map[string]string{"name": name, "kind": "mobile"}}))
			sip := app.request("POST", "/api/app/sip-credentials", p.AccessToken, "", nil).want(t, 200, "app sip creds").data()
			devID := sip["device_id"].(string)
			sipPass := sip["password"].(string)
			cred := protocol.Handle() + protocol.Handle()
			app.headers["X-Neopbx-Sip-Password"] = sipPass
			app.request("PUT", "/api/me/devices/"+devID+"/push", p.AccessToken, "", pushRegistration(protocol.Android, strings.Repeat(tokChar, 64), cred)).want(t, 200, "register push with app session")
			delete(app.headers, "X-Neopbx-Sip-Password")
			return app, p, devID, sipPass, cred
		}
		assertPushGone := func(label, devID string) {
			t.Helper()
			waitMobile(t, label+" leaves wakeable set", func() bool { return !mobile.Wakeable(devID) })
			for _, table := range []string{"mobile_push_devices", "mobile_push_tokens", "mobile_push_pending"} {
				var count int
				if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM `+table+` WHERE device_id = ?`, devID).Scan(&count); err != nil || count != 0 {
					t.Fatalf("%s: %s still has %d rows (%v)", label, table, count, err)
				}
			}
		}

		// 1. Register push on app 1; verify isolation against another install and a browser session.
		app1, p1, dev1, pass1, cred1 := enrolPush("Ben Pixel", "a")
		if !mobile.Wakeable(dev1) {
			t.Fatal("app 1 device is not wakeable after push registration")
		}
		app2, p2, dev2, _, _ := enrolPush("Ben Spare", "b")
		app2.headers["X-Neopbx-Sip-Password"] = pass1
		app2.request("PUT", "/api/me/devices/"+dev1+"/push", p2.AccessToken, "", pushRegistration(protocol.Android, strings.Repeat("c", 64), cred1)).want(t, 404, "another app install cannot overwrite app 1 push")
		app2.request("DELETE", "/api/me/devices/"+dev1+"/push", p2.AccessToken, "", nil).want(t, 404, "another app install cannot remove app 1 push")
		delete(app2.headers, "X-Neopbx-Sip-Password")

		benBrowser := secureClient(s, "192.0.2.175")
		benBrowser.do("POST", "/api/auth/login", map[string]string{"username": "ben", "password": "ben-password"}).want(t, 200, "ben browser login")
		benBrowser.headers["X-Neopbx-Sip-Password"] = pass1
		benBrowser.do("PUT", "/api/me/devices/"+dev1+"/push", pushRegistration(protocol.Android, strings.Repeat("d", 64), cred1)).want(t, 404, "browser session cannot overwrite app 1 push")
		benBrowser.do("DELETE", "/api/me/devices/"+dev1+"/push", nil).want(t, 404, "browser session cannot remove app 1 push")
		delete(benBrowser.headers, "X-Neopbx-Sip-Password")

		// A message wakes both installs and creates pending items readable with the device credential.
		owner.do("POST", "/api/chat/conversations/"+chatID+"/messages", map[string]any{"body": "First ping"}).want(t, 201, "first message")
		waitMobile(t, "both app installs woken", func() bool { return len(google.Requests()) == 2 })
		dev1Client := s.client("192.0.2.176")
		dev1Client.headers["Authorization"] = "Device " + cred1
		if items := dev1Client.do("GET", "/api/me/devices/"+dev1+"/push/pending", nil).want(t, 200, "pending for app 1").items(); len(items) != 1 {
			t.Fatalf("app 1 pending items = %v, want 1", items)
		}

		// 2. Removing app 1 via DELETE /api/me/app-sessions/{id} removes its device, push registration and pending items.
		app1.request("DELETE", "/api/me/app-sessions/"+p1.SessionID, p1.AccessToken, "", nil).want(t, 200, "remove app 1 session")
		assertPushGone("DELETE /api/me/app-sessions", dev1)
		dev1Client.do("GET", "/api/me/devices/"+dev1+"/push/pending", nil).want(t, 401, "removed app 1 loses pending access")

		// Next message wakes only app 2, not removed app 1.
		owner.do("POST", "/api/chat/conversations/"+chatID+"/messages", map[string]any{"body": "Second ping"}).want(t, 201, "second message")
		waitMobile(t, "only app 2 woken", func() bool { return len(google.Requests()) == 3 })
		time.Sleep(50 * time.Millisecond)
		if got := len(google.Requests()); got != 3 {
			t.Fatalf("removed app 1 received another wake: got %d requests, want 3", got)
		}

		// 3. Removing app 2 via DELETE /api/me/devices/{id} removes its app session and push registration together.
		benBrowser.do("DELETE", "/api/me/devices/"+dev2, nil).want(t, 200, "remove app 2 via own-devices")
		assertPushGone("DELETE /api/me/devices", dev2)
		app2.request("GET", "/api/me", p2.AccessToken, "", nil).want(t, 401, "app 2 access ended")

		// 4. Refresh-token reuse revokes app 3 and removes its push registration.
		app3, p3, dev3, _, _ := enrolPush("Ben Tablet", "e")
		if !mobile.Wakeable(dev3) {
			t.Fatal("app 3 not wakeable")
		}
		p3Next := phoneTokens(t, app3.refresh(p3.RefreshToken).want(t, 200, "rotate app 3").data())
		app3.request("GET", "/api/me", p3Next.AccessToken, "", nil).want(t, 200, "use rotated app 3 pair")
		app3.refresh(p3.RefreshToken).want(t, 401, "reuse spent refresh token")
		assertPushGone("refresh reuse revocation", dev3)
	})
}

func TestAppEnrolmentCancelAndLiveEvent(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		s := ls.server
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		aliceID := s.addUser(owner, "alice", "", "user")

		alice := secureClient(s, "192.0.2.185")
		alice.do("POST", "/api/auth/login", map[string]string{"username": "alice", "password": "alice-password"}).want(t, 200, "alice login")

		secretOf := func(link string) string {
			t.Helper()
			u, err := url.Parse(link)
			if err != nil {
				t.Fatal(err)
			}
			params, err := url.ParseQuery(u.Fragment)
			if err != nil || params.Get("secret") == "" {
				t.Fatalf("bad enrolment link: %q", link)
			}
			return params.Get("secret")
		}

		// Cancel revokes an active enrolment immediately and is idempotent.
		link := alice.do("POST", "/api/me/app-enrolments", map[string]string{"name": "Cancelled phone"}).want(t, 201, "issue enrolment").data()["link"].(string)
		cancelledSecret := secretOf(link)
		alice.do("DELETE", "/api/me/app-enrolments", nil).want(t, 200, "cancel enrolment")
		alice.do("DELETE", "/api/me/app-enrolments", nil).want(t, 200, "cancel when none active")
		app := newPhoneApp(s)
		app.request("POST", "/api/app/sign-in/enrolment", "", "", map[string]any{"secret": cancelledSecret, "install": appInstall}).
			want(t, 401, "cancelled enrolment cannot be redeemed")
		if entries := owner.do("GET", "/api/audit-log?action=app_enrolment.cancelled", nil).want(t, 200, "cancel audit").items(); len(entries) != 1 {
			t.Fatalf("expected 1 app_enrolment.cancelled audit entry, got %v", entries)
		}

		// Scoped API tokens and impersonating admins cannot cancel an enrolment.
		scopedTok := owner.do("POST", "/api/tokens", map[string]any{"name": "scoped-cancel", "permissions": []string{"account.view"}}).want(t, 201, "scoped token").data()["token"].(string)
		scoped := secureClient(s, "198.51.100.88")
		scoped.bearer = scopedTok
		scoped.do("DELETE", "/api/me/app-enrolments", nil).want(t, 403, "scoped token cannot cancel enrolment")

		// Another ordinary account's socket and an impersonating admin's socket
		// must not receive Alice's app_enrolment.redeemed event.
		s.addUser(owner, "bob", "", "user")
		bob := secureClient(s, "192.0.2.186")
		bob.do("POST", "/api/auth/login", map[string]string{"username": "bob", "password": "bob-password"}).want(t, 200, "bob login")
		bobSock, status := ls.dial(bob)
		if bobSock == nil {
			t.Fatalf("dial bob socket: status %d", status)
		}

		owner.do("POST", "/api/impersonation/start", map[string]string{"user_id": aliceID, "reason": "check"}).want(t, 200, "start impersonation")
		owner.do("DELETE", "/api/me/app-enrolments", nil).want(t, 403, "impersonation cannot cancel enrolment")
		impersonatingSock, status := ls.dial(owner)
		if impersonatingSock == nil {
			t.Fatalf("dial impersonating socket: status %d", status)
		}

		aliceSock, status := ls.dial(alice)
		if aliceSock == nil {
			t.Fatalf("dial alice socket: status %d", status)
		}

		// Issue and redeem an enrolment for Alice.
		activeLink := alice.do("POST", "/api/me/app-enrolments", map[string]string{}).want(t, 201, "issue active enrolment").data()["link"].(string)
		activeSecret := secretOf(activeLink)
		p := phoneTokens(t, app.request("POST", "/api/app/sign-in/enrolment", "", "", map[string]any{
			"secret":  activeSecret,
			"install": map[string]string{"name": "Alice Pixel 9", "kind": "mobile"},
		}).want(t, 200, "redeem enrolment").data())

		// Alice's socket must receive app_enrolment.redeemed with no secrets.
		var frame string
		select {
		case frame = <-aliceSock.frames:
		case <-time.After(3 * time.Second):
			t.Fatal("alice socket did not receive app_enrolment.redeemed")
		}
		for _, forbidden := range []string{activeSecret, p.AccessToken, p.RefreshToken, "neopbx://enrol"} {
			if strings.Contains(frame, forbidden) {
				t.Fatalf("live event leaked secret material: %s", frame)
			}
		}
		var ev struct {
			Type      string `json:"type"`
			Enrolment struct {
				SessionID string `json:"session_id"`
				Name      string `json:"name"`
				Kind      string `json:"kind"`
			} `json:"enrolment"`
		}
		if err := json.Unmarshal([]byte(frame), &ev); err != nil {
			t.Fatalf("decode event %s: %v", frame, err)
		}
		if ev.Type != "app_enrolment.redeemed" || ev.Enrolment.SessionID != p.SessionID ||
			ev.Enrolment.Name != "Alice Pixel 9" || ev.Enrolment.Kind != "mobile" {
			t.Fatalf("unexpected live event: %s", frame)
		}

		// Neither Bob's socket nor the impersonating admin's socket receives the event.
		for label, sock := range map[string]*sock{"bob": bobSock, "impersonating admin": impersonatingSock} {
			select {
			case got, ok := <-sock.frames:
				if ok && strings.Contains(got, "app_enrolment") {
					t.Fatalf("%s socket received alice's enrolment event: %s", label, got)
				}
			case <-time.After(350 * time.Millisecond):
			}
		}
		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop impersonation")
	})
}

func TestAppReturnPageHeadersLanguageAndFragmentSafety(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)

		anon := secureClient(s, "198.51.100.91")
		res := anon.do("GET", "/app/return", nil).want(t, 200, "app return page")
		if ct := res.header.Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Fatalf("Content-Type = %q, want text/html; charset=utf-8", ct)
		}
		if rp := res.header.Get("Referrer-Policy"); rp != "no-referrer" {
			t.Fatalf("Referrer-Policy = %q, want no-referrer", rp)
		}
		if cc := res.header.Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("Cache-Control = %q, want no-store", cc)
		}
		if xfo := res.header.Get("X-Frame-Options"); xfo != "DENY" {
			t.Fatalf("X-Frame-Options = %q, want DENY", xfo)
		}
		csp := res.header.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'none'", "connect-src 'none'", "base-uri 'none'", "form-action 'none'", "frame-ancestors 'none'", "script-src 'sha256-", "style-src 'sha256-"} {
			if !strings.Contains(csp, want) {
				t.Fatalf("CSP %q missing %q", csp, want)
			}
		}
		for _, bad := range []string{"unsafe-inline", "unsafe-eval", "http:", "https:"} {
			if strings.Contains(csp, bad) {
				t.Fatalf("CSP %q must not contain %q", csp, bad)
			}
		}
		body := string(res.raw)
		// Verify inline script and style SHA-256 hashes match the CSP header exactly.
		extractTag := func(tag string) string {
			t.Helper()
			start := strings.Index(body, "<"+tag+">")
			end := strings.Index(body, "</"+tag+">")
			if start < 0 || end < 0 || end <= start+len(tag)+2 {
				t.Fatalf("missing <%s> in body:\n%s", tag, body)
			}
			return body[start+len(tag)+2 : end]
		}
		script := extractTag("script")
		style := extractTag("style")
		scriptSum := sha256.Sum256([]byte(script))
		styleSum := sha256.Sum256([]byte(style))
		if !strings.Contains(csp, "script-src 'sha256-"+base64.StdEncoding.EncodeToString(scriptSum[:])+"'") {
			t.Fatalf("script hash mismatch in CSP %q", csp)
		}
		if !strings.Contains(csp, "style-src 'sha256-"+base64.StdEncoding.EncodeToString(styleSum[:])+"'") {
			t.Fatalf("style hash mismatch in CSP %q", csp)
		}
		// Page must never make network requests or send the fragment anywhere.
		for _, forbidden := range []string{"src=", "http://", "https://", "fetch(", "XMLHttpRequest", "sendBeacon", "WebSocket", "EventSource", "<form", "<img", "<iframe"} {
			if strings.Contains(body, forbidden) {
				t.Fatalf("return page contains forbidden %q:\n%s", forbidden, body)
			}
		}
		if !strings.Contains(body, `href="org.neopbx.app:/sign-in"`) || !strings.Contains(body, "Open NeoPBX") {
			t.Fatalf("return page missing default custom scheme button:\n%s", body)
		}

		// Serves the person's language, including RTL direction for Arabic.
		anon.headers["Accept-Language"] = "de"
		de := anon.do("GET", "/app/return", nil).want(t, 200, "German return page")
		if !strings.Contains(string(de.raw), `lang="de" dir="ltr"`) || !strings.Contains(string(de.raw), "NeoPBX öffnen") {
			t.Fatalf("German return page missing localized text:\n%s", de.raw)
		}
		anon.headers["Accept-Language"] = "ar"
		ar := anon.do("GET", "/app/return", nil).want(t, 200, "Arabic return page")
		if !strings.Contains(string(ar.raw), `lang="ar" dir="rtl"`) {
			t.Fatalf("Arabic return page missing RTL attribute:\n%s", ar.raw)
		}
		delete(anon.headers, "Accept-Language")

		// Custom reverse-domain scheme registered in app settings is used by the button.
		owner.do("PATCH", "/api/settings/apps", map[string]any{
			"return_urls": []string{"com.fernhill.pbx:/sign-in", pbxOrigin + "/app/return"},
		}).want(t, 200, "set custom return URLs")
		custom := anon.do("GET", "/app/return", nil).want(t, 200, "custom scheme return page")
		if !strings.Contains(string(custom.raw), `href="com.fernhill.pbx:/sign-in"`) {
			t.Fatalf("return page did not use registered custom scheme:\n%s", custom.raw)
		}
	})
}

func TestAppProviderSignInRateLimit(t *testing.T) {
	clara := fakeoidc.Person{
		Subject: "sub-clara", Username: "clara.weber", Email: "clara.weber@fernhill.test",
		EmailVerified: true, Name: "Clara Weber", Groups: []string{"staff"},
	}
	const scheme = "org.neopbx.app:/sign-in"

	startFlow := func(t *testing.T, s *server, provider *fakeoidc.Provider, providerID, ip string, person fakeoidc.Person, tag string) (*phoneApp, string, string, string) {
		t.Helper()
		a := newPhoneApp(s)
		a.client = secureClient(s, ip)
		verifier := strings.Repeat("v", 43) + tag
		digest := sha256.Sum256([]byte(verifier))
		state := "state-rate-limit-" + tag
		start := a.request("POST", "/api/app/sign-in/provider/start", "", "", map[string]any{
			"provider_id":    providerID,
			"return_url":     scheme,
			"state":          state,
			"code_challenge": base64.RawURLEncoding.EncodeToString(digest[:]),
			"install":        map[string]string{"name": "Phone " + tag, "kind": "mobile"},
		}).want(t, 200, "provider start "+tag)
		u, err := url.Parse(start.data()["browser_url"].(string))
		if err != nil {
			t.Fatal(err)
		}
		browser := secureClient(s, ip)
		next := browser.do("GET", u.RequestURI(), nil).want(t, 302, "browser ticket "+tag)
		provider.Next(person)
		callback := browse(t, next.header.Get("Location"))
		page := browser.do("GET", callback.RequestURI(), nil).want(t, 200, "oidc callback "+tag)
		raw := confirmProviderSignIn(t, browser, page, true)
		params, err := url.ParseQuery(strings.TrimPrefix(raw, scheme+"#"))
		if err != nil || params.Get("code") == "" || params.Get("state") != state {
			t.Fatalf("unexpected return location %q for %s", raw, tag)
		}
		return a, params.Get("code"), verifier, state
	}

	eachDB(t, func(t *testing.T, db *store.DB) {
		// Under the default login budget (10 per 15 minutes), three people behind one
		// NAT address can sign in sequentially via OIDC without tripping 429.
		sDefault := newServer(t, db, map[string]string{"NEOPBX_RATE_LIMIT_LOGIN": "10"})
		owner := sDefault.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		provider := fakeoidc.Start("neopbx-test", clientSecret, mira, ben, clara)
		provider.SetClock(sDefault.clock.Now)
		t.Cleanup(provider.Close)
		providerID := addProvider(t, owner, provider, nil)

		const officeIP = "198.51.100.88"
		for i, person := range []fakeoidc.Person{mira, ben, clara} {
			tag := fmt.Sprintf("default-%d", i+1)
			a, code, verifier, state := startFlow(t, sDefault, provider, providerID, officeIP, person, tag)
			pair := phoneTokens(t, a.request("POST", "/api/app/sign-in/provider/exchange", "", "", map[string]any{
				"return_url": scheme, "state": state, "code": code, "code_verifier": verifier,
			}).want(t, 200, "exchange "+tag).data())
			a.request("GET", "/api/me", pair.AccessToken, "", nil).want(t, 200, "signed in "+tag)
		}

		// With a tight budget of 3, each sign-in counts once (on start): all three
		// complete their exchange even at hits == Max, and the 4th start is refused.
		sTight := newServer(t, db, map[string]string{"NEOPBX_RATE_LIMIT_LOGIN": "3"})
		provider.SetClock(sTight.clock.Now)
		const tightIP = "198.51.100.89"
		for i, person := range []fakeoidc.Person{mira, ben, clara} {
			tag := fmt.Sprintf("tight-%d", i+1)
			a, code, verifier, state := startFlow(t, sTight, provider, providerID, tightIP, person, tag)
			pair := phoneTokens(t, a.request("POST", "/api/app/sign-in/provider/exchange", "", "", map[string]any{
				"return_url": scheme, "state": state, "code": code, "code_verifier": verifier,
			}).want(t, 200, "tight exchange "+tag).data())
			a.request("GET", "/api/me", pair.AccessToken, "", nil).want(t, 200, "tight signed in "+tag)
		}
		fourth := newPhoneApp(sTight)
		fourth.client = secureClient(sTight, tightIP)
		d4 := sha256.Sum256([]byte(strings.Repeat("w", 43)))
		res4 := fourth.request("POST", "/api/app/sign-in/provider/start", "", "", map[string]any{
			"provider_id": providerID, "return_url": scheme, "state": "state-rate-limit-fourth",
			"code_challenge": base64.RawURLEncoding.EncodeToString(d4[:]), "install": appInstall,
		})
		if res4.status != 429 || res4.code() != "login_rate_limited" {
			t.Fatalf("4th provider start = %d %s, want 429 login_rate_limited", res4.status, res4.raw)
		}

		// Failed exchanges still charge the login limiter and refuse once over budget.
		const failIP = "198.51.100.90"
		a, code, verifier, state := startFlow(t, sTight, provider, providerID, failIP, mira, "fail-1")
		// Budget is 3: start took slot 1. Two failed exchanges take slots 2 and 3.
		a.request("POST", "/api/app/sign-in/provider/exchange", "", "", map[string]any{
			"return_url": scheme, "state": state, "code": code, "code_verifier": strings.Repeat("y", 43),
		}).want(t, 401, "failed exchange 1 (wrong verifier)")
		a.request("POST", "/api/app/sign-in/provider/exchange", "", "", map[string]any{
			"return_url": scheme, "state": "wrong-state-value-1234", "code": code, "code_verifier": verifier,
		}).want(t, 401, "failed exchange 2 (wrong state)")
		// Third failed exchange crosses Max (slot 4 > 3) and trips 429.
		over := a.request("POST", "/api/app/sign-in/provider/exchange", "", "", map[string]any{
			"return_url": scheme, "state": "wrong-state-value-5678", "code": code, "code_verifier": verifier,
		})
		if over.status != 429 || over.code() != "login_rate_limited" {
			t.Fatalf("3rd failed exchange = %d %s, want 429 login_rate_limited", over.status, over.raw)
		}
		// While already over budget, even a subsequent exchange with valid credentials is refused.
		blocked := a.request("POST", "/api/app/sign-in/provider/exchange", "", "", map[string]any{
			"return_url": scheme, "state": state, "code": code, "code_verifier": verifier,
		})
		if blocked.status != 429 || blocked.code() != "login_rate_limited" {
			t.Fatalf("exchange while already rate-limited = %d %s, want 429 login_rate_limited", blocked.status, blocked.raw)
		}
	})
}
