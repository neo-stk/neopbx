package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/neo-stk/neopbx/relay"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, log); err != nil {
		log.Error("relay stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger) error {
	var master []byte
	if path := os.Getenv("NEOPBX_RELAY_MASTER_KEY_FILE"); path != "" {
		var err error
		master, err = os.ReadFile(path)
		if err != nil {
			return errors.New("cannot read relay master key file")
		}
	} else {
		master = make([]byte, 32)
		rand.Read(master)
		log.Warn("relay master key is temporary")
	}
	apns, err := apple()
	if err != nil {
		return err
	}
	fcm, err := google()
	if err != nil {
		return err
	}
	trusted, err := parseProxies(os.Getenv("NEOPBX_RELAY_TRUSTED_PROXIES"))
	if err != nil {
		return err
	}
	limits, err := parseLimits(os.Getenv)
	if err != nil {
		return err
	}
	svc, err := relay.New(relay.Options{MasterKey: master, TrustedProxies: trusted, Limits: limits,
		RegistrationKey: os.Getenv("NEOPBX_RELAY_REGISTRATION_KEY"), APNS: apns, FCM: fcm, Log: log})
	if err != nil {
		return err
	}
	addr := os.Getenv("NEOPBX_RELAY_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:3379"
	}
	s := &http.Server{Addr: addr, Handler: svc.Handler(), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second,
		WriteTimeout: 12 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	tlsCert, tlsKey := os.Getenv("NEOPBX_RELAY_TLS_CERT_FILE"), os.Getenv("NEOPBX_RELAY_TLS_KEY_FILE")
	if (tlsCert == "") != (tlsKey == "") {
		return errors.New("relay TLS needs both a certificate and a key")
	}
	stopped := make(chan error, 1)
	go func() {
		log.Info("relay listening", "address", addr, "ios_voip", apns != nil, "ios_alert", apns != nil, "android", fcm != nil)
		if tlsCert != "" {
			stopped <- s.ListenAndServeTLS(tlsCert, tlsKey)
		} else {
			stopped <- s.ListenAndServe()
		}
	}()
	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
		wait, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return s.Shutdown(wait)
	}
}

// parseLimits reads the operator's limits. Unset values keep the defaults.
func parseLimits(env func(string) string) (relay.Limits, error) {
	var l relay.Limits
	for _, v := range []struct {
		name string
		to   *float64
	}{
		{"NEOPBX_RELAY_WAKES_PER_SECOND", &l.WakesPerSecond},
		{"NEOPBX_RELAY_SOURCE_WAKES_PER_SECOND", &l.SourceWakesPerSecond},
		{"NEOPBX_RELAY_SERVER_WAKES_PER_SECOND", &l.ServerWakesPerSecond},
		{"NEOPBX_RELAY_SOURCE_REGISTRATIONS_PER_HOUR", &l.SourceRegistrationsPerHour},
	} {
		text := strings.TrimSpace(env(v.name))
		if text == "" {
			continue
		}
		n, err := strconv.ParseFloat(text, 64)
		if err != nil || !(n > 0) || n > 1e6 {
			return relay.Limits{}, fmt.Errorf("%s must be a positive number", v.name)
		}
		*v.to = n
	}
	return l, nil
}

func parseProxies(value string) ([]netip.Prefix, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var out []netip.Prefix
	for _, entry := range strings.Split(value, ",") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(entry))
		if err != nil || prefix.Bits() == 0 {
			return nil, errors.New("invalid trusted proxy network")
		}
		out = append(out, prefix.Masked())
	}
	return out, nil
}

func apple() (relay.Delivery, error) {
	file := os.Getenv("NEOPBX_RELAY_APNS_KEY_FILE")
	if file == "" {
		return nil, nil
	}
	key, err := os.ReadFile(file)
	if err != nil {
		return nil, errors.New("cannot read APNs key file")
	}
	environment := os.Getenv("NEOPBX_RELAY_APNS_ENVIRONMENT")
	endpoint := relay.APNSProduction
	switch environment {
	case "", "production":
	case "sandbox":
		endpoint = relay.APNSSandbox
	default:
		return nil, errors.New("invalid APNs environment")
	}
	bundle := os.Getenv("NEOPBX_RELAY_APNS_BUNDLE_ID")
	if bundle == "" {
		bundle = "org.neopbx.app"
	}
	return relay.NewAPNS(relay.APNSOptions{Endpoint: endpoint, TeamID: os.Getenv("NEOPBX_RELAY_APNS_TEAM_ID"),
		KeyID: os.Getenv("NEOPBX_RELAY_APNS_KEY_ID"), BundleID: bundle, PrivateKey: key})
}

func google() (relay.Delivery, error) {
	file := os.Getenv("NEOPBX_RELAY_FCM_ACCOUNT_FILE")
	if file == "" {
		return nil, nil
	}
	key, err := os.ReadFile(file)
	if err != nil {
		return nil, errors.New("cannot read FCM account file")
	}
	return relay.NewFCM(relay.FCMOptions{ServiceAccount: key, PackageID: os.Getenv("NEOPBX_RELAY_FCM_PACKAGE_ID")})
}
