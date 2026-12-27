package pbx

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// lineControl is an Asterisk with one line, whose contact has the state the last
// check gave it. checked answers for the n-th check.
type lineControl struct {
	state   string
	checked func(n int) (state string, err error)
	checks  int
	silent  bool
}

func (c *lineControl) Command(ctx context.Context, command string) (string, error) {
	if c.silent {
		<-ctx.Done()
		return "", ctx.Err()
	}
	switch command {
	case "pjsip show aor trk-1":
		if c.state == "" {
			return "Unable to find object trk-1.\n", nil
		}
		return "      Aor:  <Aor..............................................>  <MaxContact>\n" +
			"    Contact:  <Aor/ContactUri............................> <Hash....> <Status> <RTT(ms)..>\n\n" +
			"      Aor:  trk-1                                                0\n" +
			"    Contact:  trk-1/sip:192.0.2.10:5060                    8f7e2a91c0 " + c.state + "         nan\n", nil
	case "pjsip qualify trk-1":
		c.checks++
		state, err := c.checked(c.checks)
		if state != "" {
			c.state = state
		}
		return "Qualifying AOR 'trk-1' on endpoint 'trk-1'\n", err
	}
	return "", errors.New("unexpected command " + strings.TrimSpace(command))
}

func (*lineControl) Send(context.Context, string) error { return errors.New("nothing to send") }

func TestLineAnswers(t *testing.T) {
	for _, tc := range []struct {
		name, state string
		checked     func(n int) (string, error)
		silent      bool
		limit       time.Duration
		answers     bool
		checks      int
	}{
		{"it answers", "Unavail", func(int) (string, error) { return "Avail", nil }, false, 4 * time.Second, true, 1},
		{"it answers the second check", "Unavail", func(n int) (string, error) {
			return map[int]string{2: "Avail"}[n], nil
		}, false, 4 * time.Second, true, 2},
		{"it stays silent", "Unavail", func(int) (string, error) { return "", nil }, false, 300 * time.Millisecond, false, 1},
		{"it is back already", "Avail", nil, false, 4 * time.Second, true, 0},
		{"a line without checks", "NonQual", nil, false, 4 * time.Second, false, 0},
		{"no such line", "", nil, false, 4 * time.Second, false, 0},
		{"Asterisk does not take the check", "Unavail", func(int) (string, error) { return "", errors.New("no such command") }, false, 4 * time.Second, false, 1},
		{"Asterisk is silent", "Unavail", nil, true, 300 * time.Millisecond, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), tc.limit)
			defer cancel()
			c := &lineControl{state: tc.state, checked: tc.checked, silent: tc.silent}
			began := time.Now()
			if got := LineAnswers(c)(ctx, "trk-1"); got != tc.answers || c.checks != tc.checks {
				t.Errorf("answers %v after %d checks, want %v after %d", got, c.checks, tc.answers, tc.checks)
			}
			if took := time.Since(began); took > 3*time.Second {
				t.Errorf("it took %s", took)
			}
		})
	}
}
