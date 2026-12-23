package engine

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Resolver turns a destination of one kind into the application a call
// enters. The engine calls it from its loop.
type Resolver interface {
	Resolve(c *Call, ref Ref) (Application, error)
}

// ResolverFunc is a Resolver as a function.
type ResolverFunc func(c *Call, ref Ref) (Application, error)

// Resolve calls f.
func (f ResolverFunc) Resolve(c *Call, ref Ref) (Application, error) { return f(c, ref) }

// ErrNoResolver is returned for a destination kind nobody registered.
var ErrNoResolver = errors.New("engine: no resolver for this kind of destination")

// Destinations is the registry of destination kinds: one Resolver per
// kind. A feature that adds a kind (ring group, queue, IVR menu,
// voicemail, external number) registers its resolver here, and every
// place that points at a destination (DIDs, inbound rules, forwarding)
// reaches it the same way.
type Destinations struct {
	mu sync.RWMutex
	m  map[DestinationKind]Resolver
	// waiting are the kinds whose configuration is not loaded yet (Wait).
	waiting map[DestinationKind]bool
}

// Wait marks a kind whose configuration comes later, such as the queues
// read from the database after the engine connected. A fresh engine keeps
// the calls it takes over into that kind until Ready, and none of their
// channels counts as an orphan meanwhile (#2016).
func (d *Destinations) Wait(kind DestinationKind) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.waiting == nil {
		d.waiting = map[DestinationKind]bool{}
	}
	d.waiting[kind] = true
}

// Ready says that a kind's configuration is loaded: the calls the engine
// kept for it are taken over after the current step of the engine's loop.
func (d *Destinations) Ready(kind DestinationKind) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.waiting, kind)
}

// waits reports whether a kind's configuration is still to come.
func (d *Destinations) waits(kind DestinationKind) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.waiting[kind]
}

// NewDestinations returns a registry with the kinds phase 1 knows: an
// extension rings all of its devices for its ring time, or ringTimeout
// when it has none.
func NewDestinations(ringTimeout time.Duration) *Destinations {
	d := &Destinations{m: map[DestinationKind]Resolver{}}
	d.Register(DestinationExtension, ResolverFunc(func(c *Call, ref Ref) (Application, error) {
		ctx, cancel := c.e.command()
		defer cancel()
		u, err := c.Directory().Extension(ctx, ref.ID)
		if err != nil {
			return nil, err
		}
		t := u.RingTimeout
		if t <= 0 {
			t = ringTimeout
		}
		return NewRingExtension(u, t), nil
	}))
	return d
}

// Register sets the resolver of a kind, replacing one there was.
func (d *Destinations) Register(kind DestinationKind, r Resolver) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.m[kind] = r
}

// Kinds lists the registered kinds.
func (d *Destinations) Kinds() []DestinationKind {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]DestinationKind, 0, len(d.m))
	for k := range d.m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Application resolves a reference to the application a call enters.
// Every path that sends a call on goes through it, so it holds the reach
// rule of multi-company mode (Call.MayReach): a destination of another
// company is ErrUnreachable.
func (d *Destinations) Application(c *Call, ref Ref) (Application, error) {
	d.mu.RLock()
	r, ok := d.m[ref.Kind]
	d.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrNoResolver, ref.Kind)
	}
	if c != nil && !c.MayReach(ref) {
		return nil, fmt.Errorf("%w: %s %s", ErrUnreachable, ref.Kind, ref.ID)
	}
	app, err := r.Resolve(c, ref)
	if ref.Kind == DestinationExtension && errors.Is(err, ErrUnknown) && c.calledForHelpAt(ref.ID) {
		return NewRingExtension(Extension{ID: ref.ID}, c.e.cfg.RingTimeout), nil
	}
	return app, err
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
