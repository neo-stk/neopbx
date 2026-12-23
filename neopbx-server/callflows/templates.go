package callflows

import (
	"encoding/json"
)

// Template is a ready-made flow a new flow can start from.
type Template struct {
	ID       string   `json:"id"`
	Document Document `json:"document"`
}

func cfg(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func items(keys ...string) []Item {
	out := make([]Item, len(keys))
	for i, k := range keys {
		out[i] = Item{Prompt: k}
	}
	return out
}

// Templates are the ready-made flows: closed hours with a message by
// mail, a menu, a queue with a callback, a lookup of the caller, holidays
// and closed days, an order status line that asks a shop's API, and
// messages outside fixed times. What only the person can know (their
// office hours, where calls go, a mail address, who calls back) is left
// empty, and the check names it at the step.
// Their names and descriptions are texts of the console
// (callflows.template.<id>).
func Templates() []Template {
	menu := Document{Format: Format, Version: FormatVersion, Limits: DefaultLimits, Variables: []Variable{},
		Nodes: []Node{
			{ID: "start", Type: TypeStart, X: 40, Y: 40, Config: cfg(StartConfig{})},
			{ID: "menu", Type: TypeMenu, X: 40, Y: 180, Config: cfg(MenuConfig{
				Prompts: []Item{{Prompt: "ivr.welcome"}, {Prompt: "ivr.option_sales", Vars: map[string]string{"key": "'1'"}},
					{Prompt: "ivr.option_support", Vars: map[string]string{"key": "'2'"}}},
				Options: []string{"1", "2"}, TimeoutSeconds: 5, Repeats: 2, MaxInvalid: 3})},
			{ID: "sales", Type: TypeTransfer, X: 40, Y: 360, Config: cfg(TransferConfig{Target: "number", Number: "200"})},
			{ID: "support", Type: TypeTransfer, X: 280, Y: 360, Config: cfg(TransferConfig{Target: "number", Number: "201"})},
			{ID: "goodbye", Type: TypeDisconnect, X: 520, Y: 360, Config: cfg(DisconnectConfig{Prompts: items("general.goodbye")})},
		},
		Edges: []Edge{{From: "start", Port: "next", To: "menu"}, {From: "menu", Port: "1", To: "sales"},
			{From: "menu", Port: "2", To: "support"}, {From: "menu", Port: "timeout", To: "goodbye"},
			{From: "menu", Port: "invalid", To: "goodbye"}},
	}
	orders := Document{Format: Format, Version: FormatVersion, Limits: DefaultLimits,
		Variables: []Variable{{Name: "order", Type: "string"}, {Name: "status", Type: "number", Default: "0"},
			{Name: "state", Type: "string"}},
		Nodes: []Node{
			{ID: "start", Type: TypeStart, X: 40, Y: 40, Config: cfg(StartConfig{})},
			{ID: "ask", Type: TypeInput, X: 40, Y: 180, Config: cfg(InputConfig{Prompts: items("flow.enter_digits"), Variable: "order",
				MinDigits: 4, MaxDigits: 10, StopKey: "#", TimeoutSeconds: 5, DigitTimeoutSeconds: 3, Repeats: 2})},
			{ID: "wait", Type: TypePlay, X: 40, Y: 340, Config: cfg(PlayConfig{Prompts: items("flow.please_wait")})},
			{ID: "shop", Type: TypeHTTP, X: 40, Y: 480, Config: cfg(HTTPConfig{Method: "GET",
				URL:     "https://shop.example/api/orders/{{order}}",
				Headers: []Header{{Name: "Authorization", Value: "Bearer {{secret.api_key}}"}}, TimeoutMS: 3000, MaxBytes: 65536,
				Status: "status", Extract: []Extract{{Variable: "state", Path: "state"}}, WhileWaiting: items()})},
			{ID: "shipped", Type: TypeCondition, X: 40, Y: 640, Config: cfg(ConditionConfig{Branches: []Branch{
				{ID: "shipped", Label: "", When: "state == 'shipped'"}}})},
			{ID: "on_its_way", Type: TypeDisconnect, X: 40, Y: 800, Config: cfg(DisconnectConfig{Prompts: items("flow.order_shipped")})},
			{ID: "agent", Type: TypeTransfer, X: 560, Y: 640, Config: cfg(TransferConfig{Target: "number", Number: "200"})},
			{ID: "goodbye", Type: TypeDisconnect, X: 560, Y: 340, Config: cfg(DisconnectConfig{Prompts: items("general.goodbye")})},
		},
		Edges: []Edge{{From: "start", Port: "next", To: "ask"}, {From: "ask", Port: "valid", To: "wait"},
			{From: "ask", Port: "invalid", To: "agent"}, {From: "ask", Port: "timeout", To: "goodbye"},
			{From: "wait", Port: "next", To: "shop"}, {From: "shop", Port: "ok", To: "shipped"}, {From: "shop", Port: "error", To: "agent"},
			{From: "shipped", Port: "shipped", To: "on_its_way"}, {From: "shipped", Port: "else", To: "agent"}},
	}
	night := Document{Format: Format, Version: FormatVersion, Limits: DefaultLimits, TimeZone: "Europe/Berlin",
		Variables: []Variable{{Name: "message", Type: "string"}},
		Nodes: []Node{
			{ID: "start", Type: TypeStart, X: 40, Y: 40, Config: cfg(StartConfig{})},
			{ID: "open", Type: TypeDateTime, X: 40, Y: 180, Config: cfg(DateTimeConfig{
				Times: []TimeRule{{Days: []int{1, 2, 3, 4, 5}, From: "08:00", To: "18:00"}}})},
			{ID: "office", Type: TypeTransfer, X: 40, Y: 340, Config: cfg(TransferConfig{Target: "number", Number: "200"})},
			{ID: "record", Type: TypeRecord, X: 320, Y: 340, Config: cfg(RecordConfig{Prompts: items("hours.closed", "flow.record_after_tone"),
				Variable: "message", MaxSeconds: 120, SilenceSeconds: 5, Beep: true, StopKey: "#", QuietLevel: DefaultQuietLevel, HeardMS: DefaultHeardMS})},
			{ID: "mail", Type: TypeEmail, X: 320, Y: 500, Config: cfg(EmailConfig{To: "office@example.com",
				Subject: "Message from {{caller.number}}", Body: "{{caller.name}} ({{caller.number}}) left a message.", Recording: "message"})},
			{ID: "thanks", Type: TypeDisconnect, X: 320, Y: 660, Config: cfg(DisconnectConfig{Prompts: items("flow.recorded", "general.goodbye")})},
			{ID: "not_kept", Type: TypeDisconnect, X: 600, Y: 500, Config: cfg(DisconnectConfig{Prompts: items("flow.not_available", "general.goodbye")})},
		},
		Edges: []Edge{{From: "start", Port: "next", To: "open"}, {From: "open", Port: "match", To: "office"},
			{From: "open", Port: "no_match", To: "record"}, {From: "record", Port: "recorded", To: "mail"},
			{From: "record", Port: "empty", To: "thanks"}, {From: "record", Port: "not_kept", To: "not_kept"}, {From: "mail", Port: "sent", To: "thanks"}, {From: "mail", Port: "failed", To: "thanks"}},
	}
	// The company's office hours, then the office, or a message by mail;
	// the office hours, the destination and the address are the person's
	// to choose (the designer takes the department's office hours).
	closed := Document{Format: Format, Version: FormatVersion, Limits: DefaultLimits,
		Variables: []Variable{{Name: "message", Type: "string"}},
		Nodes: []Node{
			{ID: "start", Type: TypeStart, X: 40, Y: 40, Config: cfg(StartConfig{})},
			{ID: "hours", Type: TypeOfficeHours, X: 40, Y: 180, Config: cfg(OfficeHoursConfig{})},
			{ID: "team", Type: TypeTransfer, X: 40, Y: 340, Config: cfg(TransferConfig{Target: "destination"})},
			{ID: "closed", Type: TypePlay, X: 320, Y: 340, Config: cfg(PlayConfig{Prompts: items("hours.closed")})},
			{ID: "record", Type: TypeRecord, X: 320, Y: 480, Config: cfg(RecordConfig{Prompts: items("flow.record_after_tone"),
				Variable: "message", MaxSeconds: 120, SilenceSeconds: 5, Beep: true, StopKey: "#", QuietLevel: DefaultQuietLevel, HeardMS: DefaultHeardMS})},
			{ID: "mail", Type: TypeEmail, X: 320, Y: 640, Config: cfg(EmailConfig{
				Subject: "Message from {{caller.number}}", Body: "{{caller.name}} ({{caller.number}}) left a message.", Recording: "message"})},
			{ID: "thanks", Type: TypeDisconnect, X: 320, Y: 800, Config: cfg(DisconnectConfig{Prompts: items("flow.recorded", "general.goodbye")})},
			{ID: "not_kept", Type: TypeDisconnect, X: 600, Y: 640, Config: cfg(DisconnectConfig{Prompts: items("flow.not_available", "general.goodbye")})},
		},
		Edges: []Edge{{From: "start", Port: "next", To: "hours"}, {From: "hours", Port: "open", To: "team"},
			{From: "hours", Port: "closed", To: "closed"}, {From: "hours", Port: "break", To: "closed"},
			{From: "hours", Port: "holiday", To: "closed"}, {From: "closed", Port: "next", To: "record"},
			{From: "record", Port: "recorded", To: "mail"}, {From: "record", Port: "empty", To: "thanks"}, {From: "record", Port: "not_kept", To: "not_kept"},
			{From: "mail", Port: "sent", To: "thanks"}, {From: "mail", Port: "failed", To: "thanks"}},
	}
	// Holidays and closed days say so and hang up; open hours go on.
	holiday := Document{Format: Format, Version: FormatVersion, Limits: DefaultLimits, Variables: []Variable{},
		Nodes: []Node{
			{ID: "start", Type: TypeStart, X: 40, Y: 40, Config: cfg(StartConfig{})},
			{ID: "hours", Type: TypeOfficeHours, X: 40, Y: 180, Config: cfg(OfficeHoursConfig{})},
			{ID: "team", Type: TypeTransfer, X: 40, Y: 340, Config: cfg(TransferConfig{Target: "destination"})},
			{ID: "holiday", Type: TypeDisconnect, X: 320, Y: 340, Config: cfg(DisconnectConfig{Prompts: items("hours.holiday", "hours.call_again")})},
			{ID: "closed", Type: TypeDisconnect, X: 600, Y: 340, Config: cfg(DisconnectConfig{Prompts: items("hours.closed", "hours.call_again")})},
		},
		Edges: []Edge{{From: "start", Port: "next", To: "hours"}, {From: "hours", Port: "open", To: "team"},
			{From: "hours", Port: "holiday", To: "holiday"}, {From: "hours", Port: "closed", To: "closed"},
			{From: "hours", Port: "break", To: "closed"}},
	}
	// The caller waits in a queue or presses 1 and is called back from an
	// extension once they hung up.
	callback := Document{Format: Format, Version: FormatVersion, Limits: DefaultLimits, Variables: []Variable{},
		Nodes: []Node{
			{ID: "start", Type: TypeStart, X: 40, Y: 40, Config: cfg(StartConfig{})},
			{ID: "offer", Type: TypeMenu, X: 40, Y: 180, Config: cfg(MenuConfig{
				Prompts: []Item{{Prompt: "general.thank_you_for_calling"}, {Prompt: "queue.callback_offer", Vars: map[string]string{"key": "'1'"}}},
				Options: []string{"1"}, TimeoutSeconds: 5, Repeats: 0, MaxInvalid: 1})},
			{ID: "booked", Type: TypePlay, X: 40, Y: 340, Config: cfg(PlayConfig{Prompts: items("queue.callback_registered")})},
			{ID: "call_back", Type: TypeMakeCall, X: 40, Y: 480, Config: cfg(MakeCallConfig{Number: "{{caller.number}}", When: "after_call"})},
			{ID: "goodbye", Type: TypeDisconnect, X: 40, Y: 620, Config: cfg(DisconnectConfig{Prompts: items("general.goodbye")})},
			{ID: "queue", Type: TypeTransfer, X: 320, Y: 340, Config: cfg(TransferConfig{Target: "destination"})},
		},
		Edges: []Edge{{From: "start", Port: "next", To: "offer"}, {From: "offer", Port: "1", To: "booked"},
			{From: "offer", Port: "timeout", To: "queue"}, {From: "offer", Port: "invalid", To: "queue"},
			{From: "booked", Port: "next", To: "call_back"}, {From: "call_back", Port: "next", To: "goodbye"}},
	}
	// Callers the phonebook knows go straight to their contact person;
	// everyone else to the front desk.
	known := Document{Format: Format, Version: FormatVersion, Limits: DefaultLimits,
		Variables: []Variable{{Name: "name", Type: "string"}, {Name: "company", Type: "string"}},
		Nodes: []Node{
			{ID: "start", Type: TypeStart, X: 40, Y: 40, Config: cfg(StartConfig{})},
			{ID: "lookup", Type: TypeLookup, X: 40, Y: 180, Config: cfg(LookupConfig{Provider: "phonebook", Number: "caller.number",
				NameVariable: "name", CompanyVariable: "company", WhileWaiting: items()})},
			{ID: "known", Type: TypeTransfer, X: 40, Y: 340, Config: cfg(TransferConfig{Target: "destination"})},
			{ID: "welcome", Type: TypePlay, X: 320, Y: 340, Config: cfg(PlayConfig{Prompts: items("general.thank_you_for_calling")})},
			{ID: "front_desk", Type: TypeTransfer, X: 320, Y: 480, Config: cfg(TransferConfig{Target: "destination"})},
		},
		Edges: []Edge{{From: "start", Port: "next", To: "lookup"}, {From: "lookup", Port: "found", To: "known"},
			{From: "lookup", Port: "not_found", To: "welcome"}, {From: "welcome", Port: "next", To: "front_desk"}},
	}
	// The caller is put through; when the other side hangs up first the
	// caller rates the call with a key, and the rating goes into the log.
	// It speaks by text to speech or an own recording of the question.
	survey := Document{Format: Format, Version: FormatVersion, Limits: DefaultLimits,
		Variables: []Variable{{Name: "score", Type: "string"}},
		Nodes: []Node{
			{ID: "start", Type: TypeStart, X: 40, Y: 40, Config: cfg(StartConfig{})},
			{ID: "team", Type: TypeTransfer, X: 40, Y: 180, Config: cfg(TransferConfig{Target: "destination"})},
			{ID: "survey", Type: TypeMenu, X: 40, Y: 340, Config: cfg(MenuConfig{
				Prompts: []Item{{Text: "How happy were you with this call? Press 1 for not at all, up to 5 for very."}},
				Options: []string{"1", "2", "3", "4", "5"}, TimeoutSeconds: 8, Repeats: 1, MaxInvalid: 2, Variable: "score"})},
			{ID: "note", Type: TypeLog, X: 40, Y: 500, Config: cfg(LogConfig{Message: "survey {{caller.number}} {{score}}"})},
			{ID: "thanks", Type: TypeDisconnect, X: 40, Y: 660, Config: cfg(DisconnectConfig{Prompts: items("general.goodbye")})},
		},
		Edges: []Edge{{From: "start", Port: "next", To: "team"}, {From: "team", Port: "after_call", To: "survey"},
			{From: "survey", Port: "1", To: "note"}, {From: "survey", Port: "2", To: "note"}, {From: "survey", Port: "3", To: "note"},
			{From: "survey", Port: "4", To: "note"}, {From: "survey", Port: "5", To: "note"},
			{From: "survey", Port: "timeout", To: "thanks"}, {From: "survey", Port: "invalid", To: "thanks"},
			{From: "note", Port: "next", To: "thanks"}},
	}
	// The call is recorded only on a clear yes (P100): "record nothing"
	// holds from the start, and only the key 1 turns it into "record";
	// silence, another key, a hang-up or an error leave it at no.
	consent := Document{Format: Format, Version: FormatVersion, Limits: DefaultLimits, Variables: []Variable{},
		Nodes: []Node{
			{ID: "start", Type: TypeStart, X: 40, Y: 40, Config: cfg(StartConfig{})},
			{ID: "refused", Type: TypeRecordCall, X: 40, Y: 180, Config: cfg(RecordCallConfig{Record: "no"})},
			{ID: "ask", Type: TypeMenu, X: 40, Y: 340, Config: cfg(MenuConfig{
				Prompts: []Item{{Prompt: "recording.ask_key", Vars: map[string]string{"key": "'1'"}}},
				Options: []string{"1"}, TimeoutSeconds: 5, Repeats: 0, MaxInvalid: 1})},
			{ID: "agreed", Type: TypeRecordCall, X: 320, Y: 500, Config: cfg(RecordCallConfig{Record: "yes"})},
			{ID: "team", Type: TypeTransfer, X: 40, Y: 660, Config: cfg(TransferConfig{Target: "destination"})},
		},
		Edges: []Edge{{From: "start", Port: "next", To: "refused"}, {From: "refused", Port: "next", To: "ask"},
			{From: "ask", Port: "1", To: "agreed"}, {From: "ask", Port: "timeout", To: "team"}, {From: "ask", Port: "invalid", To: "team"},
			{From: "agreed", Port: "next", To: "team"}},
	}
	out := []Template{{ID: "closed_hours", Document: closed}, {ID: "menu", Document: menu}, {ID: "queue_callback", Document: callback},
		{ID: "customer_lookup", Document: known}, {ID: "holiday", Document: holiday}, {ID: "survey_after_call", Document: survey},
		{ID: "recording_consent", Document: consent}, {ID: "order_status", Document: orders},
		{ID: "after_hours", Document: night}}
	for i := range out {
		out[i].Document = canonical(out[i].Document)
	}
	return out
}

// canonical is a document as the server writes it: every config in its
// canonical form, lists empty and never null.
func canonical(d Document) Document {
	var out Document
	if err := json.Unmarshal(d.JSON(), &out); err != nil {
		return d
	}
	out.normalize()
	return out
}

// TemplateByID returns a ready-made flow.
func TemplateByID(id string) (Document, bool) {
	for _, t := range Templates() {
		if t.ID == id {
			return t.Document, true
		}
	}
	return Document{}, false
}
