package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/conferences"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/doors"
	"github.com/neodeskapp/neopbx/neopbx-server/hotdesk"
	"github.com/neodeskapp/neopbx/neopbx-server/parking"
	"github.com/neodeskapp/neopbx/neopbx-server/pinhash"
)

// PINFile holds the PINs devseed gave the rooms and the hot desking
// people, and the code of the door, one "<what> <pin>" per line. Nothing prints it.
const PINFile = "dialled_pins"

// seedParkingConferences adds parking slots, conference rooms, shared desk
// phones and a door station of Fernhill IT and Support.
func seedParkingConferences(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	d := s.departments
	id := func(n int64) string { return fmt.Sprint(n) }
	slots := parking.For(s.calling)
	plan := []parking.Slot{
		{DepartmentID: id(d["Fernhill IT"]), Number: "770", Name: "Front desk", TimeoutSeconds: 120, Capacity: 1},
		{DepartmentID: id(d["Fernhill IT"]), Number: "771", Name: "Workshop", TimeoutSeconds: 180, Capacity: 2},
		{DepartmentID: id(d["Support"]), Number: "780", Name: "Support hand-over", TimeoutSeconds: 90, Capacity: 1,
			ReturnDestination: &calling.Destination{Kind: calling.KindExtension, ID: id(s.extensions["300"])}},
	}
	for _, x := range plan {
		if _, err := slots.Create(ctx, tx, x); err != nil {
			return "", fmt.Errorf("slot %s: %w", x.Number, err)
		}
	}

	pins := map[string]string{}
	pin := func(what string) (string, error) {
		for {
			n, err := rand.Int(rand.Reader, big.NewInt(900000))
			if err != nil {
				return "", err
			}
			p := fmt.Sprint(100000 + n.Int64())
			if pinhash.Check(p) == nil {
				pins[what] = p
				return p, nil
			}
		}
	}
	rooms := conferences.For(s.calling)
	if err := rooms.UseSecret(s.serverSecret); err != nil {
		return "", err
	}
	weekly, err := pin("room 850 participant")
	if err != nil {
		return "", err
	}
	host, err := pin("room 850 moderator")
	if err != nil {
		return "", err
	}
	opens := s.now.Add(24 * time.Hour).UTC().Truncate(time.Hour).Format(time.RFC3339)
	closes := s.now.Add(26 * time.Hour).UTC().Truncate(time.Hour).Format(time.RFC3339)
	roomPlan := []struct {
		dept string
		in   conferences.Input
	}{
		{"Fernhill IT", conferences.Input{Number: ptr("850"), Name: ptr("Weekly team call"), ParticipantPIN: &weekly, ModeratorPIN: &host,
			WaitForModerator: ptr(true), Announce: ptr("names"), ModeratorExtensionIDs: &[]string{id(s.extensions["200"])}}},
		{"Support", conferences.Input{Number: ptr("851"), Name: ptr("Support stand-up"), MuteOnJoin: ptr(false),
			ModeratorExtensionIDs: &[]string{id(s.extensions["300"])}}},
		{"Fernhill IT", conferences.Input{Number: ptr("852"), Name: ptr("Customer workshop"), MaxParticipants: ptr(20),
			OpensAt: &opens, ClosesAt: &closes, MuteOnJoin: ptr(true)}},
	}
	for _, r := range roomPlan {
		x := conferences.NewRoom()
		x.DepartmentID = id(d[r.dept])
		pc, err := conferences.Apply(&x, r.in)
		if err != nil {
			return "", err
		}
		if _, err := rooms.Create(ctx, tx, x, pc); err != nil {
			return "", fmt.Errorf("room %s: %w", x.Number, err)
		}
	}

	// Two shared desk phones of the extension "Hot desk" (290); Mira (300)
	// is logged in at the first, and Jonas (201) may log in too.
	desks := hotdesk.For(s.calling)
	if err := desks.UseSecret(s.serverSecret); err != nil {
		return "", err
	}
	home, err := s.calling.CreateExtension(ctx, tx, calling.Extension{Number: "290", DepartmentID: d["Fernhill IT"], Name: "Hot desk",
		Enabled: true, OutboundCalls: calling.OutboundInternal})
	if err != nil {
		return "", err
	}
	s.extensions["290"] = home
	var phones []int64
	for _, name := range []string{"Desk by the window", "Desk by the door"} {
		dev, _, err := s.calling.CreateDevice(ctx, tx, calling.Device{ExtensionID: home, Name: name, Kind: calling.DeviceDeskPhone, Enabled: true})
		if err != nil {
			return "", err
		}
		if _, err := desks.Enable(ctx, tx, dev, "", ""); err != nil {
			return "", err
		}
		phones = append(phones, dev)
	}
	yes := true
	for _, n := range []string{"300", "201"} {
		p, err := pin("hot desking " + n)
		if err != nil {
			return "", err
		}
		if err := desks.SaveUser(ctx, tx, s.extensions[n], &yes, &p); err != nil {
			return "", err
		}
	}
	if _, err := desks.Login(ctx, tx, phones[0], s.extensions["300"]); err != nil {
		return "", err
	}
	// The door phone (211) opens with # for Anna, Jonas and Mira
	gates := doors.For(s.calling)
	if err := gates.UseSecret(s.serverSecret); err != nil {
		return "", err
	}
	station, err := calling.GetExtension(ctx, tx, s.extensions["211"])
	if err != nil {
		return "", err
	}
	open, err := pin("door 211")
	if err != nil {
		return "", err
	}
	if _, err := gates.Save(ctx, tx, station, doors.Change{Code: &open, CameraURL: ptr("http://192.168.20.41/snapshot/view0.jpg"),
		People: &[]int64{s.extensions["200"], s.extensions["201"], s.extensions["300"]}}); err != nil {
		return "", fmt.Errorf("door 211: %w", err)
	}
	var lines string
	for what, p := range pins {
		lines += what + " " + p + "\n"
	}
	if err := os.WriteFile(filepath.Join(s.secrets, PINFile), []byte(lines), 0o600); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.parking_conferences_seeded", TargetType: "park_slot",
		Details: map[string]any{"slots": len(plan), "rooms": len(roomPlan), "shared_phones": len(phones)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d parking slots, %d conference rooms, %d shared desk phones", len(plan), len(roomPlan), len(phones)), nil
}

func ptr[T any](v T) *T { return &v }
