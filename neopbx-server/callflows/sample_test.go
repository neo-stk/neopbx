package callflows

import "github.com/neodeskapp/neopbx/neopbx-server/calling"

// sampleFlow has one node of every component, connected so that every
// port leads somewhere.
func sampleFlow() Document {
	f := newFlow().
		variable("choice", "string", "").variable("waiting", "number", "0").variable("pin", "string", "").variable("tries", "number", "0").
		variable("message", "string", "").variable("status", "number", "0").variable("body", "string", "").
		variable("customer", "string", "").variable("company", "string", "").variable("said", "string", "").
		variable("round", "number", "0").variable("state", "string", "").
		node("start", TypeStart, StartConfig{}).
		node("hello", TypePlay, PlayConfig{Prompts: []Item{{Prompt: "ivr.welcome"}, {Text: "Hello {{caller.name}}"}}, Interruptible: true}).
		node("hours", TypeOfficeHours, OfficeHoursConfig{ScheduleID: "1"}).
		node("xmas", TypeDateTime, DateTimeConfig{Times: []TimeRule{{Days: []int{1, 2, 3, 4, 5}, From: "08:00", To: "18:00"}},
			Dates: []DateRange{{From: "2027-12-24", To: "2027-12-26"}}}).
		node("menu", TypeMenu, MenuConfig{Prompts: []Item{{Prompt: "ivr.option_sales", Vars: map[string]string{"key": "'1'"}}},
			Options: []string{"1", "2", "3"}, TimeoutSeconds: 5, Repeats: 1, MaxInvalid: 2, Variable: "choice"}).
		node("pin", TypeInput, InputConfig{Prompts: []Item{{Prompt: "flow.enter_digits"}}, Variable: "pin", MinDigits: 4, MaxDigits: 6,
			StopKey: "#", Valid: "len(pin) >= 4"}).
		node("lookup", TypeHTTP, HTTPConfig{Method: "POST", URL: "https://crm.example/orders?pin={{pin}}",
			Headers: []Header{{Name: "Authorization", Value: "Bearer {{secret.api_key}}"}}, Body: `{"caller":"{{caller.number}}"}`,
			ContentType: "application/json", TimeoutMS: 2000, MaxBytes: 4096, Status: "status", BodyVar: "body",
			Extract: []Extract{{Variable: "customer", Path: "customer.name"}}}).
		node("known", TypeCondition, ConditionConfig{Branches: []Branch{{ID: "vip", Label: "VIP", When: "status == 200 && customer != ''"}}}).
		node("count", TypeSet, SetConfig{Assignments: []Assignment{{Variable: "tries", Value: "tries + 1"}}}).
		node("again", TypeLoop, LoopConfig{Count: 2, Variable: "round"}).
		node("phonebook", TypeLookup, LookupConfig{Provider: "phonebook", Number: "caller.number", NameVariable: "customer",
			CompanyVariable: "company"}).
		node("note", TypeLog, LogConfig{Message: "caller {{caller.number}} chose {{choice}}"}).
		node("voice", TypeSpeechInput, SpeechInputConfig{Variable: "said", TimeoutSeconds: 5}).
		node("rec", TypeRecord, RecordConfig{Prompts: []Item{{Prompt: "ivr.welcome"}}, Variable: "message", MaxSeconds: 60, Beep: true, StopKey: "#"}).
		node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "Message from {{caller.number}}", Body: "Recording {{message}}"}).
		node("callback", TypeMakeCall, MakeCallConfig{ExtensionID: "1", Number: "{{caller.number}}", When: "after_call"}).
		node("ext", TypeExtensionGet, ExtensionStatusConfig{ExtensionID: "1", Variable: "state"}).
		node("consent", TypeRecordCall, RecordCallConfig{Record: "no"}).
		node("tag", TypeTagCall, TagCallConfig{Tag: "sales"}).
		node("vip", TypeShowCallerAs, ShowCallerAsConfig{Name: "Sales: {{caller.name}}"}).
		node("text", TypeSendSMS, SendSMSConfig{To: "{{caller.number}}", Text: "We call you back soon."}).
		node("team", TypeChatPost, ChatPostConfig{Text: "{{caller.number}} left a message"}).
		node("hook", TypeWebhook, WebhookConfig{Event: "message_left", Variables: []string{"message"}}).
		node("sub", TypeSubFlow, SubFlowConfig{FlowID: "2", Inputs: []string{"message"}, Outputs: []string{"state"}}).
		node("back", TypeGoBack, GoBackConfig{}).
		node("german", TypeSetLanguage, SetLanguageConfig{Language: "de"}).
		node("queue", TypeQueueStatus, QueueStatusConfig{QueueID: "1", WaitingVariable: "waiting"}).
		node("agent", TypeAgentLogin, AgentLoginConfig{Action: "logout", QueueID: "1"}).
		node("voice_chat", TypeDiscord, DiscordConfig{ChannelID: "1", AloneSeconds: 30, Enter: DiscordRing, RingSeconds: 25, ChatMessage: "on", SoundJoin: "standard"}).
		node("sales", TypeTransfer, TransferConfig{Target: "destination", Destination: &calling.Destination{Kind: "extension", ID: "1"}}).
		node("outside", TypeTransfer, TransferConfig{Target: "number", Number: "+49302312{{5000 + 17}}"}).
		node("bye", TypeDisconnect, DisconnectConfig{Prompts: []Item{{Prompt: "general.goodbye"}}}).
		edge("start", "next", "hello").
		edge("hello", "next", "hours").
		edge("hours", "open", "xmas").edge("hours", "closed", "rec").edge("hours", "break", "rec").edge("hours", "holiday", "rec").
		edge("xmas", "match", "rec").edge("xmas", "no_match", "menu").
		edge("menu", "1", "ext").edge("menu", "2", "pin").edge("menu", "3", "voice").edge("menu", "timeout", "bye").edge("menu", "invalid", "bye").
		edge("ext", "next", "tag").edge("tag", "next", "vip").edge("vip", "next", "consent").edge("consent", "next", "german").edge("german", "next", "queue").
		edge("queue", "available", "agent").edge("agent", "done", "sales").edge("agent", "not_agent", "sales").edge("queue", "busy", "sales").edge("queue", "nobody", "voice_chat").
		edge("voice_chat", "no_answer", "rec").edge("voice_chat", "unavailable", "rec").edge("voice_chat", "ended", "bye").edge("queue", "error", "bye").
		edge("pin", "valid", "lookup").edge("pin", "invalid", "count").edge("pin", "timeout", "bye").
		edge("count", "next", "again").edge("again", "repeat", "pin").edge("again", "done", "bye").
		edge("lookup", "ok", "known").edge("lookup", "error", "phonebook").
		edge("known", "vip", "sales").edge("known", "else", "note").
		edge("phonebook", "found", "note").edge("phonebook", "not_found", "note").
		edge("note", "next", "outside").
		edge("voice", "recognized", "note").edge("voice", "no_match", "bye").edge("voice", "error", "bye").
		edge("rec", "recorded", "mail").edge("rec", "empty", "bye").
		edge("mail", "sent", "text").edge("mail", "failed", "text").
		edge("text", "sent", "team").edge("text", "failed", "team").
		edge("team", "sent", "hook").edge("team", "failed", "hook").edge("hook", "next", "sub").
		edge("sub", "done", "callback").edge("sub", "error", "back").
		edge("callback", "next", "bye")
	f.TimeZone = "Europe/Berlin"
	return f.Document
}
