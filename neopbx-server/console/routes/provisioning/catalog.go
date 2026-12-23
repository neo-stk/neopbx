package provisioning

import (
	"bytes"
	"fmt"
	"net/http"

	"rsc.io/qr"

	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// vendorView is a vendor as the API answers it.
type vendorView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// ClientCertificate says whether NeoPBX checks the certificate the
	// vendor builds into its phones.
	ClientCertificate bool `json:"client_certificate"`
	// Redirect is the vendor's redirect service, "" for none.
	Redirect string `json:"redirect"`
	PnP      bool   `json:"pnp"`
	// Unconfirmed are codes of what a real phone still has to confirm.
	Unconfirmed []string      `json:"unconfirmed"`
	Models      int           `json:"models"`
	Sources     []prov.Source `json:"sources"`
}

// modelView is a model with what it can do.
type modelView struct {
	ID          string          `json:"id"`
	Vendor      string          `json:"vendor"`
	Name        string          `json:"name"`
	Family      string          `json:"family"`
	Lines       int             `json:"lines"`
	LineKeys    int             `json:"line_keys"`
	Expansion   *prov.Expansion `json:"expansion"`
	KeyCapacity int             `json:"key_capacity"`
	Codecs      []string        `json:"codecs"`
	TLSVersions []string        `json:"tls_versions"`
	SRTP        bool            `json:"srtp"`
	Files       []string        `json:"files"`
	// MinFirmware is the oldest firmware that fetches from NeoPBX, null
	// when every firmware of the model does.
	MinFirmware *string `json:"min_firmware"`
	// Firmware is the firmware line the files are written for, "" when
	// the vendor has none yet.
	Firmware string `json:"firmware"`
	// TestedFirmware is the firmware a real phone of the model ran when
	// NeoPBX set it up, "" for a model built from documents alone.
	TestedFirmware string `json:"tested_firmware"`
	// DECTHandsets is how many handsets a DECT base pairs, 0 for any
	// other phone.
	DECTHandsets int `json:"dect_handsets"`
	// SharedSIPSettings marks a DECT base with one transport and
	// encryption setting for all its handsets: their devices follow it.
	SharedSIPSettings bool `json:"shared_sip_settings,omitempty"`
	// HandsetIPUI marks a DECT base that takes its handsets in by their
	// IPUI, which NeoPBX writes into its file.
	HandsetIPUI bool `json:"handset_ipui,omitempty"`
	// Settings are those of a phone's own settings the model's files
	// carry (prov.Service.Carries).
	Settings []string `json:"settings"`
}

func (h *handlers) modelViewOf(m *prov.Model) modelView {
	d := h.svc.Drivers[m.VendorID]
	v := modelView{ID: m.ID, Vendor: m.VendorID, Name: m.Name, Family: m.Family, Lines: m.Lines, LineKeys: m.LineKeys,
		Expansion: m.Expansion, KeyCapacity: m.KeyCapacity(), Codecs: m.Codecs, TLSVersions: m.TLSVersions, SRTP: m.SRTP,
		Files: []string{}, TestedFirmware: m.TestedFirmware, DECTHandsets: m.DECTHandsets, SharedSIPSettings: m.SharesSIPSettings(), HandsetIPUI: m.HandsetIPUI,
		Settings: h.svc.Carries(m)}
	if m.MinFirmware != "" {
		fw := m.MinFirmware
		v.MinFirmware = &fw
	}
	if f := d.Vendor().FirmwareLine(m.Firmware); f != nil {
		v.Firmware = f.Name
	}
	for _, f := range d.Files(m, "{mac}") {
		v.Files = append(v.Files, f.Name)
	}
	return v
}

func (h *handlers) vendors(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	var all []vendorView
	for _, v := range h.svc.Catalog.Vendors() {
		all = append(all, vendorView{ID: v.ID, Name: v.Name, ClientCertificate: v.HasClientCA(), Redirect: v.Redirect,
			PnP: v.PnP, Unconfirmed: append([]string{}, v.Unconfirmed...), Models: len(v.Models), Sources: v.Sources})
	}
	kit.OK(w, r, kit.Page[vendorView]{Items: pageOf(all, limit, offset), Total: len(all), Limit: limit, Offset: offset})
}

// modelsPerPage is the largest page of models: the whole catalogue (some
// 200 models of every vendor) in one request, which the console's pages
// load at their start.
const modelsPerPage = 1000

func (h *handlers) models(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, modelsPerPage)
	if !ok {
		return
	}
	vendor := r.URL.Query().Get("vendor")
	var all []modelView
	for _, v := range h.svc.Catalog.Vendors() {
		if vendor != "" && v.ID != vendor {
			continue
		}
		for _, m := range v.Models {
			all = append(all, h.modelViewOf(m))
		}
	}
	kit.OK(w, r, kit.Page[modelView]{Items: pageOf(all, limit, offset), Total: len(all), Limit: limit, Offset: offset})
}

func (h *handlers) model(w http.ResponseWriter, r *http.Request) {
	m := h.svc.Catalog.Model(r.PathValue("id"))
	if m == nil {
		fail(w, r, http.StatusNotFound, "api_errors.model_not_found", "model_not_found", nil)
		return
	}
	kit.OK(w, r, h.modelViewOf(m))
}

func pageOf[T any](all []T, limit, offset int) []T {
	if offset >= len(all) {
		return nil
	}
	return all[offset:min(offset+limit, len(all))]
}

// QRCode draws text as a QR code in SVG, with error correction level M and
// the four-module quiet zone the standard asks for.
func QRCode(text string) ([]byte, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil, err
	}
	const quiet = 4
	n := c.Size + 2*quiet
	var b bytes.Buffer
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, n, n)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#ffffff"/><path fill="#000000" d="`, n, n)
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if c.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.Bytes(), nil
}
