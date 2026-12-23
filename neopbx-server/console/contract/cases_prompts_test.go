//go:build contract

package contract_test

import (
	"bytes"
	"encoding/binary"
	"math"
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// speech is half a second of a speech-like sound as a 16-bit 8 kHz WAV
// file: a 200 Hz buzz with harmonics that rises and falls like syllables.
// It is made here, so the request is the same on every run.
func speech() []byte {
	const rate = 8000
	n := rate / 2
	var pcm bytes.Buffer
	for i := range n {
		t := float64(i) / rate
		v := 0.0
		for h := 1; h <= 6; h++ {
			v += math.Sin(2*math.Pi*200*float64(h)*t) / float64(h)
		}
		v *= 0.2 * (0.5 + 0.5*math.Sin(2*math.Pi*4*t-math.Pi/2))
		_ = binary.Write(&pcm, binary.LittleEndian, int16(math.Round(v*32767)))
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

// Prompts: each role's turn reads the languages, packs and catalogue,
// makes a prompt set, uploads a recording into it, listens to it, takes
// it back and deletes the set. The test stack has no sound packs, so every
// sound without a recording is missing.
func init() {
	de := url.Values{"language": {"de"}}
	file := []contract.Part{{Field: "file", FileName: "warteschlange-voll.wav", ContentType: "audio/wav", Content: speech()}}
	contract.Group("prompts",
		contract.Case{Name: "languages", Path: "/api/prompts/languages"},
		contract.Case{Name: "packs", Path: "/api/prompts/packs"},
		contract.Case{Name: "groups", Path: "/api/prompts/groups", Query: url.Values{"limit": {"3"}}},
		contract.Case{Name: "sets", Path: "/api/prompts/sets", Capture: map[string]string{"default_set": "data.items[0].id"}},
		contract.Case{
			Name: "create-without-name", Method: "POST", Path: "/api/prompts/sets",
			Body: map[string]any{}, BadBody: "name is required", Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/prompts/sets",
			Body: map[string]any{"name": "Holidays"}, Capture: map[string]string{"set": "data.id"},
		},
		contract.Case{Name: "create-taken", Method: "POST", Path: "/api/prompts/sets", Body: map[string]any{"name": "holidays"}, Roles: contract.Roles("owner")},
		contract.Case{Name: "read", Path: "/api/prompts/sets/{set}"},
		contract.Case{Name: "rename", Method: "PATCH", Path: "/api/prompts/sets/{set}", Body: map[string]any{"name": "Holidays 2026"}},
		contract.Case{
			Name: "list", Path: "/api/prompts",
			Query: url.Values{"language": {"de"}, "group": {"queue"}, "limit": {"2"}, "set_id": {"{set}"}},
		},
		contract.Case{Name: "list-search", Path: "/api/prompts", Query: url.Values{"language": {"en"}, "search": {"caller number"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "list-unknown-language", Path: "/api/prompts", Query: url.Values{"language": {"xx"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "upload", Method: "PUT", Path: "/api/prompts/sets/{set}/sounds/queue.full", Query: de, Multipart: file},
		contract.Case{
			Name: "upload-not-audio", Method: "PUT", Path: "/api/prompts/sets/{set}/sounds/queue.full", Query: de, Roles: contract.Roles("owner"),
			Multipart: []contract.Part{{Field: "file", FileName: "notes.txt", ContentType: "text/plain", Content: []byte("not a recording")}},
		},
		contract.Case{Name: "upload-unknown-sound", Method: "PUT", Path: "/api/prompts/sets/{set}/sounds/queue.lost", Query: de, Multipart: file, Roles: contract.Roles("owner")},
		contract.Case{Name: "upload-without-file", Method: "PUT", Path: "/api/prompts/sets/{set}/sounds/queue.full", Query: de, Roles: contract.Roles("owner"),
			Multipart: []contract.Part{{Field: "other", Content: []byte("x")}}},
		contract.Case{Name: "listen", Path: "/api/prompts/sounds/queue.full/audio", Query: url.Values{"language": {"de"}, "set_id": {"{set}"}}},
		contract.Case{Name: "listen-missing", Path: "/api/prompts/sounds/queue.full/audio", Query: de, Roles: contract.Roles("owner")},
		contract.Case{Name: "original", Path: "/api/prompts/sets/{set}/sounds/queue.full/original", Query: de},
		contract.Case{Name: "revert", Method: "DELETE", Path: "/api/prompts/sets/{set}/sounds/queue.full", Query: de},
		contract.Case{Name: "revert-again", Method: "DELETE", Path: "/api/prompts/sets/{set}/sounds/queue.full", Query: de, Roles: contract.Roles("owner")},
		contract.Case{Name: "delete-default", Method: "DELETE", Path: "/api/prompts/sets/{default_set}", Roles: contract.Roles("owner")},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/prompts/sets/{set}"},
		contract.Case{Name: "read-deleted", Path: "/api/prompts/sets/{set}", Roles: contract.Roles("owner")},
		// The test stack runs without Asterisk, so no phone rings
		contract.Case{Name: "phone-recording", Method: "POST", Path: "/api/prompts/phone-recording"},
		contract.Case{Name: "phone-recording-none", Path: "/api/prompts/phone-recording"},
		contract.Case{Name: "phone-recording-audio-none", Path: "/api/prompts/phone-recording/audio"},
		contract.Case{Name: "phone-recording-cancel-none", Method: "DELETE", Path: "/api/prompts/phone-recording"},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/prompts/sets/{set}", As: "owner"},
	)
}
