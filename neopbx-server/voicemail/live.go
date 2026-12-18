package voicemail

import (
	"context"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// SetBus sets the event bus the service publishes live voicemail events on.
func (s *Service) SetBus(bus *events.Bus) {
	s.mu.Lock()
	s.bus = bus
	s.mu.Unlock()
}

func (s *Service) liveBus() *events.Bus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bus
}

// boxExtensions returns the extension ids that may open b without a
// permission: its owner extension and any shared box members.
func boxExtensions(b Box) []string {
	var out []string
	if b.ExtensionID != nil && b.AccountID == 0 {
		out = append(out, idText(*b.ExtensionID))
	}
	for _, m := range b.Listeners {
		if m != "" && !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

// PublishMessageCreated publishes voicemail.message_created for a box
// with its current counts and audience.
func (s *Service) PublishMessageCreated(ctx context.Context, boxID, msgID int64) {
	s.publishMessage(ctx, live.TypeVoicemailMessageCreated, boxID, msgID)
}

// PublishMessageUpdated publishes voicemail.message_updated for a box
// with its current counts and audience.
func (s *Service) PublishMessageUpdated(ctx context.Context, boxID, msgID int64) {
	s.publishMessage(ctx, live.TypeVoicemailMessageUpdated, boxID, msgID)
}

// PublishMessageDeleted publishes voicemail.message_deleted for a box
// with its current counts and audience.
func (s *Service) PublishMessageDeleted(ctx context.Context, boxID, msgID int64) {
	bus := s.liveBus()
	if bus == nil {
		return
	}
	ctx, cancel := eventContext(ctx)
	defer cancel()
	b, err := GetBox(ctx, s.o.DB, boxID)
	if err != nil {
		return
	}
	live.PublishVoicemail(bus, live.TypeVoicemailMessageDeleted, live.Voicemail{
		BoxID:         idText(b.ID),
		DepartmentID:  idText(b.DepartmentID),
		MessageID:     idText(msgID),
		NewMessages:   b.NewMessages,
		TotalMessages: b.TotalMessages,
	}, boxExtensions(b), b.AccountID)
}

// PublishBoxUpdated publishes voicemail.box_updated for a box with its
// current counts and audience.
func (s *Service) PublishBoxUpdated(ctx context.Context, boxID int64) {
	bus := s.liveBus()
	if bus == nil {
		return
	}
	ctx, cancel := eventContext(ctx)
	defer cancel()
	b, err := GetBox(ctx, s.o.DB, boxID)
	if err != nil {
		return
	}
	live.PublishVoicemail(bus, live.TypeVoicemailBoxUpdated, live.Voicemail{
		BoxID:         idText(b.ID),
		DepartmentID:  idText(b.DepartmentID),
		NewMessages:   b.NewMessages,
		TotalMessages: b.TotalMessages,
	}, boxExtensions(b), b.AccountID)
}

// PublishBoxDeleted publishes voicemail.box_updated with Deleted set for
// a box that was just removed.
func (s *Service) PublishBoxDeleted(b Box) {
	bus := s.liveBus()
	if bus == nil {
		return
	}
	live.PublishVoicemail(bus, live.TypeVoicemailBoxUpdated, live.Voicemail{
		BoxID:        idText(b.ID),
		DepartmentID: idText(b.DepartmentID),
		Deleted:      true,
	}, boxExtensions(b), b.AccountID)
}

func (s *Service) publishMessage(ctx context.Context, typ string, boxID, msgID int64) {
	bus := s.liveBus()
	if bus == nil {
		return
	}
	ctx, cancel := eventContext(ctx)
	defer cancel()
	b, err := GetBox(ctx, s.o.DB, boxID)
	if err != nil {
		return
	}
	v := live.Voicemail{
		BoxID:         idText(b.ID),
		DepartmentID:  idText(b.DepartmentID),
		MessageID:     idText(msgID),
		NewMessages:   b.NewMessages,
		TotalMessages: b.TotalMessages,
	}
	if m, err := GetMessage(ctx, s.o.DB, msgID); err == nil {
		heard := m.Heard
		v.Heard = &heard
		v.TranscriptStatus = m.TranscriptStatus
	}
	live.PublishVoicemail(bus, typ, v, boxExtensions(b), b.AccountID)
}

func eventContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil || ctx.Err() != nil {
		return context.WithTimeout(context.Background(), 5*time.Second)
	}
	return context.WithTimeout(ctx, 5*time.Second)
}
