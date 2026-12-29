package pbx

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// signOutAgain is how long SignOutLines waits before it tries again.
var signOutAgain = 10 * time.Second

const registrations = "module reload res_pjsip_outbound_registration.so"

// SignOutLines signs the lines out of a server that became a standby, or that
// another one took over from. Its
// Asterisk runs on with the configuration from when it was the active server,
// and its lines would sign in at the providers in turns with the new active
// server's, which then loses incoming calls. It tries until the files are
// written and Asterisk read them; one that starts later reads them by itself.
func SignOutLines(ctx context.Context, dir string, c Controller) {
	told := ""
	for {
		there, err := astconf.SignLinesOut(dir)
		if err == nil && !there {
			return
		}
		if err == nil {
			var out string
			out, err = c.Command(ctx, registrations)
			// Another reload under way may have read the file before
			if err == nil && !strings.Contains(out, "reloaded successfully") && !strings.Contains(out, "No such module") {
				err = fmt.Errorf("Asterisk said %q", strings.TrimSpace(out))
			}
			if err == nil {
				logging.Logf("pbx", "The lines are signed out at their providers: another server has them")
				return
			}
		}
		if why := err.Error(); why != told && !errors.Is(err, ErrNotRunning) && ctx.Err() == nil {
			told = why
			logging.Logf("pbx", "WARN: sign the lines of this server out: %v; trying again", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(signOutAgain):
		}
	}
}
