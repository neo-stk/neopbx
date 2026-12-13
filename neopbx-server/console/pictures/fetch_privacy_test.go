package pictures

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
)

func TestPictureFetchErrorOmitsClaimPathAndQuery(t *testing.T) {
	const path = "/private-path?test=private-query"
	check := func(err error) {
		t.Helper()
		if !errors.Is(err, ErrFetch) {
			t.Fatal("expected a failed picture fetch")
		}
		if strings.Contains(err.Error(), "private-path") || strings.Contains(err.Error(), "private-query") {
			t.Fatal("the fetch error includes the picture address")
		}
	}
	server, fetcher := pictureHost(t, func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Location", "/%zz"+path)
		response.WriteHeader(http.StatusFound)
	})
	_, err := (Fetcher{}).Fetch(t.Context(), server.URL+path)
	check(err)
	if !errors.Is(err, ssrfguard.ErrBlocked) {
		t.Error("missing network policy refusal")
	}
	expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	_, err = fetcher.Fetch(expired, server.URL+path)
	check(err)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "deadline exceeded") {
		t.Error("missing timeout cause")
	}
	_, err = fetcher.Fetch(t.Context(), server.URL+path)
	check(err)
	fetcher.TLS = &tls.Config{ServerName: "wrong.example"}
	_, err = fetcher.Fetch(t.Context(), server.URL+path)
	check(err)
	var certificate *tls.CertificateVerificationError
	if !errors.As(err, &certificate) || !strings.Contains(err.Error(), "certificate") {
		t.Error("missing certificate cause")
	}
}
