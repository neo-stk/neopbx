package main

import (
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/config"
	"github.com/neo-stk/neopbx/neopbx-server/internal/testports"
)

// The phones' own listeners serve only /provisioning/: the HTTPS one asks
// every client for its certificate, the plain one gives no secret.
func TestThePhonesListenersServeOnlyProvisioningAndAskForACertificate(t *testing.T) {
	isolate(t)
	base := testports.Block(t, []int{0, 1}, nil)
	t.Setenv("NEOPBX_PROVISIONING_PORT", fmt.Sprint(base))
	t.Setenv("NEOPBX_PROVISIONING_HTTP_PORT", fmt.Sprint(base+1))
	t.Setenv("NEOPBX_PUBLIC_HOST", "pbx.example.com")
	addr, _, stop, exit := startServer(t, "-metrics=off")

	asked := false
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: "pbx.example.com",
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			asked = true
			return &tls.Certificate{}, nil
		}}}}
	get := func(c *http.Client, url string) (int, string) {
		t.Helper()
		res, err := c.Get(url)
		if err != nil {
			t.Fatalf("GET %s: %v", url, err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}
	https := fmt.Sprintf("https://127.0.0.1:%d", base)
	if code, _ := get(client, https+"/provisioning/mac/y000000000096.cfg"); code != 200 {
		t.Errorf("a placeholder over the phones' HTTPS: %d", code)
	}
	if !asked {
		t.Error("the phones' HTTPS port did not ask for a client certificate")
	}
	for _, path := range []string{"/api/health", "/", "/login", "/provisioning/../api/health"} {
		if code, _ := get(client, https+path); code != 404 {
			t.Errorf("%s on the phones' HTTPS port: %d", path, code)
		}
	}
	plain := fmt.Sprintf("http://127.0.0.1:%d", base+1)
	if code, _ := get(http.DefaultClient, plain+"/provisioning/mac/y000000000096.cfg"); code != 200 {
		t.Errorf("a placeholder over the phones' HTTP: %d", code)
	}
	if code, _ := get(http.DefaultClient, plain+"/api/health"); code != 404 {
		t.Errorf("the API on the phones' HTTP port: %d", code)
	}
	// The browser's port does not ask for a client certificate
	if res, err := http.Get("http://" + addr + "/api/health"); err != nil || res.StatusCode != 200 {
		t.Errorf("the console's port: %v %v", res, err)
	} else {
		res.Body.Close()
	}
	close(stop)
	if code := waitExit(t, exit); code != exitOK {
		t.Errorf("exit %d", code)
	}
}

func TestThePortCheckKnowsThePhonesPorts(t *testing.T) {
	cfg, err := config.Load(func(k string) string {
		return map[string]string{"NEOPBX_PORT": "3377", "NEOPBX_PROVISIONING_PORT": "3377"}[k]
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkPorts(startListeners(cfg)); err == nil || !strings.Contains(err.Error(), "NEOPBX_PROVISIONING_PORT") {
		t.Errorf("the phones' port on the console's: %v", err)
	}
}

func TestThePortCheckKnowsTheMeetingsPorts(t *testing.T) {
	env := map[string]string{"NEOPBX_PORT": "3376", "NEOPBX_MEETINGS_EVENTS_PORT": "3376"}
	load := func() *config.Config {
		cfg, err := config.Load(func(k string) string { return env[k] }, nil)
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	if err := checkPorts(startListeners(load())); err != nil {
		t.Errorf("meetings are off, so their port is not taken: %v", err)
	}
	env["NEOPBX_MEETINGS"] = "on"
	if err := checkPorts(startListeners(load())); err == nil || !strings.Contains(err.Error(), "NEOPBX_MEETINGS_EVENTS_PORT") {
		t.Errorf("the SFU's events on the console's port: %v", err)
	}
}
