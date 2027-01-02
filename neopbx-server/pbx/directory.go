package pbx

import (
	"context"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/neo-stk/neopbx/neopbx-server/engine"
)

// directory is the engine's directory in memory. The service replaces its
// whole content after each apply, so the engine knows the same extensions and
// devices as Asterisk's files.
type directory struct {
	data atomic.Pointer[directoryData]
}

type directoryData struct {
	extensions map[string]engine.Extension
	devices    map[string]engine.Device
}

var _ engine.Directory = (*directory)(nil)

func newDirectory() *directory {
	d := &directory{}
	d.set(nil, nil)
	return d
}

func (d *directory) set(extensions []engine.Extension, devices []engine.Device) {
	next := &directoryData{extensions: map[string]engine.Extension{}, devices: map[string]engine.Device{}}
	for _, u := range extensions {
		next.extensions[u.ID] = u
	}
	for _, dev := range devices {
		next.devices[dev.ID] = dev
	}
	d.data.Store(next)
}

func (d *directory) ResolveNumber(_ context.Context, number string) (engine.Destination, error) {
	for _, u := range d.data.Load().extensions {
		if u.Number == number {
			return engine.Destination{Kind: engine.DestinationExtension, ID: u.ID, Number: number, Extension: u}, nil
		}
	}
	return engine.Destination{}, engine.ErrUnknown
}

func (d *directory) DeviceByResource(_ context.Context, resource string) (engine.Device, error) {
	id, ok := strings.CutPrefix(resource, engine.EndpointPrefix)
	if !ok {
		return engine.Device{}, engine.ErrUnknown
	}
	dev, ok := d.data.Load().devices[id]
	if !ok {
		return engine.Device{}, engine.ErrUnknown
	}
	return dev, nil
}

func (d *directory) Extension(_ context.Context, id string) (engine.Extension, error) {
	u, ok := d.data.Load().extensions[id]
	if !ok {
		return engine.Extension{}, engine.ErrUnknown
	}
	return u, nil
}

func (d *directory) Devices(_ context.Context, extensionID string) ([]engine.Device, error) {
	var out []engine.Device
	for _, dev := range d.data.Load().devices {
		if dev.ExtensionID == extensionID {
			out = append(out, dev)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// resources lists the PJSIP endpoint names of every device.
func (d *directory) resources() []string {
	data := d.data.Load()
	out := make([]string, 0, len(data.devices))
	for _, dev := range data.devices {
		out = append(out, dev.Resource())
	}
	sort.Strings(out)
	return out
}

// recentJournal keeps the newest call records in memory, at most max of
// them. It stands in for the store's journal (phase 1): Options.Journal
// takes that one when it exists.
type recentJournal struct {
	mu    sync.Mutex
	max   int
	order []string
	calls map[string]engine.CallRecord
}

func newRecentJournal(max int) *recentJournal {
	return &recentJournal{max: max, calls: map[string]engine.CallRecord{}}
}

func (j *recentJournal) Save(_ context.Context, rec engine.CallRecord) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if _, ok := j.calls[rec.ID]; !ok {
		j.order = append(j.order, rec.ID)
	}
	j.calls[rec.ID] = rec
	for len(j.order) > j.max {
		delete(j.calls, j.order[0])
		j.order = j.order[1:]
	}
	return nil
}

func (j *recentJournal) len() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.calls)
}
