package meetings

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/neo-stk/neopbx/neopbx-server/console/kit"
	"github.com/neo-stk/neopbx/neopbx-server/console/ws"
)

// The SFU's signalling socket goes through the server, so the meeting
// page needs one address and one certificate: /sfu/rtc (and /sfu/rtc/v1,
// which newer clients try first) are passed on to LiveKit on the loopback
// with their query, which carries the token LiveKit checks. Media does
// not pass the server: it goes between the browser and LiveKit's media
// ports.

// sfuPaths are the socket paths of LiveKit's signalling.
var sfuPaths = []string{"/sfu/rtc", "/sfu/rtc/v1"}

// sfuMaxMessage is the largest signalling message a browser may send.
const sfuMaxMessage = 1 << 20

func registerSFU(h *handlers) {
	if h.d.Sockets != nil {
		for _, p := range sfuPaths {
			h.d.Sockets.Handle(p, h.sfuSocket)
		}
	}
}

func (h *handlers) sfuSocket(u *ws.Upgrade) {
	if !u.CheckOrigin() {
		return
	}
	sfu := h.svc.SFU()
	if sfu == nil {
		u.Refuse(http.StatusServiceUnavailable)
		return
	}
	if u.R.URL.Query().Get("access_token") == "" {
		u.Refuse(http.StatusUnauthorized)
		return
	}
	upstream := "ws://" + strings.TrimPrefix(strings.TrimPrefix(sfu.URL, "http://"), "ws://") + strings.TrimPrefix(u.R.URL.Path, "/sfu")
	if q := u.R.URL.RawQuery; q != "" {
		upstream += "?" + q
	}
	ctx, cancel := context.WithTimeout(u.R.Context(), 10*time.Second)
	up, resp, err := websocket.Dial(ctx, upstream, &websocket.DialOptions{HTTPHeader: http.Header{"X-Forwarded-For": {kit.ClientIP(u.R)}}})
	cancel()
	if err != nil {
		status := http.StatusServiceUnavailable
		if resp != nil && resp.StatusCode >= 400 && resp.StatusCode < 500 {
			// LiveKit refused the token: the browser learns the same.
			status = resp.StatusCode
		}
		u.Refuse(status)
		return
	}
	up.SetReadLimit(8 << 20)
	conn, ok := u.Accept(ws.AcceptOptions{Kind: "sfu", MaxPayload: sfuMaxMessage})
	if !ok {
		_ = up.CloseNow()
		return
	}
	defer conn.Wait()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			typ, data, err := up.Read(conn.Context())
			if err != nil {
				code := websocket.CloseStatus(err)
				if code == -1 {
					code = websocket.StatusTryAgainLater
				}
				conn.Close(int(code), "")
				return
			}
			if !conn.SendWait(typ == websocket.MessageBinary, data) {
				_ = up.Close(websocket.StatusGoingAway, "")
				return
			}
		}
	}()
	for {
		binary, data, err := conn.Read()
		if err != nil {
			code := ws.CloseStatus(err)
			if code <= 0 {
				code = int(websocket.StatusGoingAway)
			}
			_ = up.Close(websocket.StatusCode(code), "")
			break
		}
		typ := websocket.MessageText
		if binary {
			typ = websocket.MessageBinary
		}
		wctx, cancel := context.WithTimeout(conn.Context(), 10*time.Second)
		err = up.Write(wctx, typ, data)
		cancel()
		if err != nil {
			conn.Close(int(websocket.StatusTryAgainLater), "")
			break
		}
	}
	<-done
}
