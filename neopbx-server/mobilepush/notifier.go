package mobilepush

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/relay/protocol"
)

type notification struct {
	call     *engine.CallSnapshot
	event    engine.LiveEventType
	kind     protocol.Kind
	id       string
	accounts []int64
	box      int64
	at       time.Time
}

type waitingCall struct {
	handle string
	at     time.Time
	state  string
}

type delivery struct {
	token  token
	kind   protocol.Kind
	handle string
	queued time.Time
}

type Status struct {
	Sent          uint64      `json:"sent"`
	Expired       uint64      `json:"expired"`
	Failed        uint64      `json:"failed"`
	Dropped       uint64      `json:"dropped"`
	LastFailureAt *httpx.Time `json:"last_failure_at"`
}

func (s *Service) Status() Status {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	return s.status
}

func (s *Service) count(result protocol.Result) {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	switch result {
	case protocol.Sent:
		s.status.Sent++
	case protocol.Gone:
		s.status.Expired++
	default:
		s.status.Failed++
		at := httpx.TimeOf(s.now())
		s.status.LastFailureAt = &at
	}
}

func (s *Service) drop() {
	s.statusMu.Lock()
	s.status.Dropped++
	at := httpx.TimeOf(s.now())
	s.status.LastFailureAt = &at
	s.statusMu.Unlock()
}

func (s *Service) enqueue(n notification) {
	select {
	case s.events <- n:
	default:
		s.drop()
	}
}

func (s *Service) Publish(e engine.LiveEvent) {
	switch e.Type {
	case engine.LiveCallRinging, engine.LiveCallChanged:
		if e.Call == nil || len(e.Call.WakeDevices) == 0 && e.Type == engine.LiveCallRinging {
			return
		}
	case engine.LiveCallAnswered, engine.LiveCallEnded:
		if e.Call == nil {
			return
		}
	default:
		return
	}
	s.enqueue(notification{call: e.Call, event: e.Type, at: e.At})
}

func (s *Service) Message(accounts []int64, conversationID string, at time.Time) {
	if len(accounts) > 0 {
		s.enqueue(notification{kind: protocol.Message, id: conversationID, accounts: append([]int64(nil), accounts...), at: at})
	}
}

func (s *Service) Voicemail(boxID, messageID int64, at time.Time) {
	s.enqueue(notification{kind: protocol.Voicemail, box: boxID, id: strconv.FormatInt(messageID, 10), at: at})
}

// Fax wakes the accounts' phones for a fax: one that arrived in a box they
// read, or one they sent that went out or failed. The wake carries no
// sender; the app reads the fax from its own server.
func (s *Service) Fax(accounts []int64, faxID int64, at time.Time) {
	if len(accounts) > 0 {
		s.enqueue(notification{kind: protocol.Fax, id: strconv.FormatInt(faxID, 10), accounts: append([]int64(nil), accounts...), at: at})
	}
}

// Knock wakes the account's phones when who waits to be let into one of
// their meetings changed. The wake names the meeting only; the app reads
// who waits, and takes its notice back when nobody does.
func (s *Service) Knock(account int64, meetingID string, at time.Time) {
	s.enqueue(notification{kind: protocol.Knock, id: meetingID, accounts: []int64{account}, at: at})
}

// Run processes events in order. Sustained provider latency cannot hold the
// event worker or the engine. A device's provider requests stay in order.
func (s *Service) Run(ctx context.Context) {
	var work sync.WaitGroup
	for _, queue := range s.deliveries {
		work.Go(func() {
			for {
				select {
				case <-ctx.Done():
					return
				case d := <-queue:
					s.send(ctx, d)
				}
			}
		})
	}
	defer work.Wait()
	if err := s.Refresh(ctx); err != nil {
		s.failed("refresh devices", err)
	}
	var loggedDrops uint64
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.refresh:
			if err := s.Refresh(ctx); err != nil {
				s.failed("refresh devices", err)
			}
		case <-ticker.C:
			if drops := s.Status().Dropped; drops > loggedDrops {
				logging.Logf("push", "%d mobile wake events or deliveries dropped", drops-loggedDrops)
				loggedDrops = drops
			}
			if err := s.Refresh(ctx); err != nil {
				s.failed("refresh devices", err)
			}
			for id, devices := range s.active {
				for _, item := range devices {
					if s.now().Sub(item.at) > time.Hour {
						delete(s.active, id)
					}
					break
				}
			}
		case n := <-s.events:
			if err := s.handle(ctx, n); err != nil {
				s.failed("prepare mobile wake", err)
			}
		}
	}
}

func (s *Service) failed(operation string, err error) {
	s.count(protocol.Unavailable)
	logging.Logf("push", "%s: %v", operation, err)
}

func (s *Service) handle(ctx context.Context, n notification) error {
	if n.at.IsZero() {
		n.at = s.now()
	}
	if n.call != nil {
		switch n.event {
		case engine.LiveCallRinging, engine.LiveCallChanged:
			return s.ringing(ctx, n.call, n.at)
		case engine.LiveCallAnswered:
			if n.call.FaxDiverted {
				// Answered by the fax: whether it was missed is known at
				// its end (MissedAsFax).
				return nil
			}
			return s.ended(ctx, n.call, false)
		case engine.LiveCallEnded:
			// A call taken as a fax that brought a page was answered
			// elsewhere; one that brought none was missed.
			return s.ended(ctx, n.call, !n.call.FaxDiverted || n.call.MissedAsFax)
		}
	}
	return s.alert(ctx, n)
}

func (s *Service) ringing(ctx context.Context, c *engine.CallSnapshot, at time.Time) error {
	if c.Monitor != nil {
		return nil
	}
	active := s.active[c.ID]
	if len(c.WakeDevices) == 0 && len(active) == 0 {
		return nil
	}
	var stopped []any
	for device, item := range active {
		devID := strconv.FormatInt(device, 10)
		if item.state == "ringing" && !slices.Contains(c.WakeDevices, devID) {
			if err := s.setItemState(ctx, item.handle, "closed"); err != nil {
				return err
			}
			if slices.Contains(c.DeclinedWake, devID) {
				item.state = "declined"
			} else {
				item.state = "closed"
			}
			active[device] = item
			stopped = append(stopped, device)
		}
	}
	if err := s.stopRinging(ctx, active, stopped); err != nil {
		return err
	}
	if s.now().Sub(at) > 15*time.Second {
		return nil
	}
	st, err := read(ctx, s.db)
	if err != nil || st.Mode == Off || st.ServerID == "" {
		return err
	}
	var ids []any
	for _, id := range c.WakeDevices {
		if number, err := strconv.ParseInt(id, 10, 64); err == nil && active[number].handle == "" && s.Wakeable(id) {
			ids = append(ids, number)
		}
	}
	tokens, err := s.tokens(ctx, "p.device_id", ids, protocol.IncomingCall)
	if err != nil {
		return err
	}
	for _, t := range tokens {
		if active[t.device].handle != "" {
			continue
		}
		if active == nil {
			active = make(map[int64]waitingCall)
			s.active[c.ID] = active
		}
		handle := protocol.Handle()
		if added, err := s.addItem(ctx, t, handle, protocol.IncomingCall, c.ID, "ringing", c.WakeCaller.Name, c.WakeCaller.Number, at); err != nil {
			return err
		} else if !added {
			continue
		}
		if slices.Contains(c.CallsBackDevices, strconv.FormatInt(t.device, 10)) {
			s.noteCallBack(t, handle, c.ID)
		}
		active[t.device] = waitingCall{handle: handle, at: at, state: "ringing"}
		s.deliver(t, protocol.IncomingCall, handle)
	}
	return nil
}

func (s *Service) ended(ctx context.Context, c *engine.CallSnapshot, completed bool) error {
	active := s.active[c.ID]
	delete(s.active, c.ID)
	var ids []any
	for dev, item := range active {
		devID := strconv.FormatInt(dev, 10)
		declined := item.state == "declined" || slices.Contains(c.DeclinedWake, devID)
		state := "closed"
		if completed && !declined {
			state = "missed"
		}
		if err := s.setItemState(ctx, item.handle, state); err != nil {
			return err
		}
		answeredHere := (c.AnsweredBy != nil && c.AnsweredBy.DeviceID == devID) ||
			slices.ContainsFunc(c.Parties, func(p engine.Party) bool { return p.DeviceID == devID })
		if kept, ok := s.keptItem(item.handle); ok && !answeredHere && c.AnsweredBy != nil {
			answeredHere = s.onKeptPhone(ctx, kept.reg, c.AnsweredBy.DeviceID)
		}
		if item.state == "ringing" && !answeredHere {
			ids = append(ids, dev)
		}
	}
	return s.stopRinging(ctx, active, ids)
}

func (s *Service) stopRinging(ctx context.Context, active map[int64]waitingCall, ids []any) error {
	tokens, err := s.tokens(ctx, "p.device_id", ids, protocol.EndedElsewhere)
	if err != nil {
		return err
	}
	for _, t := range tokens {
		s.deliver(t, protocol.EndedElsewhere, active[t.device].handle)
	}
	return nil
}

// VoicemailAccounts are the accounts a new message in the box is for: the
// person of a personal box and the people of the extensions a shared box
// has as members in its company (access.ExtensionInCompanySQL). Phones
// and browsers are told the same people.
func VoicemailAccounts(ctx context.Context, db *store.DB, box int64) ([]int64, error) {
	return voicemailAccounts(ctx, db, box)
}

func voicemailAccounts(ctx context.Context, db *store.DB, box int64) ([]int64, error) {
	rows, err := db.Query(ctx, `SELECT account_id FROM voicemail_boxes WHERE id = ? AND account_id IS NOT NULL
		UNION SELECT e.account_id FROM extensions e JOIN voicemail_box_members m ON m.extension_id = e.id JOIN voicemail_boxes b ON b.id = m.box_id
		WHERE m.box_id = ? AND e.account_id IS NOT NULL AND `+access.ExtensionInCompanySQL("e.id", "b.department_id"), box, box)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var accounts []int64
	for rows.Next() {
		var account int64
		if err := rows.Scan(&account); err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	return accounts, rows.Err()
}

func (s *Service) alert(ctx context.Context, n notification) error {
	st, err := read(ctx, s.db)
	if err != nil || st.Mode == Off || st.ServerID == "" {
		return err
	}
	if n.kind == protocol.Voicemail {
		n.accounts, err = voicemailAccounts(ctx, s.db, n.box)
		if err != nil {
			return err
		}
	}
	ids := make([]any, 0, len(n.accounts))
	for _, account := range n.accounts {
		ids = append(ids, account)
	}
	tokens, err := s.tokens(ctx, "e.account_id", ids, n.kind)
	if err != nil {
		return err
	}
	for _, t := range tokens {
		handle := protocol.Handle()
		if added, err := s.addItem(ctx, t, handle, n.kind, n.id, "new", "", "", n.at); err != nil {
			return err
		} else if !added {
			continue
		}
		s.deliver(t, n.kind, handle)
	}
	// Phones registered for the account's notices without a calling device
	installs, err := s.installTokens(ctx, ids, n.kind)
	if err != nil {
		return err
	}
	for _, t := range installs {
		handle := protocol.Handle()
		if err := s.addInstallItem(ctx, t, handle, n.kind, n.id, n.at); err != nil {
			return err
		}
		s.deliver(t, n.kind, handle)
	}
	return nil
}

func (s *Service) addItem(ctx context.Context, t token, handle string, kind protocol.Kind, item, state, name, number string, at time.Time) (bool, error) {
	if t.kept != nil {
		s.addKeptItem(t, handle, kind, item, state, name, number, at)
		return true, nil
	}
	var query string
	var owner any
	if t.appSession.Valid {
		query = `INSERT INTO mobile_push_pending (handle,device_id,session_id,app_session_id,kind,item_id,state,boot_id,from_name,from_number,created_at)
  SELECT ?,p.device_id,p.session_id,p.app_session_id,?,?,?,?,?,?,? FROM mobile_push_devices p
  WHERE p.device_id = ? AND p.app_session_id = ?`
		owner = t.appSession.String
	} else {
		query = `INSERT INTO mobile_push_pending (handle,device_id,session_id,app_session_id,kind,item_id,state,boot_id,from_name,from_number,created_at)
  SELECT ?,p.device_id,p.session_id,p.app_session_id,?,?,?,?,?,?,? FROM mobile_push_devices p
  WHERE p.device_id = ? AND p.session_id = ?`
		owner = t.session.Int64
	}
	result, err := s.db.Exec(ctx, query, handle, kind, item, state, s.bootID, name, number, store.TimeValue(at), t.device, owner)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

func (s *Service) deliver(t token, kind protocol.Kind, handle string) {
	select {
	case s.deliveries[(t.device+t.install)%int64(len(s.deliveries))] <- delivery{token: t, kind: kind, handle: handle, queued: s.now()}:
	default:
		s.drop()
	}
}

func (s *Service) send(ctx context.Context, d delivery) {
	if s.now().Sub(d.queued) > 15*time.Second {
		s.drop()
		return
	}
	s.sendOnce(ctx, d, "ringing")
}

// sendOnce sends one wake to the relay and answers the relay's result
// (Unavailable when it was not sent). A call wake goes out only while its
// pending item is in callState.
func (s *Service) sendOnce(ctx context.Context, d delivery, callState string) protocol.Result {
	st, err := read(ctx, s.db)
	if err != nil {
		s.failed("load mobile push settings", err)
		return protocol.Unavailable
	}
	if st.Mode == Off || st.ServerID == "" {
		return protocol.Off
	}
	var valid int
	now := store.TimeValue(s.now())
	if d.token.kept != nil {
		i, ok := s.keptItem(d.handle)
		if !ok || d.kind == protocol.IncomingCall && i.State != callState {
			return protocol.Invalid
		}
		if ok, err := s.keptSignIn(ctx, d.token.kept); err != nil {
			s.failed("check mobile push sign-in", err)
			return protocol.Unavailable
		} else if !ok {
			return protocol.Invalid
		}
		valid = 1
	} else if d.token.install != 0 {
		ok, err := s.installTokenValid(ctx, d)
		if err != nil {
			s.failed("check mobile push token", err)
			return protocol.Unavailable
		}
		if !ok {
			return protocol.Invalid
		}
		valid = 1
	} else {
		err = s.db.QueryRow(ctx, `SELECT COUNT(*)`+deviceJoins+`JOIN mobile_push_tokens t ON t.device_id = p.device_id
		JOIN mobile_push_pending i ON i.device_id = p.device_id AND ((p.session_id IS NOT NULL AND i.session_id = p.session_id) OR (p.app_session_id IS NOT NULL AND i.app_session_id = p.app_session_id))
        WHERE `+deviceActive+` AND i.handle = ? AND (? <> 'incoming_call' OR i.state = ?) AND t.device_id = ? AND t.platform = ? AND t.sealed_token = ?`,
			now, now, d.handle, d.kind, callState, d.token.device, d.token.platform, d.token.sealed).Scan(&valid)
		if err != nil {
			s.failed("check mobile push token", err)
			return protocol.Unavailable
		}
	}
	if valid == 0 {
		return protocol.Invalid
	}
	key, err := s.sealer.Open(st.SealedKey)
	if err != nil {
		s.failed("open mobile push relay credential", err)
		return protocol.Unavailable
	}
	value, err := s.sealer.Open(d.token.sealed)
	if err != nil {
		s.failed("open mobile push token", err)
		return protocol.Unavailable
	}
	w := protocol.Wake{Token: value, Platform: d.token.platform, Kind: d.kind, Handle: d.handle}
	result, err := s.client(st.url()).Send(ctx, protocol.Credential{ServerID: st.ServerID, Key: key}, w, s.now())
	s.count(result)
	s.noteWake(d.token, result)
	if err != nil {
		logging.Logf("push", "mobile wake %s %s: %s (%s)", d.kind, d.token.platform, result, d.token.hash[:12])
	}
	if result == protocol.Gone {
		if err := s.discardToken(ctx, d.token); err != nil {
			s.failed("discard mobile push token", err)
		}
	}
	return result
}

// noteWake keeps whether the relay sent the last wake to a token.
func (s *Service) noteWake(t token, result protocol.Result) {
	if t.hash == "" {
		return
	}
	key := string(t.platform) + "|" + t.hash
	switch result {
	case protocol.Sent:
		s.wakeFailures.Delete(key)
	case protocol.Invalid:
		// The relay refused the request itself, not the way to the phone.
	default:
		s.wakeFailures.Store(key, struct{}{})
	}
}

// WakesFailing reports whether the last wake to the token of in did not go
// out (the relay has no keys for its platform, the provider refused or
// dropped the token): an app then stays registered over SIP instead of
// waiting for wakes that do not come (#903).
func (s *Service) WakesFailing(in Registration) bool {
	if s == nil {
		return false
	}
	value := in.Token
	if in.Platform != protocol.Android {
		value = strings.ToLower(value)
	}
	_, failing := s.wakeFailures.Load(string(in.Platform) + "|" + digest(value))
	return failing
}

func Retention() time.Duration { return retention }

var _ engine.Sink = (*Service)(nil)
