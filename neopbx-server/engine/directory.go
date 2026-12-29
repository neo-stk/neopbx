package engine

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// ErrUnknown is what a Directory returns for a number, extension or device it
// does not know.
var ErrUnknown = errors.New("engine: unknown")

// Extension is an extension: its number, its name and how its calls go out.
// A person has at most one; its devices ring together. The ID is the
// extension's id in the store, Number its internal number.
type Extension struct {
	ID string
	// Limits are limits of its own for outside calls, nil for none: the ones
	// of a bridge whose other side calls out here (#2641).
	Limits *CallerLimits
	Number string
	Name   string
	// RingTimeout is how long the extension's devices ring before the call
	// gives up. Zero means the engine's default.
	RingTimeout time.Duration
	// DepartmentID scopes the calls of the extension, picks its outbound
	// rules, trunks and emergency route.
	DepartmentID string
	// OutboundCallerID is the number (E.164) the extension's outside calls
	// present when the trunk may present it.
	OutboundCallerID string
	// EmergencyCallerID is the number its emergency calls carry when the
	// device has none of its own.
	EmergencyCallerID string
	// OutboundCalls bars outside calls: "" or "all" allows every call,
	// "national" only numbers of the server's country, "internal" none.
	// Emergency calls are never barred.
	OutboundCalls string
	// EmergencyOnly says that its person's account is disabled: the calls placed
	// from its phones reach emergency numbers alone. Its phones stay registered
	// and ring, and its forwards and voicemail go on.
	EmergencyOnly bool
	// ForwardedCaller is what a call it forwards to an outside number shows:
	// ForwardedShowsCaller, ForwardedShowsOwn, or "" for the server's choice.
	ForwardedCaller string
	// HideNumber hides the number on its outside calls, from its own
	// setting or its department's default (#1873). *31# shows it for one
	// call; an emergency call always carries it.
	HideNumber bool
	// HandedAt is when the extension last changed hands, zero for never:
	// what began on it before is not its present person's (#2777).
	HandedAt time.Time `json:"-"`
	// Person is who has the extension, by all they have and had: an
	// emergency call they are on with another one keeps their calls off
	// (Call.ExtensionInEmergencyCall).
	Person Person `json:"-"`
	// faxNumber is the number of the fax box a fax goes out from, and faxDept the
	// box's department (sendFax): it goes before an outbound rule's (#2642).
	faxNumber, faxDept string
}

// The outbound call classes of Extension.OutboundCalls.
const (
	OutboundAll      = "all"
	OutboundNational = "national"
	OutboundInternal = "internal"
)

// Device is one phone, web caller or app of an extension. Each device is its own
// PJSIP endpoint named dev-<id> (decision P8).
type Device struct {
	ID          string
	ExtensionID string
	Name        string
	// EmergencyCallerID is the number (E.164) this device's emergency
	// calls carry, for a device at another address than the rest.
	EmergencyCallerID string
	// Country is the own country of the site the device is at, or of
	// its extension's department when the device is at no site (P156a),
	// "" for the server's: that country's emergency numbers are emergency
	// numbers for the device too, read before the server's, and its
	// emergency calls never show the server's caller ID.
	Country string
	// EmergencyDepartment is the department whose emergency line and
	// caller ID the device's emergency calls take when it is at a site
	// or has a Country: the site's, whoever's extension is on the device
	// (an extension moved to another department, a hot desk). At a site
	// "" is the server's line; at no site "" takes the extension's.
	EmergencyDepartment string
	// AtSite says the device is at a site: where the phone is decides its
	// emergency calls, for a site with or without a country of its own
	// (P156b).
	AtSite bool
	// SiteEmergencyCallerID is the emergency caller ID of the site the
	// device is at, "" for none or at no site (#1859).
	SiteEmergencyCallerID string
	// Video says the device is a web device (browser or app) whose
	// department allows video calls between colleagues (#396): a talking
	// call between two such devices may carry video (CallSnapshot.Video).
	Video bool
	// Web says the device is a web caller or an app: its calls reach Asterisk
	// from the server, over the socket of its client.
	Web bool
	// NamesLine says the device is a web caller or desktop app: it shows on
	// its own what a call came in for (OwnCall.CalledFor), so its caller's
	// name says nothing of it.
	NamesLine bool
	// Only, when set, is the one kind of destination the device may call
	// besides emergency numbers: a shared phone nobody is logged in at
	// reaches the hot desking code alone (#454).
	Only DestinationKind
}

// EndpointPrefix starts the PJSIP endpoint name of every device.
const EndpointPrefix = "dev-"

// Resource returns the device's PJSIP endpoint name, such as dev-ab12.
func (d Device) Resource() string { return EndpointPrefix + d.ID }

// Endpoint returns what Asterisk dials for the device, such as
// PJSIP/dev-ab12.
func (d Device) Endpoint() string { return "PJSIP/" + d.Resource() }

// DestinationKind says what a number leads to.
type DestinationKind string

// The kinds of destination. Phase 1 knows extensions; queues, ring
// groups, IVR menus, voicemail and the rest are added as new kinds with a
// Resolver in the Destinations registry.
const (
	DestinationExtension DestinationKind = "extension"
)

// Destination is what a dialled number leads to.
type Destination struct {
	Kind DestinationKind
	// ID is the id of what the number leads to: the extension's id.
	ID string
	// Number is the number as dialled.
	Number string
	// Extension is set for DestinationExtension.
	Extension Extension
}

// Directory answers the engine's questions about numbers, extensions and
// devices. The engine calls it from its loop, so answers must be quick.
type Directory interface {
	// ResolveNumber says what a dialled number leads to, or ErrUnknown.
	ResolveNumber(ctx context.Context, number string) (Destination, error)
	// DeviceByResource returns the device behind a PJSIP endpoint name
	// such as dev-ab12, or ErrUnknown.
	DeviceByResource(ctx context.Context, resource string) (Device, error)
	// Extension returns an extension, or ErrUnknown.
	Extension(ctx context.Context, id string) (Extension, error)
	// Devices lists an extension's devices.
	Devices(ctx context.Context, extensionID string) ([]Device, error)
}

// MemoryDirectory is a Directory in memory, for tests and until the store
// has one. It is safe for use from several goroutines.
type MemoryDirectory struct {
	mu         sync.Mutex
	extensions map[string]Extension
	devices    map[string]Device
}

// NewMemoryDirectory returns an empty directory.
func NewMemoryDirectory() *MemoryDirectory {
	return &MemoryDirectory{extensions: map[string]Extension{}, devices: map[string]Device{}}
}

var _ Directory = (*MemoryDirectory)(nil)

// AddExtension adds or replaces an extension.
func (d *MemoryDirectory) AddExtension(u Extension) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.extensions[u.ID] = u
}

// AddDevice adds or replaces a device.
func (d *MemoryDirectory) AddDevice(dev Device) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.devices[dev.ID] = dev
}

// RemoveDevice removes a device.
func (d *MemoryDirectory) RemoveDevice(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.devices, id)
}

// RemoveExtension removes an extension, and leaves its devices.
func (d *MemoryDirectory) RemoveExtension(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.extensions, id)
}

// ResolveNumber finds the extension with that number.
func (d *MemoryDirectory) ResolveNumber(_ context.Context, number string) (Destination, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, u := range d.extensions {
		if u.Number == number {
			return Destination{Kind: DestinationExtension, ID: u.ID, Number: number, Extension: u}, nil
		}
	}
	return Destination{}, ErrUnknown
}

// DeviceByResource finds a device by its endpoint name.
func (d *MemoryDirectory) DeviceByResource(_ context.Context, resource string) (Device, error) {
	id, ok := strings.CutPrefix(resource, EndpointPrefix)
	if !ok {
		return Device{}, ErrUnknown
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	dev, ok := d.devices[id]
	if !ok {
		return Device{}, ErrUnknown
	}
	return dev, nil
}

// Extension returns an extension.
func (d *MemoryDirectory) Extension(_ context.Context, id string) (Extension, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	u, ok := d.extensions[id]
	if !ok {
		return Extension{}, ErrUnknown
	}
	return u, nil
}

// Devices lists an extension's devices sorted by id.
func (d *MemoryDirectory) Devices(_ context.Context, extensionID string) ([]Device, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []Device
	for _, dev := range d.devices {
		if dev.ExtensionID == extensionID {
			out = append(out, dev)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
