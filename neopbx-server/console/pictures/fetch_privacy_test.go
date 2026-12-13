package pictures

import (
	"errors"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
)

func TestPictureFetchErrorOmitsClaimPathAndQuery(t *testing.T) {
	_, err := (Fetcher{}).Fetch(t.Context(), "https://127.0.0.1/private-path?test=private-query")
	if !errors.Is(err, ssrfguard.ErrBlocked) || !errors.Is(err, ErrFetch) {
		t.Fatal("expected a blocked picture fetch")
	}
	if strings.Contains(err.Error(), "private-path") || strings.Contains(err.Error(), "private-query") {
		t.Fatal("the fetch error includes the picture address")
	}
}
