package carriersim

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
)

// The files of adapter/ replace the simulator's of the same name; the rest
// of etc/ serves both.
//
//go:embed adapter/*.conf
var adapterEtc embed.FS

// AdapterOptions say which device of NeoPBX an adapter is.
type AdapterOptions struct {
	// PBX is NeoPBX's address, port 5060.
	PBX string
	// User and Password are the SIP login of the device.
	User, Password string
	// StationID is the number the fax machine sends as its own.
	StationID string
	// AudioOnly makes it an adapter without T.38: it refuses T.38 and
	// passes the machine's audio on.
	AudioOnly bool
}

// Adapter is an analogue adapter in T.38 gateway mode with a fax machine on
// its phone port: a third Asterisk, registered at NeoPBX as a device. The
// machine sends and receives as audio only; the adapter turns the audio
// into T.38 towards NeoPBX and back, as an ATA does.
type Adapter struct {
	ast  *sandbox.Asterisk
	http *http.Client
	data adapterData
	sent int
}

type adapterData struct {
	AdapterOptions
	PBXHost     string
	ARIPassword string
	// Tones is empty: the shared musiconhold.conf asks for it.
	Tones []int
}

// StartAdapter starts an adapter in the sandbox and removes it when the
// test ends. It registers at NeoPBX by itself; wait for the device before a
// call.
func StartAdapter(t testing.TB, opts AdapterOptions) *Adapter {
	t.Helper()
	a := &Adapter{http: &http.Client{Timeout: 10 * time.Second},
		data: adapterData{AdapterOptions: opts, PBXHost: opts.PBX, ARIPassword: secret()}}
	files, err := renderFiles(etc, "etc", a.data, func(name string) bool {
		_, err := adapterEtc.ReadFile(path.Join("adapter", name))
		return err == nil
	})
	if err != nil {
		t.Fatal(err)
	}
	own, err := renderFiles(adapterEtc, "adapter", a.data, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range own {
		files[name] = data
	}
	a.ast = sandbox.StartAsterisk(t, sandbox.AsteriskSpec{Role: "adapter",
		Uploads:  []sandbox.Upload{{Dir: sandbox.ConfigDir, Files: files}},
		LogFiles: []string{"carrier.log"}})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	problems, err := a.ast.Problems(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) > 0 {
		t.Fatalf("carriersim: Asterisk warned while loading the adapter:\n%s", strings.Join(problems, "\n"))
	}
	return a
}

// SendFax puts pages (TIFF Class F) into the fax machine and dials number
// on it. It returns the key WaitFax waits for.
func (a *Adapter) SendFax(ctx context.Context, number string, pages []byte) (string, error) {
	if number == "" || strings.Trim(number, "0123456789") != "" || len(pages) == 0 {
		return "", errors.New("carriersim: the fax machine needs pages and a number")
	}
	a.sent++
	key := fmt.Sprintf("sent-%d", a.sent)
	if err := a.ast.Put(ctx, sandbox.Upload{Dir: path.Dir(FaxDir), Files: map[string][]byte{path.Base(FaxDir) + "/" + key + ".tif": pages}}); err != nil {
		return "", err
	}
	q := url.Values{
		"endpoint": {"PJSIP/wire/sip:" + number + "@127.0.0.1"},
		"context":  {"machine"}, "extension": {"send"}, "priority": {"1"}, "timeout": {"60"},
	}
	body, _ := json.Marshal(map[string]any{"variables": map[string]string{
		"MACHINE_KEY": key, "MACHINE_FILE": path.Join(FaxDir, key+".tif")}})
	return key, ariRequest(ctx, a.http, a.ast.IP, a.data.ARIPassword, http.MethodPost, "/channels?"+q.Encode(), body)
}

// Received is the key of a fax the machine received.
const Received = "received"

// WaitFax waits until the machine is done with the fax key (from SendFax,
// or Received) and returns how it went for the machine: its mode is always
// audio.
func (a *Adapter) WaitFax(ctx context.Context, key string) (FaxResult, error) {
	return a.WaitFaxNumber(ctx, key, 1)
}

// WaitFaxNumber is WaitFax for the n-th fax with that key, from 1: the
// machine may have received more than one.
func (a *Adapter) WaitFaxNumber(ctx context.Context, key string, n int) (FaxResult, error) {
	for {
		if text, err := a.ast.ReadFile(ctx, path.Join(sandbox.LogDir, "carrier.log")); err == nil {
			recs, err := ParseRecords(text)
			if err != nil {
				return FaxResult{}, err
			}
			seen := 0
			for _, r := range recs {
				if r.Key != key || r.Fax == nil {
					continue
				}
				if seen++; seen == n {
					return *r.Fax, nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return FaxResult{}, fmt.Errorf("carriersim: the fax machine is not done with %s: %w", key, ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// ReadFile reads a file of the adapter's container, such as the pages the
// machine received (FaxResult.File).
func (a *Adapter) ReadFile(ctx context.Context, name string) ([]byte, error) {
	return sandbox.ReadBinary(ctx, a.ast, name)
}
