package main

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/forwarding"
)

// seedStatuses gives some of Fernhill's people a status, and Clara
// Fernhill (200) forwarding rules, a mobile number, an exception and a
// status schedule, so the status pages have something to show. The mobile
// number is from the Bundesnetzagentur's range for made-up numbers.
func seedStatuses(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	fw := forwarding.New(nil, nil)
	fw.SetClock(func() time.Time { return s.now })
	ext := func(number string) (int64, error) {
		id, ok := s.extensions[number]
		if !ok {
			return 0, fmt.Errorf("no extension %s", number)
		}
		return id, nil
	}
	statuses := []struct {
		number  string
		status  forwarding.Status
		message string
		hours   int
	}{
		{"301", forwarding.Custom1, "Back at 1 pm", 2},
		{"300", forwarding.DND, "In the quarterly review", 0},
		{"202", forwarding.Away, "", 0},
		{"203", forwarding.Custom2, "At a customer in Potsdam", 0},
	}
	for _, st := range statuses {
		id, err := ext(st.number)
		if err != nil {
			return "", err
		}
		ch := forwarding.StatusChange{Status: st.status, Message: st.message}
		if st.hours > 0 {
			ch.Until = s.now.Add(time.Duration(st.hours) * time.Hour)
		}
		if _, err := fw.SetStatus(ctx, tx, id, ch); err != nil {
			return "", fmt.Errorf("status of %s: %w", st.number, err)
		}
	}

	clara, err := ext("200")
	if err != nil {
		return "", err
	}
	jonas, err := ext("201")
	if err != nil {
		return "", err
	}
	lea, err := ext("202")
	if err != nil {
		return "", err
	}
	text := func(id int64) string { return strconv.FormatInt(id, 10) }
	to := func(kind, id string) *forwarding.Target { return &forwarding.Target{Kind: kind, ID: id} }
	available := forwarding.DefaultProfile(forwarding.Available)
	available.NoAnswerSeconds, available.RingMobile = 20, true
	available.Forward.NoAnswer = forwarding.Rule{Internal: to("extension", text(jonas)), External: to(forwarding.KindMyMobile, "")}
	available.Forward.Busy = forwarding.Rule{Internal: to(forwarding.KindBusy, ""), External: to("extension", text(lea))}
	available.Forward.Unregistered = forwarding.Rule{Internal: to(forwarding.KindMyMobile, ""), External: to(forwarding.KindMyMobile, "")}
	dnd := forwarding.DefaultProfile(forwarding.DND)
	dnd.Forward.NoAnswer = forwarding.Rule{Internal: to(forwarding.KindBusy, ""), External: to("extension", text(lea))}
	lunch := forwarding.DefaultProfile(forwarding.Custom1)
	lunch.RingDevices = false
	lunch.Forward.NoAnswer = forwarding.Rule{Internal: to("extension", text(jonas)), External: to("extension", text(lea))}
	mobile, confirm, custom2 := "030 23125090", true, "At a customer"
	if err := fw.UpdateForwarding(ctx, tx, clara, forwarding.ForwardingChange{MobileNumber: &mobile, MobileConfirm: &confirm,
		Custom2Name: &custom2, Profiles: []forwarding.Profile{available, dnd, lunch}}); err != nil {
		return "", fmt.Errorf("forwarding of 200: %w", err)
	}
	if _, err := fw.CreateException(ctx, tx, forwarding.Exception{ExtensionID: clara, Name: "Hamburg office", CallerPattern: "+4940*",
		Hours:       forwarding.Hours{Days: []int{1, 2, 3, 4, 5}, From: "09:00", To: "17:00"},
		Destination: forwarding.Target{Kind: "extension", ID: text(lea)}}); err != nil {
		return "", fmt.Errorf("exception of 200: %w", err)
	}
	if _, err := fw.CreateException(ctx, tx, forwarding.Exception{ExtensionID: clara, Name: "Hidden numbers", CallerPattern: "anonymous",
		Destination: forwarding.Target{Kind: forwarding.KindMyMobile}}); err != nil {
		return "", fmt.Errorf("exception of 200: %w", err)
	}
	for _, e := range []forwarding.ScheduleEntry{
		{ExtensionID: clara, Days: []int{1, 2, 3, 4, 5}, Time: "12:00", Status: forwarding.Custom1},
		{ExtensionID: clara, Days: []int{1, 2, 3, 4, 5}, Time: "13:00", Status: forwarding.Available},
		{ExtensionID: clara, Days: []int{1, 2, 3, 4, 5}, Time: "18:00", Status: forwarding.DND},
	} {
		if _, err := fw.CreateScheduleEntry(ctx, tx, e); err != nil {
			return "", fmt.Errorf("schedule of 200: %w", err)
		}
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.statuses_seeded", TargetType: "extension",
		TargetID: text(clara)}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d statuses, forwarding, 2 exceptions and 3 schedule entries for 200", len(statuses)), nil
}
