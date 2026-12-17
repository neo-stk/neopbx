package vmcall_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// The VM the boot test started (appliance/test/boot.sh):
//
//	NEOPBX_VM_URL       the console, https://127.0.0.1:PORT over QEMU's forward
//	NEOPBX_VM_PASSWORD  the owner's password; the owner is "owner"
//	NEOPBX_VM_SIP       the VM's SIP address on the tap network, 192.168.100.10:5060
//	NEOPBX_VM_PHONE_IP  the runner's address there, for the farm phones' SIP and RTP
func TestACallThroughTheVMImage(t *testing.T) {
	base := strings.TrimRight(os.Getenv("NEOPBX_VM_URL"), "/")
	if base == "" {
		t.Skip("no VM image: appliance/test/boot.sh sets NEOPBX_VM_URL")
	}
	sipAddr, phoneIP := os.Getenv("NEOPBX_VM_SIP"), os.Getenv("NEOPBX_VM_PHONE_IP")
	if sipAddr == "" || phoneIP == "" {
		t.Fatal("NEOPBX_VM_SIP and NEOPBX_VM_PHONE_IP name the tap network")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	c := newConsole(t, base)
	c.call(t, "POST", "/api/auth/login", map[string]any{"username": "owner", "password": os.Getenv("NEOPBX_VM_PASSWORD")}, nil)
	c.call(t, "POST", "/api/auth/step-up", map[string]any{"password": os.Getenv("NEOPBX_VM_PASSWORD")}, nil)
	var depts struct {
		Data struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		} `json:"data"`
	}
	c.call(t, "GET", "/api/departments", nil, &depts)
	if len(depts.Data.Items) == 0 {
		t.Fatal("no department after the setup")
	}

	phone := func(number, name string, tone float64) (*phonefarm.Phone, string) {
		t.Helper()
		var made struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		c.call(t, "POST", "/api/extensions", map[string]any{"number": number, "name": name, "department_id": depts.Data.Items[0].ID}, &made)
		c.call(t, "POST", "/api/devices", map[string]any{"extension_id": made.Data.ID, "name": name + "'s desk", "kind": "desk_phone"}, &made)
		device := made.Data.ID
		var sip struct {
			Data struct {
				User     string `json:"sip_username"`
				Password string `json:"sip_password"`
			} `json:"data"`
		}
		c.call(t, "POST", "/api/devices/"+device+"/password/reveal", map[string]any{}, &sip)
		p, err := phonefarm.NewPhone(phonefarm.Config{User: sip.Data.User, Password: sip.Data.Password, DisplayName: name,
			Registrar: sipAddr, IP: phoneIP, Transport: phonefarm.UDP, Tone: tone})
		if err != nil {
			t.Fatalf("%s's phone: %v", name, err)
		}
		t.Cleanup(func() {
			if t.Failed() {
				t.Logf("%s's phone:\n%s", name, p.Log())
			}
			_ = p.Close()
		})
		// The server writes a new device into Asterisk's configuration a
		// moment after it is made; until then Asterisk refuses the sign-in
		for deadline := time.Now().Add(time.Minute); ; {
			if err = p.Register(ctx); err == nil || time.Now().After(deadline) {
				break
			}
			time.Sleep(2 * time.Second)
		}
		if err != nil {
			t.Fatalf("%s's phone does not register at %s: %v", name, sipAddr, err)
		}
		c.waitOnline(ctx, t, device)
		return p, device
	}
	alice, _ := phone("201", "Alice", 1550)
	bob, _ := phone("202", "Bob", 2200)

	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	out, err := alice.Dial(ctx, "202")
	must(err)
	in, err := bob.WaitCall(ctx)
	must(err)
	must(in.Ring(ctx))
	must(out.WaitRinging(ctx))
	must(in.Answer(ctx))
	must(out.WaitAnswered(ctx))
	// The audio crosses the VM's Asterisk both ways, and nothing else is in it
	must(out.HearsOnly(ctx, bob.Tone()))
	must(in.HearsOnly(ctx, alice.Tone()))
	must(out.SendDTMF(ctx, "159#"))
	must(in.WaitDTMF(ctx, "159#"))
	must(in.Hangup(ctx))
	must(out.WaitEnded(ctx))
	must(alice.Unregister(ctx))
	must(bob.Unregister(ctx))
}

type console struct {
	base   string
	client *http.Client
}

func newConsole(t *testing.T, base string) *console {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	// The VM makes its own certificate at its first start
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} //nolint:gosec // the test's own VM
	return &console{base: base, client: &http.Client{Jar: jar, Transport: tr, Timeout: 30 * time.Second}}
}

// call sends one request with the session's CSRF token and reads the
// answer's JSON into out; anything but 2xx fails the test.
func (c *console) call(t *testing.T, method, path string, body, out any) {
	t.Helper()
	var state struct {
		Data struct {
			CSRF string `json:"csrf_token"`
		} `json:"data"`
	}
	if method != "GET" {
		c.get(t, "/api/auth/state", &state)
	}
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		in = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, in)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if state.Data.CSRF != "" {
		req.Header.Set("X-CSRF-Token", state.Data.CSRF)
	}
	res, err := c.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode/100 != 2 {
		t.Fatalf("%s %s answered %d: %s", method, path, res.StatusCode, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, data)
		}
	}
}

func (c *console) get(t *testing.T, path string, out any) { c.call(t, "GET", path, nil, out) }

// waitOnline waits until the console sees the device registered.
func (c *console) waitOnline(ctx context.Context, t *testing.T, device string) {
	t.Helper()
	last := "not listed"
	for {
		var regs struct {
			Data struct {
				Items []struct {
					DeviceID string `json:"device_id"`
					State    string `json:"state"`
				} `json:"items"`
			} `json:"data"`
		}
		c.get(t, "/api/devices/registrations", &regs)
		for _, r := range regs.Data.Items {
			if r.DeviceID == device {
				if last = r.State; last == "online" {
					return
				}
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("device %s is not online in the console (last: %s)", device, last)
		case <-time.After(500 * time.Millisecond):
		}
	}
}
