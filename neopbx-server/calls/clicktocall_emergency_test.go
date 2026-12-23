//go:build calls

package calls_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/admintoken"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// Click to call to 112 while the database answers nothing any more once the
// request is signed in: the person's phone rings at once, and the emergency
// service is on the line as soon as they answer. The audit entry follows when
// the database is back (#2937).
func TestClickToCallToAnEmergencyNumberDoesNotWaitForTheDatabase(t *testing.T) {
	t.Parallel()
	const password = "test-only-trunk-password"
	s := startRealnetServer(t, password)
	sim := s.pbx.Carrier
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	settings, _ := json.Marshal(map[string]any{
		"mode": "register", "host": sim.ProviderDomain(), "outbound_proxy": sim.IP(), "outbound_proxy_port": 5060,
		"username": realnetLogin, "auth_username": realnetLogin, "from_domain": sim.ProviderDomain(),
		"caller_id_mode": "pai", "number_format": "national",
	})
	if code, out, errOut := s.cli(string(settings)+"\n"+password+"\n", "trunks", "create", "--name", "Provider", "--template", "generic", "--transport", "udp",
		"--numbers", realnetMain, "--main-number", realnetMain, "--settings-stdin", "--password-stdin", "--value", "id"); code != 0 {
		t.Fatalf("trunks create: %d %s %s", code, out, errOut)
	}
	must(t, sim.WaitRegistered(ctx, realnetLogin+"@"+sim.ProviderDomain()))

	owner, _, err := authn.FindAccount(ctx, s.db, "owner")
	must(t, err)
	main, err := access.DefaultDepartment(ctx, s.db)
	must(t, err)
	var device int64
	var sip string
	must(t, s.db.InTx(ctx, func(tx *store.Tx) error {
		ext, err := s.calls.CreateExtension(ctx, tx, calling.Extension{Number: "201", DepartmentID: main, Name: "Alice Example", Enabled: true, AccountID: &owner.ID})
		if err != nil {
			return err
		}
		device, sip, err = s.calls.CreateDevice(ctx, tx, calling.Device{ExtensionID: ext, Name: "Desk", Kind: calling.DeviceDeskPhone, Enabled: true})
		return err
	}))
	s.calls.Changed()
	token, _, err := admintoken.NewStore(s.db, nil).Create(ctx, admintoken.New{AccountID: owner.ID, Name: "Browser", Purpose: admintoken.PurposeClickToCall,
		ExpiresAt: time.Now().Add(time.Hour)})
	must(t, err)
	phone, err := phonefarm.NewPhone(phonefarm.Config{User: "dev-" + strconv.FormatInt(device, 10), Password: sip,
		Registrar: s.pbx.Asterisk.IP + ":5060", IP: s.pbx.Sandbox.IP, Tone: phonefarm.Tones[0], DisplayName: "Alice"})
	must(t, err)
	defer phone.Close()
	for {
		try, done := context.WithTimeout(ctx, 5*time.Second)
		err := phone.Register(try)
		done()
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
	}

	// Asterisk loads the new device: it answers late meanwhile, and only the
	// database is to stand still here
	_, err = s.svc.Apply(ctx)
	must(t, err)
	for quick := 0; quick < 5; time.Sleep(100 * time.Millisecond) {
		asked := time.Now()
		if _, err := s.pbx.Asterisk.CLI(ctx, "pjsip show endpoint dev-"+strconv.FormatInt(device, 10)); err != nil || time.Since(asked) > 500*time.Millisecond {
			quick = 0
			continue
		}
		quick++
	}

	free := make(chan struct{})
	release := sync.OnceFunc(func() { close(free) })
	defer release()
	restore := s.db.SetQueryHook(func(qctx context.Context, _ string) {
		if stack := debug.Stack(); bytes.Contains(stack, []byte("http.(*conn).serve")) && !bytes.Contains(stack, []byte("clicktocall.(*handlers)")) {
			return // the request signs in
		}
		select {
		case <-free:
		case <-qctx.Done():
		}
	})
	defer restore()
	s.calls.Directory().Invalidate() // a change the server cannot read
	asked := time.Now()
	answered := make(chan string, 1)
	go func() {
		req, _ := http.NewRequestWithContext(ctx, "POST", s.url+"/api/clicktocall/call", strings.NewReader(`{"number":"112"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			answered <- err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		answered <- strconv.Itoa(resp.StatusCode) + " " + string(b)
	}()
	ringCtx, done := context.WithTimeout(ctx, 10*time.Second)
	defer done()
	in, err := phone.WaitCall(ringCtx)
	if err != nil {
		t.Fatalf("the phone does not ring while the database stands still: %v", err)
	}
	rang := time.Since(asked)
	picked := time.Now()
	must(t, in.Answer(ctx))
	must(t, in.Hears(ctx, carriersim.EmergencyTone))
	heard := time.Since(picked)
	t.Logf("the phone rings %v after the click, the emergency service is heard %v after it answered", rang, heard)
	if rang > 1500*time.Millisecond || heard > 1500*time.Millisecond {
		t.Errorf("the phone rang after %v, and the emergency service was heard %v after it answered", rang, heard)
	}
	select {
	case a := <-answered:
		if !strings.HasPrefix(a, "201 ") {
			t.Errorf("the answer: %s", a)
		}
	case <-time.After(5 * time.Second):
		t.Error("the request is not answered while the database stands still")
	}
	release()
	must(t, in.Hangup(ctx))
	for n := 0; n == 0; time.Sleep(50 * time.Millisecond) {
		must(t, s.db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'call.started'`).Scan(&n))
	}
}
