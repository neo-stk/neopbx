package ami

import (
	"bufio"
	"context"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

// fakeManager is a manager interface that logs every client in and hands
// each later action to answer, which writes the reply or closes the
// connection.
func fakeManager(t *testing.T, answer func(conn net.Conn, action Event)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				r := textproto.NewReader(bufio.NewReader(conn))
				_, _ = conn.Write([]byte("Asterisk Call Manager/11.0.0\r\n"))
				for {
					m, _, err := read(r)
					if err != nil {
						return
					}
					if m["Action"] == "Login" {
						_ = write(conn, "Response: Success", "ActionID: "+m["ActionID"], "Message: Authentication accepted")
						continue
					}
					answer(conn, m)
				}
			}()
		}
	}()
	return ln.Addr().String()
}

func connectedClient(t *testing.T, addr string) *Client {
	t.Helper()
	c := New(Config{Addr: addr, Username: "neopbx-security", Secret: "test", DialTimeout: time.Second,
		MinBackoff: time.Hour, MaxBackoff: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go c.Run(ctx, func(Event) {})
	deadline := time.Now().Add(5 * time.Second)
	for !c.Connected() {
		if time.Now().After(deadline) {
			t.Fatal("the client did not log in")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Connected is set just before the connection is kept for actions.
	for {
		c.mu.Lock()
		up := c.conn != nil
		c.mu.Unlock()
		if up {
			return c
		}
		time.Sleep(time.Millisecond)
	}
}

// A running fax is found by its file in FAXSessions' list.
func TestRunningFindsAFaxByItsFile(t *testing.T) {
	addr := fakeManager(t, func(conn net.Conn, m Event) {
		id := m["ActionID"]
		_ = write(conn, "Response: Success", "ActionID: "+id, "EventList: start", "Message: FAXSessionsEntry event list will follow")
		_ = write(conn, "Event: FAXSessionsEntry", "ActionID: "+id, "Channel: PJSIP/trk-1-00000007", "SessionNumber: 3",
			"SessionType: T.38", "Operation: send", "State: Active", "Files: /var/spool/neopbx/fax/ab12/fax.tif")
		_ = write(conn, "Event: FAXSessionsComplete", "ActionID: "+id, "EventList: Complete", "Total: 1")
	})
	s := &FaxSessions{C: connectedClient(t, addr)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for file, want := range map[string]bool{"/var/spool/neopbx/fax/ab12/fax.tif": true, "/var/spool/neopbx/fax/cd34/fax.tif": false} {
		got, err := s.Running(ctx, file)
		if err != nil || got != want {
			t.Errorf("Running(%s) = %v, %v; want %v", file, got, err, want)
		}
	}
}

// A connection that breaks while FAXSessions is on its way says nothing
// about the fax: Running fails instead of answering "not running", so a
// restart does not finish (and send again) a fax Asterisk still runs.
func TestRunningFailsWhenTheConnectionBreaksBeforeTheAnswer(t *testing.T) {
	addr := fakeManager(t, func(conn net.Conn, m Event) {
		if strings.EqualFold(m["Action"], "FAXSessions") {
			conn.Close()
		}
	})
	s := &FaxSessions{C: connectedClient(t, addr)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	runs, err := s.Running(ctx, "/var/spool/neopbx/fax/ab12/fax.tif")
	if err == nil {
		t.Fatalf("Running = %v without an error after the connection broke", runs)
	}
}
