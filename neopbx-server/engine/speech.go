package engine

import (
	"context"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Say is one prompt of the catalogue (package prompts) with its values,
// for the applications of the engine that speak: parking, conference
// rooms and hot desking. The engine cannot use package prompts itself
// (prompts builds on the engine), so the server hands it a Speaker.
type Say struct {
	Key string
	// Numbers, Digits and Media are the prompt's placeholders by name:
	// a whole number, a string said digit by digit, and a recording by its
	// Asterisk media reference.
	Numbers map[string]int64
	Digits  map[string]string
	// Phones are phone numbers, said digit by digit.
	Phones map[string]string
	Media  map[string]string
}

// Speaker turns prompts into the media of one playback for a call. The
// server's speaker picks the language and the prompt set of the call.
type Speaker func(c *Call, items ...Say) ([]string, error)

// speak plays prompts to a leg of the call, or to the call's bridge when
// leg is nil, and returns the playback's id. Without a speaker, or when a
// prompt does not resolve, it plays nothing and returns "" and no error:
// the application then goes on as if the playback had finished.
func (c *Call) speak(s Speaker, leg *Leg, items ...Say) asterisk.PlaybackID {
	if s == nil {
		return ""
	}
	media, err := s(c, items...)
	if err != nil || len(media) == 0 {
		if err != nil {
			c.Logger().Warn("a prompt did not resolve", "err", err)
		}
		return ""
	}
	id, err := c.Play(leg, media...)
	if err != nil {
		return ""
	}
	return id
}

// playToBridge plays media into a bridge that belongs to no call (a
// conference room). Nothing of it reaches an application.
func (e *Engine) playToBridge(bridge asterisk.BridgeID, media []string) {
	if len(media) == 0 || bridge == "" {
		return
	}
	e.seq++
	id := asterisk.PlaybackID(fmt.Sprintf("%s-p%d", bridge, e.seq))
	ctx, cancel := e.command()
	defer cancel()
	if err := e.port.Play(ctx, asterisk.PlayRequest{ID: id, Bridge: bridge, Media: media}); err != nil {
		e.log.Warn("could not play into a bridge", "bridge", bridge, "err", err)
	}
}

// setDeviceState sets a device state of the server's own (BLF), logging a
// failure.
func (e *Engine) setDeviceState(name string, state asterisk.DeviceState) {
	ctx, cancel := context.WithTimeout(e.runCtx, e.cfg.CommandTimeout)
	defer cancel()
	if err := e.port.SetDeviceState(ctx, name, state); err != nil {
		e.log.Warn("could not set a device state", "name", name, "state", state, "err", err)
	}
}
