package provisioning

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"
)

// Notifier sends a SIP NOTIFY to a device's endpoint through Asterisk.
// notifyType is a section of Asterisk's pjsip_notify.conf, which NeoPBX
// writes (asterisk/astconf): NotifyCheckSync or NotifyReboot.
type Notifier interface {
	Notify(ctx context.Context, notifyType, endpoint string) error
}

// The NOTIFY types in pjsip_notify.conf. Their Event headers are the
// vendors' check-sync events: "check-sync;reboot=false" makes Yealink and
// Snom phones fetch their files (Yealink with sip.notify_reboot_enable = 0,
// which NeoPBX sets), "check-sync;reboot=true" reboots them.
const (
	NotifyCheckSync = "neopbx-check-sync"
	NotifyReboot    = "neopbx-reboot"
)

// notifyTypes maps a vendor's event (vendor.json, check_sync) to the type
// that sends it. A vendor with another event needs a section of its own in
// astconf's pjsip_notify.conf and a line here.
var notifyTypes = map[string]string{
	"check-sync;reboot=false": NotifyCheckSync,
	"check-sync;reboot=true":  NotifyReboot,
}

// ErrNoNotifier is the error of a resync or reboot while the server runs
// without Asterisk.
var ErrNoNotifier = errors.New("provisioning: the server runs without Asterisk")

// ContactLocator finds the hosts a device's endpoint is registered from,
// as Asterisk sees them (pbx.Service.ContactHosts).
type ContactLocator interface {
	ContactHosts(ctx context.Context, endpoint string) ([]string, error)
}

// ResyncResult is what a resync or reboot did to the phone's window.
type ResyncResult struct {
	// WindowUntil and WindowAddress are the window the phone has now.
	WindowUntil   time.Time
	WindowAddress string
	// WindowOpened says the resync opened a short window; false when a
	// full window was open already or no address of the phone is known.
	WindowOpened bool
}

// ResyncPhone makes a phone fetch its files again, or reboot. Before the
// NOTIFY it opens a short window (ShortWindow) bound to the address the
// phone is registered from, or else the address of its last fetch, so the
// fetch the NOTIFY starts is answered even when the phone moved within
// its network; nobody else gets in through it. A full window that is
// open already stays. When the NOTIFY fails, the window goes back to what
// it was (#246).
func (s *Service) ResyncPhone(ctx context.Context, ph Phone, reboot bool) (ResyncResult, error) {
	res := ResyncResult{WindowUntil: ph.WindowUntil, WindowAddress: ph.WindowAddress}
	if s.Notifier == nil {
		return res, ErrNoNotifier
	}
	fullOpen := ph.WindowAddress == "" && s.now().Before(ph.WindowUntil)
	if !fullOpen {
		if addr := s.phoneAddress(ctx, ph); addr != "" {
			until := s.now().Add(ShortWindow)
			if err := s.Store.SetWindow(ctx, ph.ID, until, addr); err != nil {
				return res, err
			}
			res = ResyncResult{WindowUntil: until, WindowAddress: addr, WindowOpened: true}
		}
	}
	if err := s.Resync(ctx, ph, reboot); err != nil {
		if res.WindowOpened {
			if rerr := s.Store.SetWindow(ctx, ph.ID, ph.WindowUntil, ph.WindowAddress); rerr != nil {
				return res, errors.Join(err, rerr)
			}
		}
		return ResyncResult{WindowUntil: ph.WindowUntil, WindowAddress: ph.WindowAddress}, err
	}
	return res, nil
}

// ResyncMoved tells a phone that got another device to fetch its files,
// through device, the one it is still registered as. It opens no window for
// the address that one is registered from: somebody else may have signed in
// with its password, and the files hold the new device's. The phone is
// answered at the addresses it fetched from before.
func (s *Service) ResyncMoved(ctx context.Context, ph Phone, device string) error {
	ph.DeviceID = device
	return s.Resync(ctx, ph, false)
}

// phoneAddress is the address key a short window is bound to: the first
// host the device is registered from, else the address of the phone's
// last fetch, else "".
func (s *Service) phoneAddress(ctx context.Context, ph Phone) string {
	if s.Contacts != nil && ph.DeviceID != "" {
		if dev, err := s.Store.Device(ctx, ph.DeviceID); err == nil {
			if hosts, err := s.Contacts.ContactHosts(ctx, dev.Username); err == nil {
				for _, h := range hosts {
					if net.ParseIP(h) != nil {
						return addressKey(h)
					}
				}
			}
		}
	}
	if ph.LastFetch != nil && net.ParseIP(ph.LastFetch.Address) != nil {
		return addressKey(ph.LastFetch.Address)
	}
	return ""
}

// Resync sends the NOTIFY that makes a phone fetch its files again, or
// reboot when reboot is set, and does nothing to its window: ResyncPhone
// is the call for the API.
func (s *Service) Resync(ctx context.Context, ph Phone, reboot bool) error {
	if s.Notifier == nil {
		return ErrNoNotifier
	}
	m := s.Catalog.Model(ph.Model)
	if m == nil {
		return ErrUnknownModel
	}
	if ph.DeviceID == "" {
		return ErrNoDevice
	}
	dev, err := s.Store.Device(ctx, ph.DeviceID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrNoDevice
		}
		return err
	}
	v := s.Catalog.Vendor(m.VendorID)
	event := v.CheckSync.Resync
	if reboot {
		event = v.CheckSync.Reboot
	}
	if event == "" {
		return fmt.Errorf("provisioning: %s has no documented resync or reboot event", v.Name)
	}
	typ, ok := notifyTypes[event]
	if !ok {
		return fmt.Errorf("provisioning: no NOTIFY type sends %q", event)
	}
	return s.Notifier.Notify(ctx, typ, dev.Username)
}
