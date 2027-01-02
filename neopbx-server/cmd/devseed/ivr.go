package main

import (
	"context"
	"fmt"
	"strconv"

	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/ivr"
	"github.com/neo-stk/neopbx/neopbx-server/schedules"
)

// The sample office hours and digital receptionist of Fernhill IT: the
// office hours of the company (Berlin's public holidays, a Christmas
// break) and of the support hotline, a main menu on 800 with a support
// menu on 801 and an after-hours menu on 802, and the main number
// following the office hours.

func weekdays(days []string, start, end string) []schedules.Range {
	out := make([]schedules.Range, 0, len(days))
	for _, d := range days {
		out = append(out, schedules.Range{Day: d, Start: start, End: end})
	}
	return out
}

func seedOfficeHours(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	hours := s.calling.Schedules()
	d := s.departments
	office := schedules.Schedule{
		Name: "Fernhill IT office hours", DepartmentID: d["Fernhill IT"], TimeZone: "Europe/Berlin", DepartmentHours: true, Code: "1",
		Hours:  append(weekdays(schedules.Days[:4], "08:00", "17:00"), schedules.Range{Day: "friday", Start: "08:00", End: "15:00"}),
		Breaks: weekdays(schedules.Days[:5], "12:00", "12:30"),
		Holidays: []schedules.Holiday{
			{Name: "Christmas break", Date: "2026-12-24", EndDate: "2026-12-31", Yearly: true},
			{Name: "Company outing", Date: "2027-06-09"},
		},
		HolidaySets: []string{"de", "de-be"},
	}
	officeID, err := hours.Create(ctx, tx, office)
	if err != nil {
		return "", fmt.Errorf("office hours: %w", err)
	}
	support := schedules.Schedule{
		Name: "Support hotline", DepartmentID: d["Support"], DepartmentHours: true, Code: "2",
		Hours:       append(weekdays(schedules.Days[:5], "07:00", "20:00"), schedules.Range{Day: "saturday", Start: "09:00", End: "13:00"}),
		HolidaySets: []string{"de-be"},
	}
	if _, err := hours.Create(ctx, tx, support); err != nil {
		return "", fmt.Errorf("support hours: %w", err)
	}
	s.schedules = map[string]int64{"office": officeID}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.office_hours_seeded", TargetType: "schedule"}); err != nil {
		return "", err
	}
	return "office hours of the company and of the support hotline", nil
}

func seedIVR(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	menus := ivr.New(s.calling.DB())
	ext := func(number string) *calling.Destination {
		return &calling.Destination{Kind: calling.KindExtension, ID: fmt.Sprint(s.extensions[number])}
	}
	menu := func(id int64) *calling.Destination {
		return &calling.Destination{Kind: ivr.Kind, ID: strconv.FormatInt(id, 10)}
	}
	dept := s.departments["Fernhill IT"]
	after, err := menus.Create(ctx, tx, ivr.Menu{Number: "802", DepartmentID: dept, Name: "After hours", Language: "de",
		Greetings: []ivr.Greeting{{Prompt: "hours.closed"}}, Repeats: 0,
		Options: []ivr.Option{{Key: "0", Action: ivr.ActionDestination, Destination: ext("202"), Prompt: "ivr.option_reception"}}})
	if err != nil {
		return "", fmt.Errorf("after hours: %w", err)
	}
	support, err := menus.Create(ctx, tx, ivr.Menu{Number: "801", DepartmentID: dept, Name: "Support menu",
		Greetings: []ivr.Greeting{{Prompt: "general.thank_you_for_calling"}},
		Options: []ivr.Option{
			{Key: "1", Action: ivr.ActionDestination, Destination: ext("300"), Prompt: "ivr.option_support"},
			{Key: "2", Action: ivr.ActionDestination, Destination: ext("301"), Prompt: "ivr.option_accounts"},
			{Key: "*", Action: ivr.ActionBack},
		}})
	if err != nil {
		return "", fmt.Errorf("support menu: %w", err)
	}
	office := strconv.FormatInt(s.schedules["office"], 10)
	main, err := menus.Create(ctx, tx, ivr.Menu{Number: "800", DepartmentID: dept, Name: "Main menu", Language: "de", DirectDial: true,
		Greetings: []ivr.Greeting{{Prompt: "ivr.welcome"}, {Language: "en", Prompt: "ivr.welcome"}},
		Options: []ivr.Option{
			{Key: "1", Action: ivr.ActionDestination, Destination: ext("400"), Prompt: "ivr.option_sales"},
			{Key: "2", Action: ivr.ActionDestination, Destination: menu(support), Prompt: "ivr.option_support"},
			{Key: "0", Action: ivr.ActionDestination, Destination: ext("202"), Prompt: "ivr.option_reception"},
			{Key: "9", Action: ivr.ActionLanguage, Language: "en", Prompt: "ivr.option_language_en"},
			{Key: "*", Action: ivr.ActionRepeat, Prompt: "ivr.option_repeat"},
		},
		LanguageRules:      []ivr.LanguageRule{{CallerPattern: "+44*", Language: "en"}, {CallerPattern: "+1*", Language: "en"}},
		TimeoutDestination: ext("202"),
		OfficeHours:        calling.OfficeHours{ScheduleID: office, ClosedDestination: menu(after)},
	})
	if err != nil {
		return "", fmt.Errorf("main menu: %w", err)
	}
	// The main number goes to the main menu.
	var did int64
	if err := tx.QueryRow(ctx, `SELECT id FROM dids WHERE number = ?`, "+493023125000").Scan(&did); err != nil {
		return "", err
	}
	x, err := calling.GetDID(ctx, tx, did)
	if err != nil {
		return "", err
	}
	x.Destination, x.Name = menu(main), "Main number"
	if err := s.calling.UpdateDID(ctx, tx, x); err != nil {
		return "", fmt.Errorf("main number: %w", err)
	}
	// The sales line follows the office hours too, with the after-hours
	// menu when they are closed.
	if err := tx.QueryRow(ctx, `SELECT id FROM dids WHERE number = ?`, "+493023125100").Scan(&did); err != nil {
		return "", err
	}
	if x, err = calling.GetDID(ctx, tx, did); err != nil {
		return "", err
	}
	x.OfficeHours = calling.OfficeHours{ScheduleID: office, ClosedDestination: menu(after)}
	if err := s.calling.UpdateDID(ctx, tx, x); err != nil {
		return "", fmt.Errorf("sales line: %w", err)
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.ivr_seeded", TargetType: "ivr_menu"}); err != nil {
		return "", err
	}
	return "IVR menus 800, 801 and 802, the main number to the main menu, the sales line by office hours", nil
}
