package provisioning

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The server ends a call nobody answers. A phone that did it by itself would give up an
// emergency call that still goes from line to line (#3476). The table has a line for every
// maker, so a new one is looked up too; docs/provisioning.md names the sources.
func TestThePhoneLeavesAnUnansweredCallToTheServer(t *testing.T) {
	c, _ := testDrivers(t)
	// What the files of a maker's models hold, by family where they differ; "" where the
	// maker's documentation names no setting
	want := map[string]string{
		"yealink":     "phone_setting.ringback_timeout = 3600\n",
		"mitel":       "ringback timeout: 3600\n",
		"cisco":       `<INVITE_Expires ua="na">3600</INVITE_Expires>`,
		"audiocodes":  "voip/dialing/unanswered_call_timeout=300\n",
		"avaya":       "SET WAIT_FOR_INVITE_RESPONSE_TIMEOUT \"180\"\n",
		"algo":        "",
		"ale":         "", // the guide names RingingTimeout without its meaning or range
		"auerswald":   "",
		"fanvil":      "",
		"mediatrix":   "",
		"panasonic":   "",
		"grandstream": "", // nor do door stations dial 112
		"snom":        "", "snom SP": `<pa1_call_timeout perm="R">0</pa1_call_timeout>`,
	}
	// Where the files leave the setting out, nobody puts it back: the PA1+ and the
	// door stations keep their own time, and Alcatel-Lucent's is not explained
	leftOut := []string{"pa1_call_timeout", "RingingTimeout", "<P14847>", "<P95025>", "<P95125>", "<P95225>"}
	for _, v := range c.Vendors() {
		for _, m := range v.Models {
			line, ok := want[v.ID+" "+m.Family]
			if !ok {
				line, ok = want[v.ID]
			}
			if !ok {
				t.Errorf("%s: look up which setting ends an outgoing call nobody answers", v.ID)
				break
			}
			files, err := filepath.Glob(filepath.Join("testdata", "golden", m.ID, "*"))
			if err != nil || len(files) == 0 {
				t.Fatalf("%s: no golden files (%v)", m.ID, err)
			}
			n := 0
			for _, f := range files {
				body, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				n += strings.Count(string(body), line)
				for _, name := range leftOut {
					if line == "" && strings.Contains(string(body), name) {
						t.Errorf("%s: %s sets %s", m.ID, filepath.Base(f), name)
					}
				}
			}
			if line != "" && n != 1 {
				t.Errorf("%s: its files hold %q %d times, want once", m.ID, line, n)
			}
		}
	}
}
