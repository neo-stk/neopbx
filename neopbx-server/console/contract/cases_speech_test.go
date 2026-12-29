//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Speech. The seed saves speech settings with the local engine, which the
// test stack does not install, and transcripts of three voicemail
// messages and two recordings (devseed's speech step), with summaries for
// Support. Each role reads the settings, the status and the models
// (server.config), reads the transcripts it may listen to, searches, and
// asks for a transcript and a summary, which the stack refuses: no
// engine is ready and text generation is off. Nothing here installs a
// model or reaches a service. The owner changes a setting with an API
// token it makes and revokes, and puts the setting back, so the server
// stays as the seed left it.
func init() {
	owner := contract.Role("owner")
	speechBearer := map[string]string{"Authorization": "Bearer {secret:speech_token}"}
	contract.Group("speech",
		contract.Case{Name: "seed-owner-box", Path: "/api/voicemail/boxes", Query: url.Values{"search": {"200"}, "kind": {"extension"}}, As: owner,
			Capture: map[string]string{"ownerbox": "data.items[0].id"}},
		contract.Case{Name: "seed-owner-message", Path: "/api/voicemail/boxes/{ownerbox}/messages", Query: url.Values{"limit": {"1"}, "heard": {"new"}},
			As: owner, Capture: map[string]string{"ownermsg": "data.items[0].id"}},
		contract.Case{Name: "settings", Path: "/api/speech/settings"},
		contract.Case{Name: "status", Path: "/api/speech/status", Volatile: []string{"data.default_threads", "data.local.cpu_supported", "data.local.arch"}},
		contract.Case{Name: "models", Path: "/api/speech/models"},
		contract.Case{
			Name: "settings-without-step-up", Method: "PATCH", Path: "/api/speech/settings", Roles: contract.Roles("system_admin"),
			Body: map[string]any{"transcribe_recordings": false},
		},
		contract.Case{
			Name: "settings-token", Method: "POST", Path: "/api/tokens", StepUp: true, Roles: contract.Roles("owner"),
			Body:          map[string]any{"name": "Speech script", "permissions": []string{"server.config"}},
			Capture:       map[string]string{"speech_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"speech_token": "data.token"},
		},
		contract.Case{
			Name: "settings-bad-nice", Method: "PATCH", Path: "/api/speech/settings", Roles: contract.Roles("owner"),
			Body: map[string]any{"local": map[string]any{"nice": 25}}, BadBody: "nice is above 19",
			Headers: speechBearer, NoCookies: true,
		},
		contract.Case{
			Name: "settings-plain-http", Method: "PATCH", Path: "/api/speech/settings", Roles: contract.Roles("owner"),
			Body:    map[string]any{"service": map[string]any{"base_url": "http://models.example.org/v1"}},
			Headers: speechBearer, NoCookies: true,
		},
		contract.Case{
			Name: "settings-save", Method: "PATCH", Path: "/api/speech/settings", Roles: contract.Roles("owner"),
			Body:    map[string]any{"transcribe_recordings": false, "local": map[string]any{"threads": 2}},
			Headers: speechBearer, NoCookies: true,
		},
		contract.Case{
			Name: "settings-put-back", Method: "PATCH", Path: "/api/speech/settings", Roles: contract.Roles("owner"),
			Body:    map[string]any{"transcribe_recordings": true, "local": map[string]any{"threads": 0}},
			Headers: speechBearer, NoCookies: true,
		},
		contract.Case{
			Name: "install-unknown", Method: "POST", Path: "/api/speech/models/huge/install", Roles: contract.Roles("owner"),
			Headers: speechBearer, NoCookies: true,
		},
		contract.Case{
			Name: "remove-unknown", Method: "DELETE", Path: "/api/speech/models/huge", Roles: contract.Roles("owner"),
			Headers: speechBearer, NoCookies: true,
		},
		contract.Case{Name: "settings-token-revoke", Method: "DELETE", Path: "/api/tokens/{speech_token_id}", Roles: contract.Roles("owner")},
		contract.Case{Name: "check-without-service", Method: "POST", Path: "/api/speech/check", Body: map[string]any{}},
		contract.Case{Name: "speak-off", Method: "POST", Path: "/api/speech/speak", Body: map[string]any{"text": "Guten Tag", "language": "de"}},
		contract.Case{Name: "recording", Path: "/api/speech/recordings/5eed000000000001"},
		contract.Case{Name: "recording-own", Path: "/api/speech/recordings/5eed000000000003"},
		contract.Case{Name: "recording-without-transcript", Path: "/api/speech/recordings/5eed000000000002"},
		contract.Case{Name: "recording-transcribe", Method: "POST", Path: "/api/speech/recordings/5eed000000000003/transcribe", Body: map[string]any{}},
		contract.Case{Name: "recording-summarize", Method: "POST", Path: "/api/speech/recordings/5eed000000000001/summarize", Body: map[string]any{}},
		contract.Case{Name: "voicemail", Path: "/api/speech/voicemail/{ownermsg}"},
		contract.Case{Name: "voicemail-transcribe", Method: "POST", Path: "/api/speech/voicemail/{ownermsg}/transcribe", Body: map[string]any{}},
		contract.Case{Name: "voicemail-summarize", Method: "POST", Path: "/api/speech/voicemail/{ownermsg}/summarize", Body: map[string]any{}},
		contract.Case{Name: "search", Path: "/api/speech/search", Query: url.Values{"q": {"printer"}}},
		contract.Case{Name: "search-voicemail", Path: "/api/speech/search", Query: url.Values{"q": {"VPN"}, "source": {"voicemail"}, "limit": {"5"}}},
		contract.Case{Name: "search-short", Path: "/api/speech/search", Query: url.Values{"q": {"a"}}, Roles: contract.Roles("owner")},
	)
}
