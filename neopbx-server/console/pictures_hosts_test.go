package console

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func TestProviderPicturePrivateNetworksStayWithProviderHosts(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		var images *pictures.Service
		server := newServerWith(t, db, nil, func(options *Options) { images = options.Pictures })
		owner := server.setup()
		owner.stepUp(ownerPassword)
		provider := idp(t, server)
		id := addProvider(t, owner, provider, nil)
		var redirects, other atomic.Int32
		host := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			if request.URL.Path == "/redirect" {
				redirects.Add(1)
				http.Redirect(writer, request, "https://"+strings.Replace(request.Host, "127.0.0.1", "localhost", 1)+"/other", http.StatusFound)
				return
			}
			other.Add(1)
			writer.WriteHeader(http.StatusNotFound)
		}))
		defer host.Close()
		config := host.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
		config.ServerName = "127.0.0.1"
		pictures.SetTestTLS(config)
		defer pictures.SetTestTLS(nil)
		otherHost := strings.Replace(host.URL, "127.0.0.1", "localhost", 1)
		signIn := func(address string) {
			t.Helper()
			person := mira
			person.Picture = address
			browser := server.client("192.0.2.41")
			providerSignIn(t, browser, provider, id, person).want(t, http.StatusFound, "sign in")
			browser.do("GET", "/api/me", nil).want(t, http.StatusOK, "signed in")
			images.Wait()
		}
		for _, address := range []string{otherHost + "/other", host.URL + "/redirect"} {
			signIn(address)
			if got := other.Swap(0); got != 0 {
				t.Errorf("unexpected requests to a different private host: %d", got)
			}
		}
		if got := redirects.Load(); got != 1 {
			t.Errorf("requests to the provider host: %d, want 1", got)
		}
		server.clock.Add(time.Second)
		owner.do("PATCH", "/api/settings/oidc/providers/"+id, map[string]any{"end_session_url": otherHost + "/logout"}).want(t, 200, "set endpoint")
		signIn(otherHost + "/avatar")
		if got := other.Load(); got != 1 {
			t.Errorf("requests to a configured endpoint host: %d, want 1", got)
		}
	})
}
