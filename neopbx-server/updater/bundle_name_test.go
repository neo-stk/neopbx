package updater_test

import (
	"os"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// The Release workflow attaches the appliance bundle under the name the
// VM image's update service asks the release for (#821); a bundle under
// another name would never be found.
func TestTheReleaseAttachesTheBundleUnderTheNameTheUpdaterFetches(t *testing.T) {
	workflow, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	want := `--out "dist/` + updater.BundleName("$VERSION", "amd64") + `"`
	if !strings.Contains(string(workflow), want) {
		t.Errorf("release.yml does not make the bundle as %s", want)
	}
}
