package main

import (
	"context"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/phonebook"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
)

// Phonebook entries of the sample company: invented people and companies
// with numbers of the range made up for examples (+49 30 23125, decision
// P24) and mobile numbers of the same digits.
var companyBook = []phonebook.Input{
	{Company: "Fernhill Supplies", Email: "orders@supplies.fernhill.example", Numbers: []phonebook.Number{{Kind: "work", Number: "030 23125200"}, {Kind: "fax", Number: "030 23125209"}}},
	{FirstName: "Lena", LastName: "Vogt", Company: "Vogt Consulting", Numbers: []phonebook.Number{{Kind: "work", Number: "030 23125210"}, {Kind: "mobile", Number: "030 23125710"}}},
	{FirstName: "Malte", LastName: "Brenner", Company: "Brenner Elektro", Numbers: []phonebook.Number{{Kind: "work", Number: "030 23125220"}}},
	{FirstName: "Sophie", LastName: "Albers", Company: "Albers & Partner", Email: "sophie.albers@albers.example", Numbers: []phonebook.Number{{Kind: "work", Number: "030 23125230"}, {Kind: "mobile", Number: "030 23125730"}}},
	{Company: "Hausverwaltung Kiefer", Numbers: []phonebook.Number{{Kind: "work", Number: "030 23125240"}}},
	{FirstName: "Yusuf", LastName: "Demir", Company: "Demir IT-Service", Numbers: []phonebook.Number{{Kind: "mobile", Number: "030 23125750"}}},
}

// Support's own book: a few suppliers only Support needs.
var supportBook = []phonebook.Input{
	{Company: "Druckerdienst Nord", Numbers: []phonebook.Number{{Kind: "work", Number: "030 23125260"}}},
	{FirstName: "Ines", LastName: "Hartwig", Company: "Netzwerkservice Hartwig", Numbers: []phonebook.Number{{Kind: "mobile", Number: "030 23125770"}}},
}

// Personal books of two e2e accounts.
var personalBooks = map[string][]phonebook.Input{
	"e2e_owner": {
		{FirstName: "Paula", LastName: "Fernhill", Numbers: []phonebook.Number{{Kind: "mobile", Number: "030 23125780"}, {Kind: "home", Number: "030 23125281"}}},
		{FirstName: "Theo", LastName: "Lindner", Company: "Steuerbüro Lindner", Numbers: []phonebook.Number{{Kind: "work", Number: "030 23125290"}}},
	},
	"e2e_user": {
		{FirstName: "Mara", LastName: "Kessler", Numbers: []phonebook.Number{{Kind: "mobile", Number: "030 23125795"}}},
	},
}

// seedWebCaller fills the company books of Fernhill IT and Support, the
// personal books of e2e_owner and e2e_user, and gives the owner favourites
// (the account's, and the same as BLF keys on the web device), so the web
// caller's pages have data.
func seedWebCaller(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	plan, err := numbering.Get("DE")
	if err != nil {
		return "", err
	}
	add := func(o phonebook.Owner, in phonebook.Input) error {
		e, err := phonebook.Check(in, plan, "30")
		if err != nil {
			return fmt.Errorf("%s: %w", in.Company+in.LastName, err)
		}
		_, err = phonebook.Create(ctx, tx, o, e, s.now)
		return err
	}
	n := 0
	for dept, book := range map[string][]phonebook.Input{"Fernhill IT": companyBook, "Support": supportBook} {
		o := phonebook.CompanyOwner(s.departments[dept])
		for _, in := range book {
			if err := add(o, in); err != nil {
				return "", err
			}
			n++
		}
	}
	for username, book := range personalBooks {
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE username = ?`, username).Scan(&id); err != nil {
			return "", fmt.Errorf("account %s: %w", username, err)
		}
		for _, in := range book {
			if err := add(phonebook.PersonalOwner(id), in); err != nil {
				return "", err
			}
			n++
		}
	}
	// The owner's favourites: the account's, kept in step with the web device's BLF keys
	var owner int64
	if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE username = 'e2e_owner'`).Scan(&owner); err != nil {
		return "", fmt.Errorf("the owner's account: %w", err)
	}
	var web int64
	if err := tx.QueryRow(ctx, `SELECT id FROM devices WHERE extension_id = ? AND kind = 'web' ORDER BY id LIMIT 1`, s.extensions["200"]).Scan(&web); err != nil {
		return "", fmt.Errorf("the owner's web device: %w", err)
	}
	ext := func(n string) *int64 { id := s.extensions[n]; return &id }
	keys := []presence.Key{
		{Kind: presence.KeyBLF, ExtensionID: ext("202"), Label: "Reception"},
		{Kind: presence.KeyBLF, ExtensionID: ext("201")},
		{Kind: presence.KeyBLF, ExtensionID: ext("300")},
		{Kind: presence.KeyBLF, ExtensionID: ext("301")},
	}
	checked, err := presence.CheckKeys(keys, func(int64) bool { return true })
	if err != nil {
		return "", err
	}
	if err := presence.SetKeys(ctx, tx, web, checked); err != nil {
		return "", err
	}
	favs := make([]presence.Favourite, len(checked))
	for i, k := range checked {
		favs[i] = presence.Favourite{ExtensionID: *k.ExtensionID, Label: k.Label}
	}
	if err := presence.SetFavourites(ctx, tx, owner, favs); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.webcaller_seeded", TargetType: "phonebook", TargetID: "devseed",
		Details: map[string]any{"entries": n, "favourites": len(checked)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d phonebook entries, %d favourites on the owner's web caller", n, len(checked)), nil
}
