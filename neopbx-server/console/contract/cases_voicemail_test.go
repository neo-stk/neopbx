//go:build contract

package contract_test

import (
	"bytes"
	"encoding/binary"
	"math"
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// tone is a second of a 600 Hz tone as a 16-bit 8 kHz WAV file, made here
// so the request is the same on every run.
func tone() []byte {
	const rate = 8000
	var pcm bytes.Buffer
	for i := range rate {
		_ = binary.Write(&pcm, binary.LittleEndian, int16(math.Round(9000*math.Sin(2*math.Pi*600*float64(i)/rate))))
	}
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+pcm.Len()))
	b.WriteString("WAVEfmt ")
	_ = binary.Write(&b, binary.LittleEndian, []uint32{16})
	_ = binary.Write(&b, binary.LittleEndian, []uint16{1, 1})
	_ = binary.Write(&b, binary.LittleEndian, []uint32{rate, rate * 2})
	_ = binary.Write(&b, binary.LittleEndian, []uint16{2, 16})
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(pcm.Len()))
	b.Write(pcm.Bytes())
	return b.Bytes()
}

// Voicemail. The seed gives every extension a box, leaves messages in the
// boxes of 200 (e2e_owner), 301 (e2e_user) and the shared box 690 of
// Support, and records the owner's unavailable greeting. Each role reads
// its own boxes and the owner's box (404 unless it may listen there), and
// the cases that change something work on a shared box the owner makes
// and deletes again, so the server stays as the seed left it. The stack
// runs without Asterisk, so a greeting by phone is refused.
func init() {
	owner := contract.Role("owner")
	file := []contract.Part{{Field: "file", FileName: "greeting.wav", ContentType: "audio/wav", Content: tone()}}
	contract.Group("voicemail",
		contract.Case{Name: "seed-owner-box", Path: "/api/voicemail/boxes", Query: url.Values{"search": {"200"}, "kind": {"extension"}}, As: owner,
			Capture: map[string]string{"ownerbox": "data.items[0].id"}},
		contract.Case{Name: "seed-owner-message", Path: "/api/voicemail/boxes/{ownerbox}/messages", Query: url.Values{"limit": {"1"}, "heard": {"new"}}, As: owner,
			Capture: map[string]string{"ownermsg": "data.items[0].id"}},
		contract.Case{Name: "mine", Path: "/api/voicemail/my-boxes"},
		contract.Case{Name: "forward-targets", Path: "/api/voicemail/forward-targets", Query: url.Values{"limit": {"5"}}},
		contract.Case{Name: "forward-targets-from-box", Path: "/api/voicemail/forward-targets", Query: url.Values{"limit": {"5"}, "source_box_id": {"{ownerbox}"}}},
		contract.Case{Name: "list", Path: "/api/voicemail/boxes", Query: url.Values{"limit": {"5"}}},
		contract.Case{Name: "list-shared", Path: "/api/voicemail/boxes", Query: url.Values{"kind": {"shared"}}},
		contract.Case{Name: "list-bad-kind", Path: "/api/voicemail/boxes", Query: url.Values{"kind": {"group"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "owner-box", Path: "/api/voicemail/boxes/{ownerbox}"},
		contract.Case{Name: "owner-messages", Path: "/api/voicemail/boxes/{ownerbox}/messages", Query: url.Values{"limit": {"2"}}},
		contract.Case{Name: "owner-message", Path: "/api/voicemail/messages/{ownermsg}"},
		contract.Case{Name: "owner-message-audio", Path: "/api/voicemail/messages/{ownermsg}/audio", Headers: map[string]string{"Range": "bytes=0-43"}},
		contract.Case{Name: "owner-greetings", Path: "/api/voicemail/boxes/{ownerbox}/greetings"},
		contract.Case{Name: "owner-greeting-audio", Path: "/api/voicemail/boxes/{ownerbox}/greetings/unavailable/audio", Headers: map[string]string{"Range": "bytes=0-43"}},
		contract.Case{Name: "message-missing", Path: "/api/voicemail/messages/999999999", Roles: contract.Roles("owner")},
		contract.Case{
			Name: "create-shared", Method: "POST", Path: "/api/voicemail/boxes",
			Body:    map[string]any{"number": "660", "name": "Contract box", "delivery": "none"},
			Capture: map[string]string{"box": "data.id"},
		},
		contract.Case{Name: "create-taken", Method: "POST", Path: "/api/voicemail/boxes", Roles: contract.Roles("owner"),
			Body: map[string]any{"number": "600", "name": "Taken"}},
		contract.Case{Name: "read", Path: "/api/voicemail/boxes/{box}"},
		contract.Case{Name: "update", Method: "PATCH", Path: "/api/voicemail/boxes/{box}",
			Body: map[string]any{"name": "Contract box 2", "delivery": "attach", "take_unanswered": false, "language": "de"}},
		contract.Case{Name: "update-bad-mail", Method: "PATCH", Path: "/api/voicemail/boxes/{box}", Roles: contract.Roles("owner"),
			Body: map[string]any{"mail_address": "not an address"}},
		contract.Case{Name: "update-dial-out-shared", Method: "PATCH", Path: "/api/voicemail/boxes/{box}", Roles: contract.Roles("owner"),
			Body: map[string]any{"dial_out": true}},
		contract.Case{Name: "pin-simple", Method: "PUT", Path: "/api/voicemail/boxes/{box}/pin", Roles: contract.Roles("owner"),
			Body: map[string]any{"pin": "1111"}},
		contract.Case{Name: "pin", Method: "PUT", Path: "/api/voicemail/boxes/{box}/pin", Body: map[string]any{"pin": "48261"}},
		contract.Case{Name: "unlock", Method: "POST", Path: "/api/voicemail/boxes/{box}/unlock"},
		contract.Case{Name: "messages", Path: "/api/voicemail/boxes/{box}/messages"},
		contract.Case{Name: "messages-bad-filter", Path: "/api/voicemail/boxes/{box}/messages", Query: url.Values{"heard": {"maybe"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "greeting-upload", Method: "PUT", Path: "/api/voicemail/boxes/{box}/greetings/busy", Multipart: file},
		contract.Case{Name: "greeting-upload-text", Method: "PUT", Path: "/api/voicemail/boxes/{box}/greetings/busy", Roles: contract.Roles("owner"),
			Multipart: []contract.Part{{Field: "file", FileName: "notes.txt", ContentType: "text/plain", Content: []byte("not a recording")}}},
		contract.Case{Name: "greetings", Path: "/api/voicemail/boxes/{box}/greetings"},
		contract.Case{Name: "greeting-record", Method: "POST", Path: "/api/voicemail/boxes/{box}/greetings/name/record", Roles: contract.Roles("owner")},
		contract.Case{Name: "greeting-delete", Method: "DELETE", Path: "/api/voicemail/boxes/{box}/greetings/busy"},
		contract.Case{Name: "mark-missing", Method: "PATCH", Path: "/api/voicemail/messages/999999999", Body: map[string]any{"heard": true}, Roles: contract.Roles("owner")},
		contract.Case{Name: "move-missing", Method: "POST", Path: "/api/voicemail/messages/999999999/move", Body: map[string]any{"box_id": "{box}"}, Roles: contract.Roles("owner")},
		contract.Case{Name: "forward-missing", Method: "POST", Path: "/api/voicemail/messages/999999999/forward", Body: map[string]any{"box_id": "{box}"}, Roles: contract.Roles("owner")},
		contract.Case{Name: "delete-message-missing", Method: "DELETE", Path: "/api/voicemail/messages/999999999", Roles: contract.Roles("owner")},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/voicemail/boxes/{box}"},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/voicemail/boxes/{box}", As: owner},
		contract.Case{Name: "delete-personal", Method: "DELETE", Path: "/api/voicemail/boxes/{ownerbox}", Roles: contract.Roles("owner")},
		contract.Case{Name: "settings", Path: "/api/voicemail/settings"},
		// A browser session needs a step-up for the change (Go tests show
		// the change itself and the range checks). The owner leaves it out:
		// its step-up of the group auth may still count.
		contract.Case{Name: "settings-set", Method: "PATCH", Path: "/api/voicemail/settings", Body: map[string]any{"retention_days": 365, "callback": true},
			Roles: contract.Roles("signed-out", "user", "manager", "system_admin")},
		contract.Case{Name: "usage", Path: "/api/voicemail/usage"},
		// Go tests show the deletion itself: other groups read the seeded
		// messages. A session needs a step-up, as settings-set.
		contract.Case{Name: "purge", Method: "POST", Path: "/api/voicemail/purge", Body: map[string]any{"confirm": true},
			Roles: contract.Roles("signed-out", "user", "manager", "system_admin")},
	)
}
