package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The sample call flows of Fernhill IT: the order line on 680 from the
// ready-made flow (published, with a made-up shop key and a draft that
// differs), the after-hours messages on 681 (published twice), and a
// support triage on 682 in Support that is not published yet and still
// has an output that leads nowhere.

func seedCallFlows(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	flows, err := callflows.New(s.calling.DB(), s.serverSecret)
	if err != nil {
		return "", err
	}
	fern, support := s.departments["Fernhill IT"], s.departments["Support"]
	add := func(number, name, about string, dept int64, doc callflows.Document) (int64, error) {
		id, err := flows.Create(ctx, tx, callflows.Flow{Number: number, Name: name, Description: about, DepartmentID: dept}, doc, "devseed")
		if err != nil {
			return 0, fmt.Errorf("call flow %s: %w", number, err)
		}
		return id, nil
	}
	orders, _ := callflows.TemplateByID("order_status")
	orderID, err := add("680", "Order line", "Callers hear where their order is; the shop answers by its API.", fern, orders)
	if err != nil {
		return "", err
	}
	if _, _, err := flows.SetSecret(ctx, tx, orderID, "api_key", "seeded-shop-key-not-real", ""); err != nil {
		return "", err
	}
	if _, err := flows.Publish(ctx, tx, orderID, orders, "First version", "devseed"); err != nil {
		return "", err
	}
	orders.Nodes[2].Label = "Looking it up"
	if _, err := flows.SaveDraft(ctx, tx, orderID, orders, "e2e_manager"); err != nil {
		return "", err
	}
	night, _ := callflows.TemplateByID("after_hours")
	night.Nodes[4].Config = json.RawMessage(`{"to":"office@fernhill.example","subject":"Message from {{caller.number}}","body":"{{caller.name}} ({{caller.number}}) left a message.","recording":"message"}`)
	nightID, err := add("681", "After hours messages", "Outside office hours callers leave a message, which goes to the office by mail.", fern, night)
	if err != nil {
		return "", err
	}
	if _, err := flows.Publish(ctx, tx, nightID, night, "First version", "devseed"); err != nil {
		return "", err
	}
	night.Nodes[4].Config = json.RawMessage(`{"to":"office@fernhill.example","subject":"Message from {{caller.number}}","body":"{{caller.name}} ({{caller.number}}) left a message: {{message}}"}`)
	if _, err := flows.SaveDraft(ctx, tx, nightID, night, "devseed"); err != nil {
		return "", err
	}
	if _, err := flows.Publish(ctx, tx, nightID, night, "Mail to the office", "devseed"); err != nil {
		return "", err
	}
	triage, _ := callflows.TemplateByID("menu")
	triage.Edges = triage.Edges[:len(triage.Edges)-1] // the invalid key leads nowhere yet
	if _, err := add("682", "Support triage", "Sorts support calls by product before they reach the queue.", support, triage); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.call_flows_seeded", TargetType: "call_flow"}); err != nil {
		return "", err
	}
	return "call flows 680 and 681 published, 682 a draft with a problem", nil
}
