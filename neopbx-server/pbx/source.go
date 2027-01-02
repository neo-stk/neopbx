package pbx

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"sync"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Model is everything the service makes Asterisk and the call engine
// from: the configuration files and the directory the engine looks
// numbers and devices up in. Both come from the same data, so a device
// the engine knows is a device Asterisk knows.
type Model struct {
	Asterisk            astconf.Config
	Extensions          []engine.Extension
	Devices             []engine.Device
	LoginChanges        []LoginChange
	PublicationsCurrent func(context.Context, []LoginChange) bool
	AdvanceLogins       func(context.Context, []LoginChange) error
	// DeviceOffer is which SIP transports the devices of this model run
	// on: the listeners written that the running Asterisk has
	// (ServesTLS). Core calling's part sets it; nil without that part.
	DeviceOffer *astconf.Offer
}

// Source gives the current model. The service asks it at the start and
// after every Changed; it must answer from the store's current state.
type Source interface {
	Model(ctx context.Context) (Model, error)
}

// Part adds its data to the model: the extensions part adds extensions,
// devices and hints, the trunks part adds trunks and the emergency route.
// A part calls Service.Changed after its data changed.
type Part interface {
	Fill(ctx context.Context, m *Model) error
}

// SettingsSource is the Source of the server: the system part of the
// model comes from the settings, and each Part added with Add fills in
// its own data in the order the parts were added.
type SettingsSource struct {
	load     func(ctx context.Context) (*config.Config, error)
	password string
	modules  []string

	mu    sync.Mutex
	parts []Part
}

// NewSettingsSource returns a source that reads the settings with load
// (the environment and the saved settings, as the server reads them) and
// gives Asterisk's ARI user the password.
func NewSettingsSource(load func(ctx context.Context) (*config.Config, error), ariPassword string) *SettingsSource {
	return &SettingsSource{load: load, password: ariPassword, modules: Modules()}
}

// Add adds a part.
func (s *SettingsSource) Add(p Part) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.parts = append(s.parts, p)
}

// Model builds the model from the settings and the parts.
func (s *SettingsSource) Model(ctx context.Context) (Model, error) {
	cfg, err := s.load(ctx)
	if err != nil {
		return Model{}, fmt.Errorf("pbx: the settings: %w", err)
	}
	m := Model{Asterisk: SystemConfig(cfg, s.password, s.modules)}
	s.mu.Lock()
	parts := append([]Part(nil), s.parts...)
	s.mu.Unlock()
	for _, p := range parts {
		if err := p.Fill(ctx, &m); err != nil {
			return Model{}, err
		}
	}
	return m, nil
}

// SystemConfig is Asterisk's configuration from the server's settings
// alone: NeoPBX's defaults with the folders, ports, NAT settings and ARI
// address of cfg, no devices and no trunks.
func SystemConfig(cfg *config.Config, ariPassword string, modules []string) astconf.Config {
	c := astconf.Defaults()
	s := &c.System
	s.Directories.Config = cfg.AsteriskConfigDir
	s.Directories.Spool = cfg.AsteriskSpoolDir
	s.Directories.Run = filepath.Dir(cfg.AsteriskControl)
	s.ControlSocket = filepath.Base(cfg.AsteriskControl)
	s.MaxFiles = maxFiles(s.MaxFiles, fileLimit())
	s.UDP.Port = cfg.SIPPort
	s.TCP.Port = cfg.SIPPort
	s.TLS.Port = cfg.SIPTLSPort
	s.RTPPortStart = cfg.RTPPortStart
	s.RTPPortEnd = cfg.RTPPortEnd
	s.ExternalAddress = cfg.ExternalAddress
	s.LocalNetworks = append([]string(nil), cfg.LocalNetworks...)
	if s.ExternalAddress != "" {
		s.InterfaceAddresses = interfaceAddresses()
	}
	s.ClosedAddresses = ClosedAddresses()
	if cfg.SIPIPv6 == "on" || (cfg.SIPIPv6 == "auto" && HasPublicIPv6()) {
		s.IPv6Address = "::"
	}
	if cfg.SIPBind != "" {
		// One address only: every SIP listener and the audio of every
		// endpoint, and no second transport on "::" (#278).
		s.UDP.Address, s.TCP.Address, s.TLS.Address = cfg.SIPBind, cfg.SIPBind, cfg.SIPBind
		s.MediaAddress, s.IPv6Address = cfg.SIPBind, ""
	}
	s.TLSCiphers = cfg.SIPTLSCiphers
	s.ARIPassword = ariPassword
	s.HTTP = astconf.HTTPServer{Address: cfg.ARIHost, Port: cfg.ARIPort}
	s.LogFiles = cfg.AsteriskLogFiles
	// The default class plays the music pack the server links there, or
	// its chime when there is none (console/media)
	c.MusicOnHold = []astconf.MusicOnHoldClass{{Name: "default", Directory: filepath.Join(cfg.MediaDir, "moh", "default"), Sort: "random"}}
	c.Modules = append([]string(nil), modules...)
	return c
}

// HasPublicIPv6 reports whether the machine has a public IPv6 address:
// a global unicast address that is neither private (fc00::/7) nor
// link-local. It decides NEOPBX_SIP_IPV6=auto. Asterisk shares the
// server's network (decision P20), so the server's view is Asterisk's. A
// test may replace it.
var HasPublicIPv6 = func() bool {
	for _, ip := range interfaceAddresses() {
		if publicIPv6(ip) {
			return true
		}
	}
	return false
}

func interfaceAddresses() []netip.Addr {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	ips := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		if ok {
			ips = append(ips, ip.Unmap())
		}
	}
	return ips
}

func publicIPv6(ip netip.Addr) bool {
	return ip.Is6() && !ip.Is4In6() && ip.IsGlobalUnicast() && !ip.IsPrivate()
}

//go:embed modules.txt
var modulesTxt []byte

// Modules is the module list of the Asterisk build that ships with this
// server: a copy of docker/asterisk/modules.txt, which a test keeps in
// step. modules.conf loads exactly these.
func Modules() []string {
	m, err := astconf.ParseModuleList(bytes.NewReader(modulesTxt))
	if err != nil {
		panic("pbx: modules.txt: " + err.Error())
	}
	return m
}

// TLSSource hands over the certificate of Asterisk's TLS transport
// (*certs.Manager is one).
type TLSSource interface {
	// AsteriskTLS names the file with the private key and the chain,
	// relative to Asterisk's configuration folder, and the certificate's
	// id (its SHA-256). ok is false while there is none to use.
	AsteriskTLS() (file, id string, ok bool)
}

// TLSPart turns on Asterisk's TLS transport with the certificate of its
// source. A new certificate under the same file changes the id in
// pjsip.conf, so res_pjsip.so reloads and reads the file again. Turning
// the transport on changes pjsip_transports.conf, and the same reload
// brings it up; turning it off needs a restart, because Asterisk keeps a
// removed transport's listener until then (#2587).
type TLSPart struct{ Source TLSSource }

// Fill sets the TLS listener and its files.
func (p TLSPart) Fill(_ context.Context, m *Model) error {
	file, id, ok := p.Source.AsteriskTLS()
	if !ok {
		return nil
	}
	s := &m.Asterisk.System
	path := filepath.Join(s.Directories.Config, file)
	s.TLS.Enabled = true
	s.TLSCertFile = path
	s.TLSKeyFile = path
	s.TLSCertID = id
	return nil
}
