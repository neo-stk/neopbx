package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/lookup"
)

// FakeNeoDeskTokenFile holds the API token the fake NeoDesk of the test
// stack takes (devseed fake-idp with a fourth address).
const FakeNeoDeskTokenFile = "fake_neodesk_token"

// envNeoDeskURL is the fake NeoDesk's address, set by up.sh while it runs.
const envNeoDeskURL = "FAKENEODESK_URL"

// seedLookup adds two lookup providers (docs/lookup.md): "NeoDesk", from
// the NeoDesk template, pointed at the fake NeoDesk when it runs (on, its
// invented customers Nora Vogel and Emil Hartmann answer +49 30 23125700
// and 701 with their computers), else at a made-up address and off; and
// "Fernhill CRM", from the generic REST template, for Sales, logging
// calls, off.
func seedLookup(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	svc, err := lookup.New(lookup.Options{Secret: s.serverSecret})
	if err != nil {
		return "", err
	}
	url := os.Getenv(envNeoDeskURL)
	nd, _ := lookup.Shipped(lookup.TemplateNeoDesk)
	desk := lookup.Provider{Name: "NeoDesk", Template: nd.ID, Enabled: url != "", BaseURL: "https://desk.fernhill.example",
		AuthKind: nd.AuthKind, AllowedNetworks: []string{}, Departments: []int64{}, TimeoutMS: 2000, SearchLimit: lookup.DefaultSearchLimit,
		CacheSeconds: lookup.DefaultCacheSeconds, Mapping: nd.Mapping}
	token := "made-up-token-of-the-seed"
	if url != "" {
		desk.BaseURL, desk.AllowedNetworks = url, []string{"127.0.0.1"}
		b, err := os.ReadFile(filepath.Join(s.secrets, FakeNeoDeskTokenFile))
		if err != nil {
			return "", fmt.Errorf("the fake NeoDesk's token: %w", err)
		}
		token = strings.TrimSpace(string(b))
	}
	if desk.SealedSecret, err = svc.SealSecret(token, desk.BaseURL); err != nil {
		return "", err
	}
	crmTpl, _ := lookup.Shipped(lookup.TemplateRESTJSON)
	crm := lookup.Provider{Name: "Fernhill CRM", Template: crmTpl.ID, Enabled: false, BaseURL: "https://crm.fernhill.example/api",
		AuthKind: crmTpl.AuthKind, AuthHeader: crmTpl.AuthHeader, AllowedNetworks: []string{},
		Departments: []int64{s.departments["Sales"]}, TimeoutMS: 1500, CacheSeconds: 120, SearchLimit: lookup.DefaultSearchLimit, LogCalls: true, Mapping: crmTpl.Mapping}
	if crm.SealedSecret, err = svc.SealSecret("made-up-crm-key", crm.BaseURL); err != nil {
		return "", err
	}
	var ids []string
	for i, p := range []lookup.Provider{desk, crm} {
		if err := p.Check(); err != nil {
			return "", fmt.Errorf("%s: %w", p.Name, err)
		}
		id, err := lookup.Create(ctx, tx, p, s.now.Add(time.Duration(i)*time.Minute))
		if err != nil {
			return "", err
		}
		ids = append(ids, strconv.FormatInt(id, 10))
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.lookup_seeded", TargetType: "lookup_provider",
		Details: map[string]any{"ids": ids, "fake_neodesk": url != ""}}); err != nil {
		return "", err
	}
	if url != "" {
		return "the lookup providers NeoDesk (at the fake NeoDesk) and Fernhill CRM (off)", nil
	}
	return "the lookup providers NeoDesk and Fernhill CRM, both off", nil
}
