package console

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings/fakesfu"
)

type extensionClients struct {
	person, full, scoped, other *client
	department, extension       string
}

func clientsForExtension(t *testing.T, db *store.DB, srv *server, multi bool) extensionClients {
	t.Helper()
	owner := srv.setup()
	sales := srv.department(owner, "Sales")
	mia := srv.addUser(owner, "mia", sales, "manager")
	main := defaultDepartment(t, owner)
	uma := srv.addUser(owner, "uma", main, "manager")
	add := func(number, account, department string) string {
		return owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": number, "department_id": department, "account_id": account}).want(t, 201, "extension").data()["id"].(string)
	}
	extension := add("301", mia, sales)
	add("201", uma, main)
	if multi {
		if err := db.SetConfig(t.Context(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
	}
	person := srv.login("mia", "mia-password", "192.0.2.31")
	other := srv.login("uma", "uma-password", "192.0.2.32")
	token := func(body map[string]any) *client {
		caller := srv.client("192.0.2.33")
		caller.bearer = person.do("POST", "/api/tokens", body).want(t, 201, "token").data()["token"].(string)
		return caller
	}
	return extensionClients{person: person, other: other, department: sales, extension: extension,
		full:   token(map[string]any{"name": "full", "full": true}),
		scoped: token(map[string]any{"name": "directory", "permissions": []string{"phonebook.view"}})}
}

type meetingDialer struct{ calls []string }

func (*meetingDialer) CheckDialOut(context.Context, string, string) error { return nil }
func (dialer *meetingDialer) DialOut(_ context.Context, extension, number, room string, participant *meetings.Participant) (string, error) {
	dialer.calls = append(dialer.calls, extension)
	return "test-channel", nil
}

func TestMeetingDialOutRequiresOwnExtension(t *testing.T) {
	for name, multi := range map[string]bool{"departments": false, "companies": true} {
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				sfu := fakesfu.New()
				t.Cleanup(sfu.Close)
				dialer := new(meetingDialer)
				srv := newServerWith(t, db, nil, func(opts *Options) {
					svc, err := meetings.New(meetings.Options{DB: db, Secret: opts.Secret, Settings: meetings.Settings{On: true, DialIn: true}})
					if err != nil {
						t.Fatal(err)
					}
					svc.SetSFU(&meetings.SFU{URL: sfu.URL, Key: fakesfu.Key, Secret: fakesfu.Secret})
					svc.SetDialer(dialer, func(ctx context.Context, account int64) (string, error) {
						ext, found, err := calling.ExtensionOfAccount(ctx, db, account)
						if !found {
							return "", err
						}
						return strconvID(ext.ID), nil
					})
					opts.Meetings = svc
				})
				users := clientsForExtension(t, db, srv, multi)
				meeting := users.person.do("POST", "/api/meetings", map[string]any{"title": "Sales", "allow_guests": true}).want(t, 201, "meeting").data()
				direct := "/api/meetings/" + meeting["id"].(string) + "/dial-out"
				page := "/api/meet/" + meeting["link"].(string)
				body := map[string]any{"number": "+493023125034"}
				users.other.do("POST", direct, body).want(t, 404, "another department")
				if reply := users.scoped.do("POST", direct, body); reply.status != 403 || reply.code() != "meeting_dial_out_refused" {
					t.Errorf("scoped direct dial: %d %s", reply.status, reply.code())
				}
				join := func(caller *client) string {
					return caller.do("POST", page+"/join", map[string]any{"name": "Mia"}).want(t, 201, "join").data()["key"].(string)
				}
				if info := users.scoped.do("GET", page, nil).want(t, 200, "meeting page").data(); info["role"] != meetings.RoleParticipant || info["viewer_name"] != "" {
					t.Errorf("scoped viewer: %v", info["role"])
				}
				guestKey := join(users.scoped)
				if reply := srv.client("192.0.2.34").withKey(guestKey).do("POST", page+"/dial-out", body); reply.status != 403 || reply.code() != "meeting_not_organiser" {
					t.Errorf("guest dial: %d %s", reply.status, reply.code())
				}
				key := join(users.full)
				for caller, allowed := range map[*client]bool{users.scoped: false, users.full: true, srv.client("192.0.2.35"): true} {
					state := caller.withKey(key).do("GET", page+"/me", nil).want(t, 200, "organiser state").data()["meeting"].(map[string]any)
					if offered := state["features"].(map[string]any)["dial_out"]; offered != allowed {
						t.Errorf("dial-out offered: %v, want %v", offered, allowed)
					}
				}
				if reply := users.scoped.withKey(key).do("POST", page+"/dial-out", body); reply.status != 403 || reply.code() != "meeting_dial_out_refused" {
					t.Errorf("scoped page dial: %d %s", reply.status, reply.code())
				}
				users.full.do("POST", direct, body).want(t, 201, "full token")
				users.person.withKey(key).do("POST", page+"/dial-out", body).want(t, 201, "organiser")
				if len(dialer.calls) != 2 || dialer.calls[0] != users.extension || dialer.calls[1] != users.extension {
					t.Errorf("extensions called from: %v", dialer.calls)
				}
			})
		})
	}
}

func TestCallQualityRequiresOwnExtensionAndInstall(t *testing.T) {
	for name, multi := range map[string]bool{"departments": false, "companies": true} {
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				srv := newServer(t, db, nil)
				users := clientsForExtension(t, db, srv, multi)
				const path = "/api/webcaller/quality"
				web := users.person.do("POST", "/api/webcaller/credentials", nil).want(t, 200, "web").data()["device_id"].(string)
				install := func(kind string) (string, func(map[string]any) answer) {
					app := newPhoneApp(srv)
					pair := passwordTokens(t, app.request("POST", "/api/app/sign-in/password", "", "", map[string]any{
						"username": "mia", "password": "mia-password", "install": map[string]string{"name": kind, "kind": kind},
					}))
					device := app.request("POST", "/api/app/sip-credentials", pair.AccessToken, "", nil).want(t, 200, kind).data()["device_id"].(string)
					return device, func(body map[string]any) answer { return app.request("POST", path, pair.AccessToken, "", body) }
				}
				phone, mobile := install("mobile")
				_, desktop := install("desktop")
				send := func(caller *client) func(map[string]any) answer {
					return func(body map[string]any) answer { return caller.do("POST", path, body) }
				}
				check := func(label, device string, refused, allowed func(map[string]any) answer) {
					t.Run(label, func(t *testing.T) {
						writeLeg(t, db, users.department, label, device, time.Now(), 30*time.Second, false)
						report := qualityReport(device, 30_000, "good")
						if reply := refused(report); reply.status != 404 || reply.code() != "call_quality_no_call" {
							t.Fatalf("expected no call, got %d %s", reply.status, reply.code())
						}
						allowed(report).want(t, 201, "own report")
					})
				}
				check("web-other", web, send(users.other), send(users.person))
				check("web-scoped", web, send(users.scoped), send(users.full))
				check("web-desktop", web, desktop, send(users.person))
				check("phone-other", phone, send(users.other), mobile)
				check("phone-scoped", phone, send(users.scoped), mobile)
				check("phone-desktop", phone, desktop, mobile)
				check("phone-browser", phone, send(users.person), mobile)
				check("phone-full", phone, send(users.full), mobile)
			})
		})
	}
}
