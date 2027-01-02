package forwarding

import (
	"context"
	"strconv"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
)

// The features of the status dial codes, as the feature code table names
// them.
const (
	FeatureAvailable = "status.available"
	FeatureAway      = "status.away"
	FeatureDND       = "status.dnd"
	FeatureCustom1   = "status.custom_1"
	FeatureCustom2   = "status.custom_2"
	// FeatureDNDToggle switches do not disturb on, or back to available.
	FeatureDNDToggle = "status.dnd_toggle"
)

// featureStatus maps a feature to the status it sets.
var featureStatus = map[string]Status{
	FeatureAvailable: Available,
	FeatureAway:      Away,
	FeatureDND:       DND,
	FeatureCustom1:   Custom1,
	FeatureCustom2:   Custom2,
}

// SetStatusFunc changes the status of an extension for a dial code. It
// runs in the engine's loop, so it must not wait for the database: the
// server's version saves in the background.
type SetStatusFunc func(extensionID string, st Status, code string)

// RegisterFeatures adds the status dial codes to the engine's features.
// A device that dials one changes its extension's status, hears a short
// tone and is hung up.
func RegisterFeatures(f *engine.DialCodes, src Source, set SetStatusFunc) {
	for feature, st := range featureStatus {
		f.Handle(feature, false, func(c *engine.Call, fc engine.FeatureCall) engine.Application {
			return statusCode(c, fc, st, set)
		})
	}
	f.Handle(FeatureDNDToggle, false, func(c *engine.Call, fc engine.FeatureCall) engine.Application {
		st := DND
		if fc.From.ID != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			cur, err := src.State(ctx, fc.From.ID)
			cancel()
			if err == nil && cur.Current(c.Now()) == DND {
				st = Available
			}
		}
		return statusCode(c, fc, st, set)
	})
}

func statusCode(c *engine.Call, fc engine.FeatureCall, st Status, set SetStatusFunc) engine.Application {
	if fc.From.ID == "" {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseRejected)
		return nil
	}
	set(fc.From.ID, st, fc.Code.Code)
	return &ack{}
}

// ack answers, plays AckTone for a moment and hangs up.
type ack struct{}

func (a *ack) Name() string { return "feature_ack" }
func (a *ack) Enter(c *engine.Call) {
	if err := c.Answer(); err != nil {
		c.End(engine.OutcomeFeature, engine.EndedBySystem, asterisk.CauseNormal)
		return
	}
	_, _ = c.Play(c.Caller(), toneMedia(AckTone))
	c.After("done", 1500*time.Millisecond)
}
func (a *ack) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	if leg == c.Caller() && leg.Gone {
		c.End(engine.OutcomeFeature, engine.EndedByCaller, asterisk.CauseNormal)
	}
}
func (a *ack) Timer(c *engine.Call, name string) {
	if name == "done" {
		c.End(engine.OutcomeFeature, engine.EndedBySystem, asterisk.CauseNormal)
	}
}
func (a *ack) Leave(*engine.Call) {}

// toneMedia is the media URI of a tone of one frequency.
func toneMedia(hz float64) string { return "tone:" + strconv.Itoa(int(hz)) }
