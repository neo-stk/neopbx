package main

import (
	"context"
	"fmt"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/meetings"
)

// seedMeetings gives the owner a personal room and meetings of Fernhill IT
// to show: two scheduled ones in the coming days with invitees, a webinar,
// and an ad hoc one of the manager.
func seedMeetings(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	id := func(username string) (int64, error) {
		var v int64
		err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE username = ?`, username).Scan(&v)
		return v, err
	}
	owner, err := id("e2e_owner")
	if err != nil {
		return "", err
	}
	manager, err := id("e2e_manager")
	if err != nil {
		return "", err
	}
	dept := s.departments["Fernhill IT"]
	str := func(v string) *string { return &v }
	yes := true
	day := time.Date(s.now.Year(), s.now.Month(), s.now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	at := func(days, hour int) *httpx.Time {
		v := httpx.TimeOf(day.AddDate(0, 0, days).Add(time.Duration(hour) * time.Hour))
		return &v
	}
	scheduled := meetings.KindScheduled
	list := []struct {
		organiser int64
		in        meetings.Input
	}{
		{owner, meetings.Input{Kind: str(meetings.KindPersonal), Passcode: str("482913")}},
		{owner, meetings.Input{Kind: &scheduled, Title: str("Weekly team call"), StartsAt: at(0, 8), EndsAt: at(0, 9), TimeZone: str("Europe/Berlin"),
			Passcode: str("731905"), Lobby: &yes, Invitees: &[]meetings.InviteeInput{{Email: "lena.vogt@vogt.example", Name: "Lena Vogt"},
				{Email: "malte.brenner@brenner.example", Name: "Malte Brenner"}}}},
		{owner, meetings.Input{Kind: &scheduled, Title: str("Customer onboarding: Albers & Partner"), StartsAt: at(2, 13), EndsAt: at(2, 14),
			TimeZone: str("Europe/Berlin"), Description: str("Walk through the new phone system with the office team."),
			Invitees: &[]meetings.InviteeInput{{Email: "sophie.albers@albers.example", Name: "Sophie Albers"}}}},
		{owner, meetings.Input{Kind: &scheduled, Title: str("Quarterly update for all staff"), StartsAt: at(6, 9), EndsAt: at(6, 10),
			TimeZone: str("Europe/Berlin"), Profile: str(meetings.ProfileWebinar), WaitForOrganiser: &yes}},
		{manager, meetings.Input{Title: str("Support stand-up")}},
	}
	for _, m := range list {
		if _, err := meetings.Seed(ctx, tx, s.serverSecret, m.organiser, dept, m.in, s.now); err != nil {
			return "", fmt.Errorf("meeting: %w", err)
		}
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.meetings_seeded", TargetType: "meeting", TargetID: "devseed",
		DepartmentID: dept, Details: map[string]any{"meetings": len(list)}}); err != nil {
		return "", err
	}
	return "a personal room for the owner, three scheduled meetings with invitees and a webinar, an ad hoc meeting", nil
}
