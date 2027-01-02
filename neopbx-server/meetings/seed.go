package meetings

import (
	"context"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// Seed makes a meeting in a transaction of the sample data (cmd/devseed):
// the same checks and the same sealed passcode as Create, without an audit
// entry or a viewer. kind may be personal.
func Seed(ctx context.Context, tx *store.Tx, secret string, organiserID, department int64, in Input, now time.Time) (*Meeting, error) {
	svc, err := New(Options{Secret: secret})
	if err != nil {
		return nil, err
	}
	m := &Meeting{Kind: KindInstant, Profile: ProfileMeeting, AllowGuests: true, Rights: Rights{Audio: true, Video: true, ScreenShare: true, Chat: true},
		organiserID: organiserID, department: department}
	if in.Kind != nil && *in.Kind == KindPersonal {
		m.Kind, m.Title, m.Lobby = KindPersonal, PersonalTitle, true
		in.Kind, in.Title = nil, nil
	}
	if err := in.apply(m, m.Kind != KindPersonal); err != nil {
		return nil, err
	}
	if in.Passcode != nil {
		if err := svc.seal(m, *in.Passcode); err != nil {
			return nil, err
		}
	}
	if err := insert(ctx, tx, m, now); err != nil {
		return nil, err
	}
	if in.Invitees != nil {
		list, err := checkInvitees(*in.Invitees)
		if err != nil {
			return nil, err
		}
		if err := saveInvitees(ctx, tx, m, list); err != nil {
			return nil, err
		}
	}
	return m, nil
}
