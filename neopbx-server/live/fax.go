package live

import (
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
)

// TypeFax is a change of a fax: it arrived or was queued, its sending
// went on, it was read, marked unread or deleted. The web caller's Fax
// tab loads its list and its count again.
const TypeFax = "fax.changed"

// Fax is a change of a fax in a box.
type Fax struct {
	ID           string `json:"id"`
	BoxID        string `json:"box_id"`
	DepartmentID string `json:"department_id"`
	Direction    string `json:"direction"`
	Status       string `json:"status"`
	// Event says what happened: received, queued, sending, receiving,
	// progress (a running fax got further: a page, the speed, the
	// stage), sent, failed, retry_scheduled, cancelled, read, unread or
	// deleted.
	Event string `json:"event"`
	// How far the fax got, as GET /api/faxes/{id} says it (docs/fax.md,
	// Progress): the stage, the page going over now, the pages done and
	// the page count, the speed, the tries and the next one, the reason.
	// A running fax's change comes at most once a second.
	Stage     string `json:"stage"`
	Page      int    `json:"page"`
	PagesDone int    `json:"pages_done"`
	Pages     int    `json:"pages"`
	RateBPS   int    `json:"rate_bps"`
	// How far the page is as the message goes out, how long it takes in
	// all and how long the whole fax still takes, in milliseconds; 0 where
	// it is not known. A client draws the movement from them.
	PageElapsedMS  int64       `json:"page_elapsed_ms"`
	PageEstimateMS int64       `json:"page_estimate_ms"`
	LeftMS         int64       `json:"left_ms"`
	T38            bool        `json:"t38"`
	Attempts       int         `json:"attempts"`
	MaxAttempts    int         `json:"max_attempts"`
	NextAttemptAt  *httpx.Time `json:"next_attempt_at"`
	Error          string      `json:"error"`
	// SentBy is the account that sent the fax, 0 for one received.
	SentBy int64 `json:"-"`
}

// PublishFax puts a fax event on the bus for whoever may read the fax
// over HTTP: the accounts that read its box themselves, and the accounts
// whose permissions reach the box (reach, the fax package's rule).
func PublishFax(bus *events.Bus, f Fax, readers []int64, reach func(Granter) bool) {
	publish(bus, &Message{Type: TypeFax, Fax: &f, Audience: Audience{Accounts: readers, Reach: reach}})
}

// TypeFaxPrintWaiting tells the desktop app of a computer that a fax waits for
// one of its printers. It carries the computer, and the app reports.
const TypeFaxPrintWaiting = "fax.print_waiting"

// PublishFaxPrintWaiting reaches only the account signed in on the computer.
func PublishFaxPrintWaiting(bus *events.Bus, accountID int64, computer string) {
	publish(bus, &Message{Type: TypeFaxPrintWaiting, FaxComputer: computer, Audience: Audience{Accounts: []int64{accountID}}})
}
