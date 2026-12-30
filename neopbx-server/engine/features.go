package engine

import (
	"context"
	"time"
)

// Features are the server's settings for hold and transfer.
type Features struct {
	// MusicClass is the music on hold class a held party or a party that
	// waits for a transfer target hears. "" means "default".
	MusicClass string
	// TransferRingTimeout is how long the target of a blind transfer
	// rings before the transfer counts as not answered. Zero means the
	// target's own ring time.
	TransferRingTimeout time.Duration
	// TransferRingBack rings the transferrer again when the target of a
	// blind transfer does not answer, is busy or cannot be reached, so
	// the call is not lost.
	TransferRingBack bool
	// TransferCode are the keys that begin an attended transfer during a call
	// (consult.go), "" for none.
	TransferCode string
}

// DefaultFeatures are the features of a server that has not set any.
func DefaultFeatures() Features {
	return Features{MusicClass: "default", TransferRingTimeout: 20 * time.Second, TransferRingBack: true}
}

// FeatureSource gives the engine the current features. The engine asks it
// from its loop, so it must answer from memory.
type FeatureSource interface {
	Features(ctx context.Context) (Features, error)
}

// StaticFeatures is a FeatureSource that always answers the same.
type StaticFeatures struct{ F Features }

// Features returns f.
func (s StaticFeatures) Features(context.Context) (Features, error) { return s.F, nil }

// features returns the current features, the defaults when there is no
// source or it fails.
func (e *Engine) features() Features {
	if e.cfg.Features == nil {
		return DefaultFeatures()
	}
	ctx, cancel := e.command()
	defer cancel()
	f, err := e.cfg.Features.Features(ctx)
	if err != nil {
		e.log.Warn("could not read the call features", "err", err)
		return DefaultFeatures()
	}
	if f.MusicClass == "" {
		f.MusicClass = "default"
	}
	return f
}
