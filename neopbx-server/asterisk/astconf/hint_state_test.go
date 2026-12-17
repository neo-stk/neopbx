package astconf

import (
	"strings"
	"testing"
)

// A queue login key's hint (#308) has a name of digits and stars and
// follows a device state of its own instead of the extension's.
func TestAHintFollowsAStateOfItsOwn(t *testing.T) {
	cfg := sampleConfig()
	cfg.Hints = append(cfg.Hints, Hint{Extension: "*64801*100", State: "queuelogin-7-1", Department: "2"})
	files, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, b := range files {
		all.Write(b)
	}
	if !strings.Contains(all.String(), "exten => *64801*100,hint,Stasis:queuelogin-7-1\n") {
		t.Fatal("the queue login key's hint is missing or follows another state")
	}
}
