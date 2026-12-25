package webhooks

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The refusals of the store; the routes map them to codes.
var (
	ErrNotFound  = errors.New("webhooks: no such webhook")
	ErrName      = errors.New("webhooks: the name must be 1 to 80 characters")
	ErrURL       = errors.New("webhooks: the address must be an http or https URL")
	ErrEvents    = errors.New("webhooks: pick at least one event type the catalogue has")
	ErrNetworks  = errors.New("webhooks: an allowed network does not read")
	ErrDept      = errors.New("webhooks: the department does not exist")
	ErrNoSealer  = errors.New("webhooks: secrets cannot be stored without a sealer")
	ErrNoDeliver = errors.New("webhooks: no such delivery")
	// ErrEventsNotAllowed is the answer when the grants given may not read
	// an event type in the department concerned (MayRead).
	ErrEventsNotAllowed = errors.New("webhooks: the events are not the reader's to see")
	// ErrScoresNotAllowed is the same for the mood scores of calls
	// (MayReadScores).
	ErrScoresNotAllowed = errors.New("webhooks: the mood scores are not the reader's to see")
)

// SecretPrefix starts every signing secret.
const SecretPrefix = "whsec_"

// Webhook is a webhook as the API answers it. The secret is never part
// of it.
type Webhook struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
	// Events are the event types it gets.
	Events []string `json:"events"`
	// DepartmentID is the department whose events it gets, "" for all.
	DepartmentID string `json:"department_id"`
	// AllowedNetworks are private networks it may reach.
	AllowedNetworks []string `json:"allowed_networks"`
	Enabled         bool     `json:"enabled"`
	// SendSentiment adds the mood score of a recorded call to call.record
	// (#2844).
	SendSentiment bool `json:"send_sentiment"`
	// PausedReason says why the server paused it ("failures", "gone"),
	// "" when it runs or a person switched it off.
	PausedReason  string      `json:"paused_reason"`
	Failures      int         `json:"failures"`
	FailingSince  *httpx.Time `json:"failing_since"`
	LastSuccessAt *httpx.Time `json:"last_success_at"`
	LastFailureAt *httpx.Time `json:"last_failure_at"`
	CreatedAt     httpx.Time  `json:"created_at"`
	UpdatedAt     httpx.Time  `json:"updated_at"`

	// PresenceStopped: no event about what people do is sent, because the
	// person who set the webhook up may no longer see it (WithPresence).
	PresenceStopped bool `json:"presence_stopped"`

	departmentID int64
	presenceBy   int64
	sealed       string
	networks     []netip.Prefix
}

func (w Webhook) id() int64 {
	n, _ := strconv.ParseInt(w.ID, 10, 64)
	return n
}

// Department is the webhook's department, 0 for all.
func (w Webhook) Department() int64 { return w.departmentID }

// Wants reports whether the webhook subscribed to a type.
func (w Webhook) Wants(typ string) bool { return slices.Contains(w.Events, typ) }

// MayRead is the one check of who may see and send a webhook's events
// (decisions P130, P151 and P151b): whether someone with these grants may
// read the data of an event of this type that came from this department,
// 0 for an event of the whole server. For the events a webhook carries,
// the department is the webhook's, and 0, a webhook of every department,
// needs the permission in all of them. Setting a webhook up, changing
// where it delivers, moving it, switching it on, a new secret, the
// delivery log and redelivery all go by it. Sending goes by Reaches, which
// takes only what MayRead allowed whoever set the webhook up.
func MayRead(g *access.Grants, typ string, department int64) bool {
	p := ViewPermission(typ)
	if p == "" {
		return true
	}
	if department == 0 {
		return g.Scope(p).All
	}
	return g.HasIn(p, department)
}

// MayReadScores is MayRead for the mood scores of calls (#2844): they are
// made of a recording's transcript, so they go by the permission that opens
// those, in the department of the recording, 0 for every department.
func MayReadScores(g *access.Grants, department int64) bool {
	if department == 0 {
		return g.Scope(permScores).All
	}
	return g.HasIn(permScores, department)
}

const permScores = "recording.view"

// mayAll reports whether g may read every one of the types from the
// department.
func mayAll(g *access.Grants, types []string, department int64) bool {
	for _, typ := range types {
		if !MayRead(g, typ, department) {
			return false
		}
	}
	return true
}

// forReader leaves out what a delivery sent and got back when g may not
// read the data of its event, by its type and the department it came
// from: the reader sees that it happened, when, and how it ended.
func forReader(g *access.Grants, d Delivery) Delivery {
	if MayRead(g, d.EventType, d.eventDepartment) && (d.scoreDepartment == 0 || MayReadScores(g, d.scoreDepartment)) {
		return d
	}
	d.Request.Body = ""
	if d.Response != nil {
		answer := *d.Response
		answer.Body = ""
		d.Response = &answer
	}
	d.BodyHidden = true
	return d
}

// Reaches reports whether the webhook takes an event of this type from
// this department (0: an event of the whole server) now: it carries the
// type, and it is the webhook of every department or of that one. The
// fan-out and every attempt of a delivery go by it, so a delivery queued
// before a change is never sent past it.
func (w Webhook) Reaches(typ string, department int64) bool {
	return w.Wants(typ) && (w.departmentID == 0 || department == w.departmentID)
}

// Input is what a person sets on a webhook.
type Input struct {
	Name            string
	URL             string
	Events          []string
	DepartmentID    int64
	AllowedNetworks []string
	Enabled         bool
	SendSentiment   bool
}

// check cleans and checks an input.
func (in *Input) check(ctx context.Context, q store.Querier) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 80 {
		return ErrName
	}
	u, err := ssrfguard.CheckURL(in.URL, true)
	if err != nil || len(in.URL) > 2000 {
		return ErrURL
	}
	in.URL = u.String()
	seen := map[string]bool{}
	clean := []string{}
	for _, e := range in.Events {
		if !Subscribable(e) {
			return ErrEvents
		}
		if !seen[e] {
			seen[e] = true
			clean = append(clean, e)
		}
	}
	if len(clean) == 0 {
		return ErrEvents
	}
	in.Events = clean
	nets, err := ssrfguard.ParseNetworks(in.AllowedNetworks)
	if err != nil || len(in.AllowedNetworks) > 20 {
		return ErrNetworks
	}
	in.AllowedNetworks = ssrfguard.FormatNetworks(nets)
	if in.DepartmentID != 0 {
		_, found, err := access.GetDepartment(ctx, q, in.DepartmentID)
		if err != nil {
			return err
		}
		if !found {
			return ErrDept
		}
	}
	return nil
}

// NewSecret makes a signing secret: the prefix and 32 random bytes.
func NewSecret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return SecretPrefix + base64.RawURLEncoding.EncodeToString(b)
}

const webhookColumns = `id, name, url, events, department_id, allowed_networks, enabled, secret_sealed, failures, failing_since,
	last_success_at, last_failure_at, disabled_reason, created_at, updated_at, send_sentiment, presence_by`

func scanWebhook(sc interface{ Scan(...any) error }) (Webhook, error) {
	var w Webhook
	var id int64
	var dept, by sql.NullInt64
	var events, nets string
	var enabled, sentiment int
	var failing, success, failure httpx.Time
	if err := sc.Scan(&id, &w.Name, &w.URL, &events, &dept, &nets, &enabled, &w.sealed, &w.Failures, &failing,
		&success, &failure, &w.PausedReason, &w.CreatedAt, &w.UpdatedAt, &sentiment, &by); err != nil {
		return w, err
	}
	w.ID = strconv.FormatInt(id, 10)
	w.Enabled, w.SendSentiment, w.presenceBy = enabled != 0, sentiment != 0, by.Int64
	if dept.Valid {
		w.departmentID = dept.Int64
		w.DepartmentID = strconv.FormatInt(dept.Int64, 10)
	}
	w.Events, w.AllowedNetworks = []string{}, []string{}
	_ = json.Unmarshal([]byte(events), &w.Events)
	_ = json.Unmarshal([]byte(nets), &w.AllowedNetworks)
	w.networks, _ = ssrfguard.ParseNetworks(w.AllowedNetworks)
	w.FailingSince, w.LastSuccessAt, w.LastFailureAt = timePtr(failing), timePtr(success), timePtr(failure)
	return w, nil
}

func timePtr(t httpx.Time) *httpx.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// ParseID reads an id of the API; ok is false for one that does not read.
func ParseID(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n > 0
}

// List lists the webhooks by name.
func List(ctx context.Context, q store.Querier, limit, offset int) ([]Webhook, int, error) {
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM webhooks`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT `+webhookColumns+` FROM webhooks ORDER BY lower(name), id LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Webhook{}
	for rows.Next() {
		w, err := scanWebhook(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, w)
	}
	return out, total, rows.Err()
}

// Get reads one webhook.
func Get(ctx context.Context, q store.Querier, id int64) (Webhook, error) {
	w, err := scanWebhook(q.QueryRow(ctx, `SELECT `+webhookColumns+` FROM webhooks WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return w, ErrNotFound
	}
	return w, err
}

func enabledRows(ctx context.Context, q store.Querier) ([]Webhook, error) {
	rows, err := q.Query(ctx, `SELECT `+webhookColumns+` FROM webhooks WHERE enabled = 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Webhook
	for rows.Next() {
		w, err := scanWebhook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// Delivery is one event for one webhook, with the last attempt's request
// and answer.
type Delivery struct {
	ID        string `json:"id"`
	WebhookID string `json:"webhook_id"`
	EventID   string `json:"event_id"`
	EventType string `json:"event_type"`
	// Status is pending, succeeded, failed or cancelled.
	Status        string            `json:"status"`
	Test          bool              `json:"test"`
	Attempts      int               `json:"attempts"`
	NextAttemptAt *httpx.Time       `json:"next_attempt_at"`
	Request       DeliveryRequest   `json:"request"`
	Response      *DeliveryResponse `json:"response"`
	Error         string            `json:"error"`
	DurationMS    int64             `json:"duration_ms"`
	CreatedAt     httpx.Time        `json:"created_at"`
	UpdatedAt     httpx.Time        `json:"updated_at"`
	// BodyHidden is set when the request's and the answer's bodies are
	// left out, because the reader may not see the event's data (P130).
	BodyHidden bool `json:"body_hidden"`

	eventDepartment int64
	// scoreDepartment is the department of the recording whose mood score
	// the last attempt sent, 0 for none.
	scoreDepartment int64
}

// EventDepartment is the department the delivery's event came from, 0 for
// an event of the whole server. Who may see or redeliver it goes by this,
// not by the webhook's department now (P151b).
func (d Delivery) EventDepartment() int64 { return d.eventDepartment }

// DeliveryRequest is what the last attempt sent.
type DeliveryRequest struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

// DeliveryResponse is what the receiver answered to the last attempt, nil
// when it did not answer.
type DeliveryResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	// Body is the start of the answer, at most ExcerptBytes.
	Body string `json:"body"`
}

// The states of a delivery.
const (
	StatusPending   = "pending"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

const deliveryColumns = `d.id, d.webhook_id, d.event_id, d.event_type, d.status, d.test, d.attempts, d.next_attempt_at,
	d.request_headers, d.request_body, d.response_status, d.response_headers, d.response_body, d.error, d.duration_ms,
	d.created_at, d.updated_at, w.url, COALESCE(e.department_id, ''),
	d.sentiment_department_id`

// deliveryFrom joins a delivery with its webhook and its event.
const deliveryFrom = ` FROM webhook_deliveries d JOIN webhooks w ON w.id = d.webhook_id
	LEFT JOIN webhook_events e ON e.id = d.event_id`

func scanDelivery(sc interface{ Scan(...any) error }) (Delivery, error) {
	var d Delivery
	var id, webhook, event int64
	var test, status int
	var next httpx.Time
	var reqHeaders, respHeaders, respBody, eventDepartment string
	if err := sc.Scan(&id, &webhook, &event, &d.EventType, &d.Status, &test, &d.Attempts, &next, &reqHeaders, &d.Request.Body,
		&status, &respHeaders, &respBody, &d.Error, &d.DurationMS, &d.CreatedAt, &d.UpdatedAt, &d.Request.URL, &eventDepartment, &d.scoreDepartment); err != nil {
		return d, err
	}
	d.eventDepartment, _ = ParseID(eventDepartment)
	d.ID, d.WebhookID, d.EventID = strconv.FormatInt(id, 10), strconv.FormatInt(webhook, 10), strconv.FormatInt(event, 10)
	d.Test = test != 0
	if d.Status == StatusPending {
		d.NextAttemptAt = &next
	}
	d.Request.Headers = map[string]string{}
	_ = json.Unmarshal([]byte(reqHeaders), &d.Request.Headers)
	if status != 0 {
		d.Response = &DeliveryResponse{Status: status, Headers: map[string]string{}, Body: respBody}
		_ = json.Unmarshal([]byte(respHeaders), &d.Response.Headers)
	}
	return d, nil
}

// Deliveries lists a webhook's deliveries, newest first, as the reader
// with grants g may see them: the bodies of an event g may not read are
// left out (MayRead). status narrows them to one state when set.
func Deliveries(ctx context.Context, q store.Querier, g *access.Grants, webhookID int64, status string, limit, offset int) ([]Delivery, int, error) {
	cond, args := `d.webhook_id = ?`, []any{webhookID}
	if status != "" {
		cond += ` AND d.status = ?`
		args = append(args, status)
	}
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM webhook_deliveries d WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT `+deliveryColumns+deliveryFrom+`
		WHERE `+cond+` ORDER BY d.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Delivery{}
	for rows.Next() {
		d, err := scanDelivery(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, forReader(g, d))
	}
	return out, total, rows.Err()
}

// GetDelivery reads one delivery of a webhook as the reader with grants g
// may see it (Deliveries).
func GetDelivery(ctx context.Context, q store.Querier, g *access.Grants, webhookID, id int64) (Delivery, error) {
	d, err := getDelivery(ctx, q, webhookID, id)
	return forReader(g, d), err
}

// getDelivery reads one delivery whole, for the package's own checks.
func getDelivery(ctx context.Context, q store.Querier, webhookID, id int64) (Delivery, error) {
	d, err := scanDelivery(q.QueryRow(ctx, `SELECT `+deliveryColumns+deliveryFrom+`
		WHERE d.id = ? AND d.webhook_id = ?`, id, webhookID))
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNoDeliver
	}
	return d, err
}
