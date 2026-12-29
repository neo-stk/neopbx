package onsite

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Notice is an emergency call somebody on site is told about: who dialled
// which number, from where, and where they can be called back.
type Notice struct {
	CallID string
	// Number is the emergency number, such as 911.
	Number      string
	ExtensionID string
	Extension   string
	Name        string
	DeviceID    int64
	Device      string
	// Site is the site the phone is at, 0 for none, and SiteName its name.
	Site     int64
	SiteName string
	// Roams says the call came from an app or a browser, which is where its
	// person is.
	Roams bool
	// Callback is the number the call shows, which the emergency service calls
	// back.
	Callback string
	At       time.Time
	// Location is where the phone is, empty when nobody said.
	Location Location
	// Quiet rings nobody: the call was a while ago, and the server hears of it
	// only now (#2868).
	Quiet bool
}

// Ways are how somebody is told. Each may be nil, and none may wait for
// another.
type Ways struct {
	// Call rings a person's devices, and calls rang once one of them rings.
	Call func(ctx context.Context, extensionID string, n Notice, rang func()) error
	// Message writes to the people in the app, in one chat.
	Message func(ctx context.Context, people []string, n Notice) error
	// Mail writes to an address.
	Mail func(ctx context.Context, address string, n Notice) error
}

const (
	// waiting is how many notices may wait for their turn.
	waiting = 64
	// wayTimeout bounds one way to tell one person.
	wayTimeout = 30 * time.Second
	// placesTimeout bounds the read of the places: after it the last ones read
	// count.
	placesTimeout = 3 * time.Second
	// rungFor is how long a person who was rung about a caller is not rung
	// about the same one again: whoever dials 911 a second time is no news,
	// and the first ring may still go on. Messages and mails come each time.
	rungFor = 2 * time.Minute
)

// Notifier tells the people of a place about emergency calls from there. It
// stands beside the call: Tell never waits, and nothing here can end or delay
// the call.
type Notifier struct {
	// Places reads the places; the last ones read count when it fails.
	Places func(ctx context.Context) (Places, error)
	// Describe fills in who called and from where. When it fails the people
	// of the main office are told what is known. Nil leaves a notice as it is.
	Describe func(ctx context.Context, n *Notice) error
	Ways     Ways

	once  sync.Once
	queue chan Notice
	last  Places

	mu   sync.Mutex
	rung map[ring]time.Time
}

// ring is a person who was rung about a caller, by extension.
type ring struct{ person, caller string }

// again reports whether the person was rung about the caller a moment ago.
func (n *Notifier) again(r ring) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	for k, at := range n.rung {
		if time.Since(at) >= rungFor {
			delete(n.rung, k)
		}
	}
	_, ok := n.rung[r]
	return ok
}

func (n *Notifier) noteRing(r ring) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.rung == nil {
		n.rung = map[ring]time.Time{}
	}
	n.rung[r] = time.Now()
}

func (n *Notifier) init() { n.once.Do(func() { n.queue = make(chan Notice, waiting) }) }

// Tell hands a notice over and returns at once, also in the engine's loop.
func (n *Notifier) Tell(notice Notice) {
	n.init()
	select {
	case n.queue <- notice:
	default:
		logging.Logf("emergency", "ERROR: call %s: nobody on site is told about this emergency call, since %d notices wait already", notice.CallID, waiting)
	}
}

// Run tells people until ctx ends.
func (n *Notifier) Run(ctx context.Context) {
	n.init()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case notice := <-n.queue:
			n.tell(ctx, &wg, notice)
		}
	}
}

func (n *Notifier) tell(ctx context.Context, wg *sync.WaitGroup, notice Notice) {
	read, cancel := context.WithTimeout(ctx, placesTimeout)
	places, err := n.Places(read)
	cancel()
	if err != nil {
		logging.Logf("emergency", "WARN: call %s: the places could not be read, the last ones count: %v", notice.CallID, err)
		places = n.last
	}
	n.last = places
	if n.Describe != nil {
		read, cancel := context.WithTimeout(ctx, placesTimeout)
		if err := n.Describe(read, &notice); err != nil {
			logging.Logf("emergency", "WARN: call %s: who made this emergency call could not be read: %v", notice.CallID, err)
		}
		cancel()
	}
	place := places.Of(notice.Site)
	if !place.Tells() {
		return
	}
	notice.Location = places.Where(notice.DeviceID, notice.Site, notice.Roams)
	start := func(way, to string, fn func(context.Context, string, Notice) error) {
		if fn == nil {
			return
		}
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, wayTimeout)
			defer cancel()
			if err := fn(ctx, to, notice); err != nil {
				logging.Logf("emergency", "ERROR: call %s: the %s to %s about the emergency call failed: %v", notice.CallID, way, to, err)
			}
		})
	}
	// The caller is told nothing about their own call
	people := slices.DeleteFunc(slices.Clone(place.Extensions), func(id string) bool { return id == notice.ExtensionID })
	for _, id := range people {
		r := ring{id, notice.ExtensionID}
		if n.Ways.Call == nil || notice.Quiet || r.caller != "" && n.again(r) {
			continue
		}
		start("call", id, func(ctx context.Context, id string, notice Notice) error {
			return n.Ways.Call(ctx, id, notice, func() { n.noteRing(r) })
		})
	}
	if message := n.Ways.Message; message != nil && len(people) > 0 {
		start("message", "the people on site", func(ctx context.Context, _ string, notice Notice) error {
			return message(ctx, people, notice)
		})
	}
	for _, a := range place.Addresses {
		start("mail", a, n.Ways.Mail)
	}
}
