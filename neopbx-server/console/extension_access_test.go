package console

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings/fakesfu"
)

type extensionClients struct {
	person, full, scoped, other                        *client
	delegate, unassigned                               *client
	department, extension                              string
	otherDepartment, otherExtension, delegateExtension string
}

func clientsForExtension(t *testing.T, db *store.DB, srv *server, multi bool) extensionClients {
	t.Helper()
	owner := srv.setup()
	sales := srv.department(owner, "Sales")
	mia := srv.addUser(owner, "mia", sales, "manager")
	ben := srv.addUser(owner, "ben", sales, "manager")
	srv.addUser(owner, "eva", sales, "manager")
	main := defaultDepartment(t, owner)
	uma := srv.addUser(owner, "uma", main, "manager")
	add := func(number, account, department string) string {
		return owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": number, "department_id": department, "account_id": account}).want(t, 201, "extension").data()["id"].(string)
	}
	extension := add("301", mia, sales)
	otherExtension := add("201", uma, main)
	delegateExtension := add("302", ben, sales)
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
		otherDepartment: main, otherExtension: otherExtension, delegateExtension: delegateExtension,
		delegate: srv.login("ben", "ben-password", "192.0.2.36"), unassigned: srv.login("eva", "eva-password", "192.0.2.37"),
		full:   token(map[string]any{"name": "full", "full": true}),
		scoped: token(map[string]any{"name": "directory", "permissions": []string{"phonebook.view"}})}
}

type meetingDialer struct{ calls, rings []string }

func (*meetingDialer) CheckDialOut(context.Context, string, string) error { return nil }
func (dialer *meetingDialer) DialOut(_ context.Context, extension, number, room string, participant *meetings.Participant) (string, error) {
	dialer.calls = append(dialer.calls, extension)
	return "test-channel", nil
}

// RingOwnPhone records the extension a join by phone rings (#939).
func (dialer *meetingDialer) RingOwnPhone(_ context.Context, extension string, _ *meetings.Meeting, _ meetings.PhoneJoin) error {
	dialer.rings = append(dialer.rings, extension)
	return nil
}

func TestMeetingDialOutRequiresOwnExtension(t *testing.T) {
	for name, multi := range map[string]bool{"departments": false, "companies": true} {
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				sfu := fakesfu.New()
				t.Cleanup(sfu.Close)
				dialer := new(meetingDialer)
				srv := newServerWith(t, db, nil, func(opts *Options) {
					svc, err := meetings.New(meetings.Options{DB: db, Secret: opts.Secret, Settings: meetings.Settings{On: true, DialIn: true, SIPPort: sfu.SIPPort()}})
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
				create := func(person *client, title string) (string, string) {
					meeting := person.do("POST", "/api/meetings", map[string]any{"title": title, "allow_guests": true}).want(t, 201, "meeting").data()
					return "/api/meetings/" + meeting["id"].(string) + "/dial-out", "/api/meet/" + meeting["link"].(string)
				}
				direct, page := create(users.person, "Sales")
				otherDirect, otherPage := create(users.other, "Main")
				body := map[string]any{"number": "+493023125034"}
				refused := func(label string, caller *client, path string, status int, code string) {
					t.Helper()
					if reply := caller.do("POST", path, body); reply.status != status || reply.code() != code {
						t.Errorf("%s: %d %s, want %d %s", label, reply.status, reply.code(), status, code)
					}
				}
				join := func(caller *client, link, name string) string {
					return caller.do("POST", link+"/join", map[string]any{"name": name}).want(t, 201, "join").data()["key"].(string)
				}
				audits := func(want int) {
					t.Helper()
					var count int
					if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'meeting.dialled_out'`).Scan(&count); err != nil || count != want {
						t.Errorf("dial-out audit entries: %d, want %d, %v", count, want, err)
					}
				}
				refused("other manager", users.other, direct, 404, "meeting_not_found")
				refused("other manager on link", users.other.withKey(join(users.other, page, "Uma")), page+"/dial-out", 403, "meeting_not_organiser")
				refused("no extension", users.unassigned, direct, 403, "meeting_dial_out_refused")
				refused("no extension on link", users.unassigned.withKey(join(users.unassigned, page, "Eva")), page+"/dial-out", 403, "meeting_dial_out_refused")
				// A token without the meeting permissions does not see the
				// person's meeting at all (#2104)
				refused("scoped direct dial", users.scoped, direct, 404, "meeting_not_found")
				if info := users.scoped.do("GET", page, nil).want(t, 200, "meeting page").data(); info["role"] != meetings.RoleParticipant || info["viewer_name"] != "" {
					t.Errorf("scoped viewer: %v", info["role"])
				}
				guestKey := join(users.scoped, page, "Guest")
				refused("guest dial", srv.client("192.0.2.34").withKey(guestKey), page+"/dial-out", 403, "meeting_not_organiser")
				key := join(users.full, page, "Mia")
				for caller, allowed := range map[*client]bool{users.scoped: false, users.full: true, srv.client("192.0.2.35"): true} {
					state := caller.withKey(key).do("GET", page+"/me", nil).want(t, 200, "organiser state").data()["meeting"].(map[string]any)
					if offered := state["features"].(map[string]any)["dial_out"]; offered != allowed {
						t.Errorf("dial-out offered: %v, want %v", offered, allowed)
					}
				}
				refused("scoped page dial", users.scoped.withKey(key), page+"/dial-out", 403, "meeting_dial_out_refused")
				delegateKey := join(users.delegate, page, "Ben")
				limited := srv.client("192.0.2.38")
				limited.bearer = users.delegate.do("POST", "/api/tokens", map[string]any{"name": "meetings", "permissions": []string{"meeting.view", "meeting.edit"}}).want(t, 201, "meeting token").data()["token"].(string)
				refused("meeting token", limited, direct, 403, "meeting_dial_out_refused")
				refused("meeting token on link", limited.withKey(delegateKey), page+"/dial-out", 403, "meeting_dial_out_refused")
				audits(0)
				users.full.do("POST", direct, body).want(t, 201, "full token")
				users.full.withKey(key).do("POST", page+"/dial-out", body).want(t, 201, "full token on link")
				users.person.withKey(key).do("POST", page+"/dial-out", body).want(t, 201, "organiser")
				users.delegate.do("POST", direct, body).want(t, 201, "department manager")
				users.delegate.withKey(delegateKey).do("POST", page+"/dial-out", body).want(t, 201, "co-organiser")
				users.other.do("POST", otherDirect, body).want(t, 201, "other organiser")
				users.other.withKey(join(users.other, otherPage, "Uma")).do("POST", otherPage+"/dial-out", body).want(t, 201, "other organiser on link")
				want := []string{users.extension, users.extension, users.extension, users.delegateExtension, users.delegateExtension, users.otherExtension, users.otherExtension}
				if !slices.Equal(dialer.calls, want) {
					t.Errorf("extensions called from: %v, want %v", dialer.calls, want)
				}
				audits(len(want))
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
				otherWeb := users.other.do("POST", "/api/webcaller/credentials", nil).want(t, 200, "other web").data()["device_id"].(string)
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
				check := func(label, department, device string, refused, allowed func(map[string]any) answer) {
					t.Run(label, func(t *testing.T) {
						writeLeg(t, db, department, label, device, time.Now(), 30*time.Second, false)
						report := qualityReport(device, 30_000, "good")
						if reply := refused(report); reply.status != 404 || reply.code() != "call_quality_no_call" {
							t.Fatalf("expected no call, got %d %s", reply.status, reply.code())
						}
						allowed(report).want(t, 201, "own report")
					})
				}
				check("web-other", users.department, web, send(users.other), send(users.person))
				check("web-other-owner", users.otherDepartment, otherWeb, send(users.person), send(users.other))
				check("web-manager", users.department, web, send(users.delegate), send(users.person))
				check("web-no-extension", users.department, web, send(users.unassigned), send(users.person))
				check("web-scoped", users.department, web, send(users.scoped), send(users.full))
				check("web-desktop", users.department, web, desktop, send(users.person))
				check("phone-other", users.department, phone, send(users.other), mobile)
				check("phone-scoped", users.department, phone, send(users.scoped), mobile)
				check("phone-desktop", users.department, phone, desktop, mobile)
				check("phone-browser", users.department, phone, send(users.person), mobile)
				check("phone-full", users.department, phone, send(users.full), mobile)
			})
		})
	}
}
