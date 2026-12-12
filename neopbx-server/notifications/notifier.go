// Package notifications connects the call engine, chat and voicemail to
// the server's browser and mobile push transports.
package notifications

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/mobilepush"
	"github.com/neodeskapp/neopbx/neopbx-server/webpush"
)

type Notifier struct {
	browser *webpush.Notifier
	web     *webpush.Service
	mobile  *mobilepush.Service
	chat    chan browserNotice
	// sendBrowsers sends a queued push to browsers; nil is web.SendTo (a test sees what goes)
	sendBrowsers func(ctx context.Context, accounts []int64, m webpush.Message) (int, int, error)
	// browsersOn reports the server's switch for browser pushes; nil is web.On
	browsersOn func(ctx context.Context) bool
}

// browserNotice is a push for the browsers of some accounts: a chat
// message or a fax that arrived.
type browserNotice struct {
	accounts []int64
	message  webpush.Message
}

func New(web *webpush.Service, mobile *mobilepush.Service) *Notifier {
	n := &Notifier{web: web, mobile: mobile, chat: make(chan browserNotice, 128)}
	if web != nil {
		n.browser = webpush.NewNotifier(web)
	}
	return n
}

func (n *Notifier) Publish(e engine.LiveEvent) {
	if n.browser != nil {
		n.browser.Publish(e)
	}
	if n.mobile != nil {
		n.mobile.Publish(e)
	}
}

func (n *Notifier) SetConnected(connected func(string) bool) {
	if n.browser != nil {
		n.browser.SetConnected(connected)
	}
}

func (n *Notifier) Wakeable(id string) bool {
	return n.mobile.Wakeable(id)
}

// Silent reports a registered device not heard from lately (mobilepush).
func (n *Notifier) Silent(id string) bool {
	return n.mobile.Silent(id)
}

func (n *Notifier) Chat(browser, mobile []int64, id string, at time.Time) {
	if n.mobile != nil {
		n.mobile.Message(mobile, id, at)
	}
	n.toBrowsers(browser, webpush.Message{Type: "chat", ConversationID: id, At: httpx.TimeOf(at).String()})
}

// FaxReceived tells the browsers of the people who read a box that a fax
// arrived there (fax.Service.SetReceivedPush): no sender, number or
// subject, only which fax, so the page opens it if the person still may.
func (n *Notifier) FaxReceived(accounts []int64, fax int64, at time.Time) {
	n.toBrowsers(accounts, webpush.Message{Type: "fax", FaxID: strconv.FormatInt(fax, 10), At: httpx.TimeOf(at).String()})
}

// toBrowsers queues a push for the browsers of accounts; the queue keeps
// the caller (chat, the fax queue) from waiting on the push services.
func (n *Notifier) toBrowsers(accounts []int64, m webpush.Message) {
	if n.web == nil || len(accounts) == 0 {
		return
	}
	select {
	case n.chat <- browserNotice{accounts: append([]int64(nil), accounts...), message: m}:
	default:
		logging.Logf("push", "browser push queue is full, a %s push is dropped", m.Type)
	}
}

func (n *Notifier) Voicemail(box, message int64, at time.Time) {
	if n.mobile != nil {
		n.mobile.Voicemail(box, message, at)
	}
}

// Fax wakes the phones of accounts for a fax (fax.Service.SetPush).
func (n *Notifier) Fax(accounts []int64, fax int64, at time.Time) {
	if n.mobile != nil {
		n.mobile.Fax(accounts, fax, at)
	}
}

func (n *Notifier) Run(ctx context.Context) {
	var wg sync.WaitGroup
	if n.browser != nil {
		wg.Go(func() { n.browser.Run(ctx) })
	}
	if n.mobile != nil {
		wg.Go(func() { n.mobile.Run(ctx) })
	}
	defer wg.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case notice := <-n.chat:
			// The server's switch for browser pushes holds for chat and fax as for calls
			on := n.browsersOn
			if on == nil {
				on = n.web.On
			}
			if !on(ctx) {
				continue
			}
			send := n.sendBrowsers
			if send == nil {
				send = n.web.SendTo
			}
			if _, _, err := send(ctx, notice.accounts, notice.message); err != nil {
				logging.Logf("push", "browser %s push: %v", notice.message.Type, err)
			}
		}
	}
}

var _ engine.Sink = (*Notifier)(nil)
