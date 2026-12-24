package ari

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// IdleTimeout is how long the client keeps an idle connection to
// Asterisk's HTTP server for the next request. Asterisk closes an idle
// connection after session_keep_alive (http.conf, 15 s by default, which
// NeoPBX keeps); the client lets go of it well before, so a request
// never goes out on a connection Asterisk is closing.
const IdleTimeout = 5 * time.Second

// newTransport is the default client's transport: Go's default with
// IdleTimeout.
func newTransport() *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.IdleConnTimeout = IdleTimeout
	return tr
}

// A request goes out again, once and on a new connection, when the
// connection it went out on had served an earlier request and closed
// under it before any byte of the answer came (Asterisk closing an idle
// connection in that moment). Only a request whose repeat cannot act
// twice goes out again; repeatOf says which, by operation.
type repeat struct {
	// done is the status a repeated request answers when the first one
	// went through: the repeat counts as success then. It holds only for
	// the repeat after a connection failure; the same status on a first
	// request is an error as always.
	done int
	// doneMessage, when set, must also be in Asterisk's message: a dial's
	// 409 means done only as "not in the 'Down' state", never as "not in
	// Stasis application", which dialChannel waits out.
	doneMessage string
	// get, with done 409, reads the object the first request made
	// (bridges/<id>, channels/<channelId>) into the answer.
	get bool
}

// repeatOf is the repeat rule of an operation; ok is false for one that
// never goes out twice.
//
//   - GET, PUT and DELETE read or set a state: a second request finds or
//     leaves Asterisk as the first did. A second DELETE of something the
//     first removed answers 404.
//   - POSTs that set a state (answer, ring, progress, hold, mute, music on
//     hold, variables, presence, the subscription, muting a recording)
//     leave it as the first did, and the client's own event may come
//     twice; stopping a recording answers 404 and
//     taking a channel out of a bridge 422 the second time.
//   - POSTs that make something with an id of ours (a bridge, an
//     originated or created channel, an external media channel): Asterisk
//     answers 409 "already exists" when the first went through, and the
//     answer is read from the object.
//   - Dialling a channel made with channels/create: a second dial finds it
//     out of the Down state and answers 409 "Channel is not in the 'Down'
//     state". Its other 409, "Channel not in Stasis application", goes to
//     dialChannel's wait as before.
//   - Never again: playing media (Asterisk does not refuse a playback id
//     twice and would play it twice), DTMF, redirect, continue, transfer
//     progress, recording, snooping (a snoop id that exists fails as 500,
//     not as "exists") and adding a channel to a bridge.
func repeatOf(op, method string) (repeat, bool) {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPut:
		return repeat{}, true
	case http.MethodDelete:
		return repeat{done: http.StatusNotFound}, true
	}
	switch op {
	case "answer channel", "ring channel", "send progress", "hold channel", "mute channel",
		"start music on hold", "set channel variable", "set global variable", "set presence",
		"subscribe", "start bridge music on hold", "mute recording", "ask for an event":
		return repeat{}, true
	case "stop recording":
		return repeat{done: http.StatusNotFound}, true
	case "remove channel from bridge":
		return repeat{done: http.StatusUnprocessableEntity}, true
	case "create bridge", "originate channel", "create channel", "external media":
		// Also for an emergency call's leg: with the engine's own channel id
		// a repeat cannot place a second call while the first channel
		// exists (409), and when the first request never reached Asterisk
		// the repeat is what places the call. Not repeating would fail an
		// emergency call that could have gone out.
		return repeat{done: http.StatusConflict, get: true}, true
	case "dial channel":
		return repeat{done: http.StatusConflict, doneMessage: "not in the 'down' state"}, true
	}
	return repeat{}, false
}

// isDone reports whether a repeated request's answer says the first one
// went through.
func (r repeat) isDone(status int, body []byte) bool {
	if r.done == 0 || status != r.done {
		return false
	}
	if r.doneMessage == "" {
		return true
	}
	var msg struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &msg)
	return strings.Contains(strings.ToLower(msg.Message), r.doneMessage)
}

// createdAt is where the object a POST of ours made can be read: the
// bridge's own path, or the channel its channelId names.
func createdAt(path string, q url.Values) string {
	if strings.HasPrefix(path, "bridges/") {
		return path
	}
	if id := q.Get("channelId"); id != "" {
		return "channels/" + seg(id)
	}
	return ""
}

// closedUnder reports whether err is a connection closing under a
// request: an end of stream, a reset or a broken pipe.
func closedUnder(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) ||
		strings.Contains(err.Error(), "server closed idle connection")
}
