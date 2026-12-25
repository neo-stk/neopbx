package webhooks

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
)

// What people do (the presence group) goes to a webhook only while the person
// who set it up may see it (#2629): the one who made it, or who saved it last
// while they had the right (presence_by). A webhook from before that was kept
// and whom the event log does not name goes on until somebody saves it.

func presenceType(typ string) bool {
	t, ok := TypeOf(typ)
	return ok && t.Group == groupPresence
}

// presenceTypes are the types of the presence group among events.
func presenceTypes(events []string) []string {
	var out []string
	for _, typ := range events {
		if presenceType(typ) {
			out = append(out, typ)
		}
	}
	return out
}

// presenceBy is who a webhook's presence events go by after g saved it, given
// who it was before.
func presenceBy(g *access.Grants, in Input, before int64) int64 {
	types := presenceTypes(in.Events)
	// Nobody known before: it goes by whoever saves it, also one who may not
	// see these events, and they stop
	if g != nil && len(types) > 0 && (before == 0 || mayAll(g, types, in.DepartmentID)) {
		return g.AccountID
	}
	return before
}

// takes is Reaches with the right of the person the webhook's presence events
// go by.
func (s *Service) takes(ctx context.Context, w Webhook, typ string, department int64) (bool, error) {
	if !w.Reaches(typ, department) {
		return false, nil
	}
	if !presenceType(typ) || w.presenceBy == 0 {
		return true, nil
	}
	g, err := s.makers.grants(ctx, s, w.presenceBy)
	if errors.Is(err, access.ErrNoAccount) {
		return false, nil
	}
	return err == nil && MayRead(g, typ, w.departmentID), err
}

// makerTime is how long the rights of a webhook's maker are kept: a busy
// server has many presence events a second.
const makerTime = 5 * time.Second

// makers keeps the rights read last.
type makers struct {
	mu   sync.Mutex
	kept map[int64]makerGrants
}

type makerGrants struct {
	g    *access.Grants
	err  error
	read time.Time
}

// forget reads the rights again at the next event.
func (m *makers) forget() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.kept = nil
}

func (m *makers) grants(ctx context.Context, s *Service, account int64) (*access.Grants, error) {
	now := s.o.Now()
	m.mu.Lock()
	k, ok := m.kept[account]
	m.mu.Unlock()
	if ok && now.Sub(k.read) < makerTime && !now.Before(k.read) {
		return k.g, k.err
	}
	g, err := access.Load(ctx, s.o.DB, account)
	if err != nil && !errors.Is(err, access.ErrNoAccount) {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.kept == nil {
		m.kept = map[int64]makerGrants{}
	}
	m.kept[account] = makerGrants{g: g, err: err, read: now}
	return g, err
}

// WithPresence sets PresenceStopped on the webhooks.
func (s *Service) WithPresence(ctx context.Context, list ...*Webhook) error {
	for _, w := range list {
		for _, typ := range presenceTypes(w.Events) {
			ok, err := s.takes(ctx, *w, typ, w.departmentID)
			if err != nil {
				return err
			}
			w.PresenceStopped = w.PresenceStopped || !ok
		}
	}
	return nil
}
