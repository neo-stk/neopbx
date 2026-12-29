package provisioning

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The manager of a Yealink multi-cell system gets one file: a server template
// for each transport, and per handset its IPUI, its account and its
// template. A slot nobody has keeps no login, and a handset without an IPUI
// is named (#1279).
func TestAMultiCellManagerBindsItsHandsetsByIPUI(t *testing.T) {
	e := newTestEnv(t)
	for _, d := range []Device{
		{ID: "40", DepartmentID: 1, Username: "dev-40", Password: "sip-pass-40", Name: "Carla Weber", Extension: "240", Enabled: true, Transport: TransportTLS, SRTP: SRTPRequired},
		{ID: "41", DepartmentID: 1, Username: "dev-41", Password: "sip-pass-41", Name: "Dana Roth", Extension: "241", Enabled: true, Transport: TransportUDP, SRTP: SRTPOff},
		{ID: "42", DepartmentID: 1, Username: "dev-42", Password: "sip-pass-42", Name: "Emil Kern", Extension: "242", Enabled: true, Transport: TransportTLS, SRTP: SRTPRequired},
	} {
		e.store.AddDevice(d)
	}
	ph := e.phone("001565aabb80", "yealink-w80dm", "40")
	ph.IPUI = "02A1B2C3D4"
	ph.Handsets = []Handset{{Slot: 7, DeviceID: "42"}, {Slot: 3, DeviceID: "41", IPUI: "02A1B2C3D5"}}
	if err := e.svc.CheckPhone(ph); err != nil {
		t.Fatal(err)
	}
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		t.Fatal(err)
	}
	files, err := e.svc.Preview(context.Background(), e.set, e.reload(ph.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name != "001565aabb80.cfg" {
		t.Fatalf("files %+v", files)
	}
	body := "\n" + files[0].Content + "\n"
	for _, want := range []string{
		"template.1.sip_server.1.address = pbx.example.com", "template.1.sip_server.1.transport_type = 2", "template.1.sip_server.1.port = 5061",
		"template.2.sip_server.1.transport_type = 0", "template.2.sip_server.1.port = 5060",
		"handset.1.ipui = 02A1B2C3D4", "handset.1.reg.enable = 1", "account.1.user_name = dev-40", "account.1.sip_server.template = 1", "account.1.srtp_encryption = 2",
		"handset.3.ipui = 02A1B2C3D5", "account.3.user_name = dev-41", "account.3.sip_server.template = 2", "account.3.srtp_encryption = 0",
		"account.7.user_name = dev-42", "account.7.sip_server.template = 1",
		"account.2.enable = 0", "account.100.enable = 0",
	} {
		if !strings.Contains(body, "\n"+want+"\n") {
			t.Errorf("the file lacks %q", want)
		}
	}
	for _, not := range []string{"template.3.", "handset.7.", "handset.2.", "account.101.", "account.1.sip_server.1.", "linekey."} {
		if strings.Contains(body, "\n"+not) {
			t.Errorf("the file holds %q", not)
		}
	}
	if w := strings.Join(files[0].Warnings, "\n"); !strings.Contains(w, "handset 7 has no IPUI") || strings.Contains(w, "handset 3 has no IPUI") {
		t.Errorf("warnings %q", w)
	}

	// The names Yealink's documents show for the manager
	m := e.svc.Catalog.Model("yealink-w80dm")
	if !m.NamesItself("W80B") || !m.NamesItself("w80dm") || m.NamesItself("W90DM") {
		t.Error("the W80DM does not know its names")
	}

	for name, tc := range map[string]struct {
		change func(*Phone)
		field  string
	}{
		"twice":             {func(p *Phone) { p.Handsets[0].IPUI = "02A1B2C3D4" }, "handsets.ipui_taken"},
		"too short":         {func(p *Phone) { p.IPUI = "02A1" }, "handsets.ipui"},
		"a line break":      {func(p *Phone) { p.IPUI = "02A1B2C3\nX" }, "handsets.ipui"},
		"on another base":   {func(p *Phone) { p.Model = "yealink-w70b" }, "handsets.ipui"},
		"past its handsets": {func(p *Phone) { p.Handsets[0].Slot = 101 }, "handsets"},
	} {
		bad := e.reload(ph.ID)
		tc.change(&bad)
		var fe *FieldError
		if err := e.svc.CheckPhone(bad); !errors.As(err, &fe) || fe.Field != tc.field {
			t.Errorf("%s: %v, want field %s", name, err, tc.field)
		}
	}
}

// A handset taken off here, cleared, swapped for another or gone with its
// device is named in the next file, so the manager drops it (Yealink, "Delete
// Handsets"), and in no file after that one: somebody may pair it by hand
// then. One that moves to another number stays, and a file names no more
// than the setting holds.
func TestAMultiCellManagerDropsTheHandsetsThatAreGone(t *testing.T) {
	e := newTestEnv(t)
	for _, id := range []string{"40", "41", "42"} {
		e.store.AddDevice(Device{ID: id, DepartmentID: 1, Username: "dev-" + id, Password: "sip-pass", Name: "Person " + id, Extension: "2" + id, Enabled: true, Transport: TransportTLS, SRTP: SRTPRequired})
	}
	ctx := context.Background()
	id := e.phone("001565aabb80", "yealink-w80dm", "40").ID
	set := func(first string, hs ...Handset) {
		t.Helper()
		ph := e.reload(id)
		ph.IPUI, ph.Handsets = first, hs
		if err := e.store.UpdatePhone(ctx, ph); err != nil {
			t.Fatal(err)
		}
	}
	// line is what the file tells the manager to drop; fetch hands it over
	line := func() string {
		t.Helper()
		files, err := e.svc.Preview(ctx, e.set, e.reload(id))
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range strings.Split(files[0].Content, "\n") {
			if v, ok := strings.CutPrefix(l, "operation.handset.unregister_list = "); ok {
				return v
			}
		}
		return ""
	}
	fetch := func() {
		t.Helper()
		ph := e.reload(id)
		if o := e.svc.served(ctx, e.set, PhoneRequest{Address: "192.0.2.80"}, &ph, outcome{}, ReasonConfig, nil, "", nil, nil, nil); o.status != 200 {
			t.Fatalf("status %d", o.status)
		} else {
			o.got()
		}
	}
	set("02A1B2C3D4", Handset{Slot: 2, DeviceID: "41", IPUI: "02A1B2C3D5"}, Handset{Slot: 3, DeviceID: "42", IPUI: "02A1B2C3D6"})
	if got := line(); got != "" {
		t.Errorf("before the first fetch it drops %q", got)
	}
	fetch()
	// Handset 1 is another one, 2 has none, 3 is number 5 now
	set("02A1B2C3DA", Handset{Slot: 2, DeviceID: "41"}, Handset{Slot: 5, DeviceID: "42", IPUI: "02A1B2C3D6"})
	if got := line(); got != "02A1B2C3D4,02A1B2C3D5" {
		t.Errorf("drops %q", got)
	}
	// Another file in between changes nothing
	ph := e.reload(id)
	e.svc.served(ctx, e.set, PhoneRequest{Address: "192.0.2.80"}, &ph, outcome{}, ReasonBootstrap, nil, "", nil, nil, nil).got()
	if got := line(); got != "02A1B2C3D4,02A1B2C3D5" {
		t.Errorf("after another file drops %q", got)
	}
	fetch()
	if got := line(); got != "" {
		t.Errorf("a second time drops %q", got)
	}

	var many []Handset
	for i := range 60 {
		many = append(many, Handset{Slot: i + 2, IPUI: fmt.Sprintf("0300%06d", i)})
	}
	crowd := Phone{LastFetch: &LastFetch{IPUIs: ipuis(many)}}
	gone, known := crowd.goneHandsets()
	if n := len(strings.Join(gone, ",")); n > 512 || len(gone) != 46 || len(known) != 14 {
		t.Errorf("one file names %d handsets in %d characters and leaves %d", len(gone), n, len(known))
	}
}

// brokenWriter is a connection that breaks in the middle of a file.
type brokenWriter struct{ *httptest.ResponseRecorder }

func (w brokenWriter) Write(b []byte) (int, error) {
	n, _ := w.ResponseRecorder.Write(b[:len(b)/2])
	return n, errors.New("the connection broke")
}

// Only a phone that got its file whole has it: a HEAD, which sends none, and a
// connection that breaks leave what the next file says as it was.
func TestAFileThatDidNotArriveIsNoFetch(t *testing.T) {
	e := newTestEnv(t)
	for _, id := range []string{"40", "41"} {
		e.store.AddDevice(Device{ID: id, DepartmentID: 1, Username: "dev-" + id, Password: "sip-pass", Name: "Person " + id, Extension: "2" + id, Enabled: true, Transport: TransportTLS, SRTP: SRTPRequired})
	}
	ph := e.phone("001565aabb80", "yealink-w80dm", "40")
	ph.IPUI, ph.Handsets = "02A1B2C3D4", []Handset{{Slot: 2, DeviceID: "41", IPUI: "02A1B2C3D5"}}
	if err := e.store.UpdatePhone(t.Context(), ph); err != nil {
		t.Fatal(err)
	}
	ask := func(method string, w http.ResponseWriter) {
		req := e.own(e.reload(ph.ID), "001565aabb80.cfg", "Yealink W80DM 103.83.0.80 00:15:65:aa:bb:80")
		req.Address = "192.0.2.80"
		e.svc.ServePhone(w, httptest.NewRequest(method, "/provisioning/x", nil), req)
	}
	first := httptest.NewRecorder()
	if ask(http.MethodGet, first); first.Code != http.StatusOK {
		t.Fatalf("the first file: %d %+v", first.Code, e.lastFetch())
	}
	ph = e.reload(ph.ID)
	ph.Handsets = nil
	if err := e.store.UpdatePhone(t.Context(), ph); err != nil {
		t.Fatal(err)
	}
	before := *e.reload(ph.ID).LastFetch
	e.clock.Add(time.Minute)
	head := httptest.NewRecorder()
	if ask(http.MethodHead, head); head.Code != http.StatusOK || head.Body.Len() != 0 {
		t.Fatalf("a HEAD: %d with %d bytes", head.Code, head.Body.Len())
	}
	ask(http.MethodGet, brokenWriter{httptest.NewRecorder()})
	if after := *e.reload(ph.ID).LastFetch; !reflect.DeepEqual(after, before) {
		t.Errorf("the last fetch became %+v, was %+v", after, before)
	}
	for i, want := range []bool{true, false} {
		w := httptest.NewRecorder()
		ask(http.MethodGet, w)
		if got := strings.Contains(w.Body.String(), "operation.handset.unregister_list = 02A1B2C3D5\n"); got != want {
			t.Errorf("file %d drops the handset: %v", i+1, got)
		}
		if w.Header().Get("Content-Length") != strconv.Itoa(w.Body.Len()) {
			t.Errorf("file %d has %d bytes, Content-Length %s", i+1, w.Body.Len(), w.Header().Get("Content-Length"))
		}
	}
}
