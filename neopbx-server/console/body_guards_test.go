package console

import (
	"encoding/json"
	"net"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func TestGuardsRunBeforeReadingJSON(t *testing.T) {
	for _, mode := range []string{"departments", "companies"} {
		t.Run(mode, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				server := newServer(t, db, map[string]string{"NEOPBX_BODY_LIMIT_BYTES": "1024"})
				owner := server.setup()
				if mode == "companies" {
					owner.stepUp(ownerPassword)
					owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
				}
				check := func(person *client, method, path string, size, status, read int) {
					t.Helper()
					body := &countingBody{left: size}
					request := httptest.NewRequest(method, path, body)
					request.ContentLength = int64(size)
					request.RemoteAddr = net.JoinHostPort(person.ip, "40000")
					request.Header.Set("Content-Type", "application/json")
					request.Header.Set("X-CSRF-Token", person.token())
					for _, cookie := range person.cookies {
						request.AddCookie(cookie)
					}
					response := httptest.NewRecorder()
					server.srv.ServeHTTP(response, request)
					if response.Code != status || body.read.Load() != int64(read) {
						t.Errorf("%s %s: %d and %d bytes read, want %d and %d", method, path, response.Code, body.read.Load(), status, read)
					}
				}
				anonymous := server.client("192.0.2.61")
				check(anonymous, "POST", "/api/auth/step-up", 512, 401, 0)
				var previous string
				for _, name := range []string{"sales", "support"} {
					department := server.department(owner, name)
					server.addUser(owner, name, department, "manager")
					member := server.addUser(owner, name+"user", department, "user")
					manager := server.login(name, name+"-password", "192.0.2.62")
					user := server.login(name+"user", name+"user-password", "192.0.2.63")
					path := "/api/users/" + member
					check(anonymous, "PATCH", path, 512, 401, 0)
					check(user, "PATCH", path, 2048, 403, 0)
					check(manager, "PATCH", path, 512, 400, 512)
					check(manager, "PATCH", path, 2048, 413, 1025)
					edit := map[string]any{"first_name": "Kim"}
					manager.do("PATCH", path, edit).want(t, 200, "edit own member")
					if previous != "" {
						manager.do("PATCH", previous, edit).want(t, 404, "other department")
					}
					previous = path
				}
			})
		})
	}
}

// The 413 and 415 answers of the request pipeline speak the request's
// language (#173).
func TestBodyGuardAnswersSpeakTheRequestLanguage(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServer(t, db, map[string]string{"NEOPBX_BODY_LIMIT_BYTES": "1024"})
		owner := server.setup()
		send := func(contentType, body string) (int, map[string]any) {
			t.Helper()
			request := httptest.NewRequest("POST", "/api/auth/step-up", strings.NewReader(body))
			request.RemoteAddr = net.JoinHostPort(owner.ip, "40000")
			request.Header.Set("Content-Type", contentType)
			request.Header.Set("Accept-Language", "de")
			request.Header.Set("X-CSRF-Token", owner.token())
			for _, cookie := range owner.cookies {
				request.AddCookie(cookie)
			}
			response := httptest.NewRecorder()
			server.srv.ServeHTTP(response, request)
			var answer map[string]any
			if err := json.Unmarshal(response.Body.Bytes(), &answer); err != nil {
				t.Fatalf("%d %s", response.Code, response.Body)
			}
			return response.Code, answer
		}
		status, answer := send("application/json", `{"password":"`+strings.Repeat("x", 2000)+`"}`)
		if text, _ := answer["error"].(string); status != 413 || answer["code"] != "body_too_large" || !strings.Contains(text, "Inhalt der Anfrage ist zu groß") {
			t.Errorf("large body: %d %v", status, answer)
		}
		status, answer = send("text/plain", "password=x")
		if text, _ := answer["error"].(string); status != 415 || answer["code"] != "json_required" || !strings.Contains(text, "muss JSON sein") {
			t.Errorf("wrong type: %d %v", status, answer)
		}
	})
}
