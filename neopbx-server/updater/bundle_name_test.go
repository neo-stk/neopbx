package updater_test

import (
	"os"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// The Release workflow attaches the appliance bundle under the name the
// VM image's update service asks the release for (#821); a bundle under
// another name would never be found. The name is read from the command
// that writes the bundle, not from anywhere in the file.
func TestTheReleaseAttachesTheBundleUnderTheNameTheUpdaterFetches(t *testing.T) {
	workflow, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	// Commands as the shell sees them: comments dropped, continued lines
	// joined
	var commands []string
	var cur strings.Builder
	for _, line := range strings.Split(string(workflow), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			continue
		}
		if rest, ok := strings.CutSuffix(line, `\`); ok {
			cur.WriteString(rest)
			continue
		}
		cur.WriteString(line)
		commands = append(commands, cur.String())
		cur.Reset()
	}
	var outs []string
	for _, c := range commands {
		if !strings.HasPrefix(c, "appliance/bundle.sh ") {
			continue
		}
		_, out, ok := strings.Cut(c, "--out ")
		if !ok {
			t.Fatalf("the bundle command names no --out: %s", c)
		}
		outs = append(outs, strings.Fields(out)[0])
	}
	want := `"dist/` + updater.BundleName("$VERSION", "amd64") + `"`
	if len(outs) != 1 || outs[0] != want {
		t.Errorf("release.yml writes the bundle to %v, want one command writing %s", outs, want)
	}
}
