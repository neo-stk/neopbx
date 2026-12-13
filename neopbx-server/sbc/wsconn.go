package sbc

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"
)

// WebSocketConn is a coder/websocket connection as a MessageConn.
type WebSocketConn struct {
	C      *websocket.Conn
	Remote net.Addr
	ctx    context.Context
	cancel context.CancelFunc
}

// NewWebSocketConn wraps c. The connection pings every 15 seconds and
// ends when a ping is not answered in 30 seconds.
func NewWebSocketConn(c *websocket.Conn, remote net.Addr) *WebSocketConn {
	ctx, cancel := context.WithCancel(context.Background())
	w := &WebSocketConn{C: c, Remote: remote, ctx: ctx, cancel: cancel}
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				pctx, cancel := context.WithTimeout(ctx, 30*time.Second)
				err := c.Ping(pctx)
				cancel()
				if err != nil {
					w.Close()
					return
				}
			}
		}
	}()
	return w
}

// ReadMessage reads the next binary message.
func (w *WebSocketConn) ReadMessage(limit int64) ([]byte, error) {
	w.C.SetReadLimit(limit)
	for {
		typ, b, err := w.C.Read(w.ctx)
		if err != nil {
			return nil, err
		}
		if typ == websocket.MessageBinary {
			return b, nil
		}
	}
}

// WriteMessage writes one binary message, waiting at most 30 seconds.
func (w *WebSocketConn) WriteMessage(b []byte) error {
	ctx, cancel := context.WithTimeout(w.ctx, 30*time.Second)
	defer cancel()
	return w.C.Write(ctx, websocket.MessageBinary, b)
}

// Close ends the connection.
func (w *WebSocketConn) Close() error {
	w.cancel()
	return w.C.CloseNow()
}

// RemoteAddr is the server's address, as far as the dialer knows it.
func (w *WebSocketConn) RemoteAddr() net.Addr { return w.Remote }

// DialWebSocket opens the tunnel's WebSocket at base (the console's
// address). The gateway proves who it is with its Hello, as on QUIC.
func DialWebSocket(ctx context.Context, base string, client *http.Client) (Link, error) {
	u, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	}
	u.Path = SocketPath
	u.RawQuery = ""
	c, _, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{HTTPClient: client})
	if err != nil {
		return nil, err
	}
	return NewWSLink(NewWebSocketConn(c, wsAddr{})), nil
}
