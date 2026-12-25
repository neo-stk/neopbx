package ami

import (
	"bufio"
	"bytes"
	"context"
	"log"
	"net"
	"net/textproto"
	"slices"
	"strings"
	"testing"
	"time"
)

// Run hands on the events Asterisk writes itself and leaves out one in
// which a field comes twice, has no proper name or is no field at all, and
// a message without a name. The log says so. None of them answers an
// action.
func TestOnlyRegularEventsAreHandedOn(t *testing.T) {
	var logged bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(old) })
	event := func(name string, more ...string) []string {
		return append([]string{"Event: " + name, "Privilege: security,all", "EventTV: 2026-12-25T19:00:00.000+0000", "Service: PJSIP"}, more...)
	}
	sent := [][]string{
		{"Response: Success", "ActionID: ping", "Ping: Pong"},
		{"SessionID: a84b4c76e66710", "RemoteAddress: IPV4/TCP/203.0.113.7/5060"},
		event("First", "RemoteAddress: IPV4/TCP/203.0.113.7/5060"),
		event("Twice", "RemoteAddress: IPV4/TCP/203.0.113.7/5060", "RemoteAddress: IPV4/TCP/203.0.113.8/5060"),
		event("TwiceWithASpace", "RemoteAddress: IPV4/TCP/203.0.113.7/5060", "RemoteAddress : IPV4/TCP/203.0.113.8/5060"),
		event("BadName", "Account ID: 100"),
		event("NoField", "just words"),
		event("Last", "AccountID: sip:100@example.org"),
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		_, _ = conn.Write([]byte("Asterisk Call Manager/11.0.0\r\n"))
		m, _, err := read(textproto.NewReader(bufio.NewReader(conn)))
		if err != nil {
			return
		}
		_ = write(conn, "Response: Success", "ActionID: "+m["ActionID"])
		for _, lines := range sent {
			_ = write(conn, lines...)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var got []string
	New(Config{Addr: ln.Addr().String(), Username: "neopbx-security", Secret: "test"}).Run(ctx, func(e Event) {
		got = append(got, e.Name())
		if e.Name() == "Last" {
			cancel()
		}
	})
	if !slices.Equal(got, []string{"First", "Last"}) {
		t.Errorf("handed on %s, want First, Last", strings.Join(got, ", "))
	}
	if n := strings.Count(logged.String(), "messages of Asterisk's manager interface left out: 1."); n != 1 {
		t.Errorf("the log says %d times that the first message was left out, want once:\n%s", n, logged.String())
	}
}

// An action ends with its own answer, not with a message in which a field
// comes twice, and the actions of two clients never share an id.
func TestAnActionTakesARegularAnswerOnly(t *testing.T) {
	ids := make(chan string, 2)
	addr := fakeManager(t, func(conn net.Conn, m Event) {
		ids <- m["ActionID"]
		_ = write(conn, "Event: Other", "ActionID: "+m["ActionID"], "Response: Error", "SessionID: 1", "SessionID: 2")
		_ = write(conn, "Response: Success", "ActionID: "+m["ActionID"], "Message: yes")
	})
	for range 2 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		got, err := connectedClient(t, addr).Action(ctx, "FAXSessions", nil)
		if err != nil || len(got) != 1 || got[0]["Message"] != "yes" {
			t.Errorf("the action's answer: %v %v", got, err)
		}
	}
	if a, b := <-ids, <-ids; a == b {
		t.Errorf("two clients' first actions have the same id %s", a)
	}
}
