package callflows

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/chat"
)

// fakeMessages keeps what a flow sends; fail makes texts and posts fail.
type fakeMessages struct {
	mu     sync.Mutex
	texts  []Text
	posts  []string
	events []FlowEvent
	fail   bool
}

func (m *fakeMessages) Text(_ context.Context, t Text) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return chat.ErrOptedOut
	}
	m.texts = append(m.texts, t)
	return nil
}

func (m *fakeMessages) Post(_ context.Context, dept int64, flow, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return errors.New("no chat")
	}
	m.posts = append(m.posts, flow+"|"+body)
	return nil
}

func (m *fakeMessages) Emit(_ context.Context, ev FlowEvent) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, ev)
}

// messagesFlow texts the caller, posts in the team chat, tells the
// webhooks and puts the call through to Bob; a failed text or post says
// goodbye.
func messagesFlow() *flow {
	return newFlow().variable("order", "string", "48213").variable("pin", "string", "1234").
		node("start", TypeStart, StartConfig{}).
		node("sms", TypeSendSMS, SendSMSConfig{To: "{{caller.number}}", Text: "Order {{order}} has shipped"}).
		node("post", TypeChatPost, ChatPostConfig{Text: "{{caller.name}} asked about order {{order}}"}).
		node("hook", TypeWebhook, WebhookConfig{Event: "order_checked", Variables: []string{"order"}}).
		node("sales", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
		node("bye", TypeDisconnect, bye()).
		edge("start", "next", "sms").edge("sms", "sent", "post").edge("sms", "failed", "bye").
		edge("post", "sent", "hook").edge("post", "failed", "bye").edge("hook", "next", "sales")
}

// A text, a team chat post and a webhook event go out and the call goes
// on at once: the event carries only the variables the step names.
func TestAFlowTextsPostsAndTellsTheWebhooks(t *testing.T) {
	h := newHarness(t, messagesFlow().Document)
	m := &fakeMessages{}
	h.rt.Messages = m
	h.flows[1].Flow.Name = "Orders"
	h.callIn()
	if h.ports() != "start.next sms.sent post.sent hook.next" {
		t.Fatalf("ports %s", h.ports())
	}
	if !h.bob.Ringing() {
		t.Fatal("bob does not ring")
	}
	h.rt.Wait()
	m.mu.Lock()
	texts, posts, events := m.texts, m.posts, m.events
	m.mu.Unlock()
	if len(texts) != 1 || texts[0] != (Text{FlowID: 1, DepartmentID: 1, Flow: "Orders", DID: "+493023125100", To: "+493023125017",
		Body: "Order 48213 has shipped"}) {
		t.Errorf("texts %+v", texts)
	}
	if !slices.Equal(posts, []string{"Orders|Ben Schulz asked about order 48213"}) {
		t.Errorf("posts %v", posts)
	}
	if len(events) != 1 {
		t.Fatalf("events %+v", events)
	}
	ev := events[0]
	if ev.Name != "order_checked" || ev.FlowID != 1 || ev.Flow != "Orders" || ev.CallerNumber != "+493023125017" ||
		ev.CallerName != "Ben Schulz" || ev.DID != "+493023125100" || ev.CallID != "c1" || ev.DepartmentID != 1 {
		t.Errorf("event %+v", ev)
	}
	if len(ev.Values) != 1 || ev.Values["order"] == nil {
		t.Errorf("values %+v, want only order", ev.Values)
	}
	h.trunk.HangUp()
	h.settle()
	h.clean()
}

// A text that cannot go out, and a server without the chat part, take
// "failed".
func TestATextThatCannotGoOutTakesFailed(t *testing.T) {
	for name, m := range map[string]Messenger{"refused": &fakeMessages{fail: true}, "no chat": nil} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, messagesFlow().Document)
			h.rt.Messages = m
			h.callIn()
			if h.ports() != "start.next sms.failed" {
				t.Fatalf("ports %s", h.ports())
			}
			if got := h.plays(); !slices.Equal(got, []string{"1100"}) {
				t.Fatalf("plays %v", got)
			}
			h.trunk.HangUp()
			h.settle()
			want := map[string]string{"refused": "sms:chat_contact_opted_out", "no chat": "sms:no_chat"}[name]
			var details []string
			for _, segment := range h.record("c1").Segments {
				if segment.Kind == SegmentMessage && segment.Result == "refused" {
					details = append(details, segment.Detail)
				}
			}
			if !slices.Equal(details, []string{want}) {
				t.Errorf("recorded failures %q, want %s", details, want)
			}
			h.clean()
		})
	}
}

// Texts, posts and events count with mails against max_mails.
func TestMessagesCountAgainstTheMailLimit(t *testing.T) {
	d := messagesFlow()
	d.Limits.MaxMails = 2
	d.Fallback = toBob()
	h := newHarness(t, d.Document)
	m := &fakeMessages{}
	h.rt.Messages = m
	h.callIn()
	if h.ports() != "start.next sms.sent post.sent" {
		t.Fatalf("ports %s", h.ports())
	}
	h.rt.Wait()
	m.mu.Lock()
	events := len(m.events)
	m.mu.Unlock()
	if events != 0 {
		t.Fatalf("%d events past the limit", events)
	}
	h.trunk.HangUp()
	h.settle()
	if seg := h.flowSegment(h.record("c1")); seg.Result != ResultLimit {
		t.Fatalf("segment %+v", seg)
	}
	h.clean()
}

// The check wants a text and a number, a post's text, and an event name
// of small letters, digits and _ with variables the flow has.
func TestTheMessageStepsAreChecked(t *testing.T) {
	doc := func(typ string, cfg any, ports ...string) Document {
		f := newFlow().variable("order", "string", "").node("start", TypeStart, StartConfig{}).node("m", typ, cfg).
			node("bye", TypeDisconnect, bye()).edge("start", "next", "m")
		for _, p := range ports {
			f.edge("m", p, "bye")
		}
		return f.Document
	}
	for _, tc := range []struct {
		name  string
		doc   Document
		field string
		code  string
	}{
		{"a text", doc(TypeSendSMS, SendSMSConfig{To: "{{caller.number}}", Text: "Hello"}, "sent", "failed"), "", ""},
		{"a text without words", doc(TypeSendSMS, SendSMSConfig{To: "{{caller.number}}"}, "sent", "failed"), "text", FindRequired},
		{"a text to nobody", doc(TypeSendSMS, SendSMSConfig{Text: "Hello"}, "sent", "failed"), "to", FindRequired},
		{"a post", doc(TypeChatPost, ChatPostConfig{Text: "{{order}}"}, "sent", "failed"), "", ""},
		{"an empty post", doc(TypeChatPost, ChatPostConfig{}, "sent", "failed"), "text", FindRequired},
		{"an event", doc(TypeWebhook, WebhookConfig{Event: "order_checked", Variables: []string{"order"}}, "next"), "", ""},
		{"an event with a bad name", doc(TypeWebhook, WebhookConfig{Event: "Order checked"}, "next"), "event", FindEventName},
		{"an event without a name", doc(TypeWebhook, WebhookConfig{}, "next"), "event", FindRequired},
		{"an event with an unknown variable", doc(TypeWebhook, WebhookConfig{Event: "x", Variables: []string{"nope"}}, "next"),
			"variables.0", FindVariableUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, fs := Check(tc.doc, testEnv)
			got := ""
			for _, f := range fs {
				if f.NodeID == "m" && f.Severity == SeverityError {
					got = f.Field + " " + f.Code
				}
			}
			want := ""
			if tc.code != "" {
				want = tc.field + " " + tc.code
			}
			if got != want {
				t.Errorf("finding %q, want %q (%s)", got, want, show(fs))
			}
		})
	}
}

// Try it lists what the flow would send and sends nothing.
func TestATestRunListsTheMessages(t *testing.T) {
	prog, fs := Check(messagesFlow().Document, Env{})
	if HasErrors(fs) {
		t.Fatalf("%s", show(fs))
	}
	run, err := (&Debugger{}).Test(context.Background(), Flow{ID: 4, Number: "704", DepartmentID: 1}, prog, SecretSet{},
		Script{CallerNumber: "+493023125017", CallerName: "Nora Vogel"})
	if err != nil {
		t.Fatal(err)
	}
	want := []RunMessage{{Kind: "sms", To: "+493023125017", Text: "Order 48213 has shipped"},
		{Kind: "chat", Text: "Nora Vogel asked about order 48213"}, {Kind: "webhook", Text: "order_checked"}}
	if !slices.Equal(run.Messages, want) {
		t.Fatalf("messages %+v", run.Messages)
	}
}
