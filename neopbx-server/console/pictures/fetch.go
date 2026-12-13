package pictures

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
)

// FetchTimeout is how long a fetch may take, the body included.
const FetchTimeout = 10 * time.Second

// FetchRedirects is how many redirects a fetch follows, each to https.
const FetchRedirects = 2

// ErrFetch is a picture the server could not fetch: a refused address, a
// host that did not answer, an answer that is no picture.
var ErrFetch = errors.New("pictures: the picture could not be fetched")

// Fetcher fetches the picture a provider names.
type Fetcher struct {
	// Policy is where the fetch may connect: the provider's allowed
	// networks.
	Policy        ssrfguard.Policy
	ProviderHosts []string
	// Timeout is FetchTimeout when zero.
	Timeout time.Duration
	// TLS is the TLS configuration, nil for the system's (or SetTestTLS).
	TLS *tls.Config
}

// testTLS is the TLS configuration of fetches without their own, nil for
// the system's (SetTestTLS).
var testTLS atomic.Pointer[tls.Config]

// SetTestTLS makes fetches without a TLS configuration of their own use
// c; nil goes back to the system's. Tests set it to trust their picture
// server.
func SetTestTLS(c *tls.Config) { testTLS.Store(c) }

// dataPrefixes are the data: addresses decoded in place. SVG is not
// among them: it can carry script.
var dataPrefixes = []string{"data:image/png;base64,", "data:image/jpeg;base64,", "data:image/webp;base64,", "data:image/gif;base64,"}

// Fetch reads the picture of a claim: a data: address is decoded in place,
// an https address is fetched through ssrfguard with at most
// FetchRedirects redirects, each to https, within the timeout and
// MaxFetchBytes. Anything else is ErrType (a data: address of another
// type) or ErrFetch.
func (f Fetcher) Fetch(ctx context.Context, raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if lower := strings.ToLower(raw); strings.HasPrefix(lower, "data:") {
		for _, p := range dataPrefixes {
			if strings.HasPrefix(lower, p) {
				return decodeData(raw[len(p):])
			}
		}
		return nil, ErrType
	}
	u, err := ssrfguard.CheckURL(raw, false)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFetch, err)
	}
	timeout := f.Timeout
	if timeout <= 0 {
		timeout = FetchTimeout
	}
	client := ssrfguard.Policy{}.HTTPClient(timeout)
	transport := client.Transport.(*http.Transport)
	publicDial := transport.DialContext
	provider := f.Policy.Dialer(timeout)
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		for _, allowed := range f.ProviderHosts {
			if strings.EqualFold(host, allowed) {
				return provider.DialContext(ctx, network, address)
			}
		}
		return publicDial(ctx, network, address)
	}
	// The transport writes its protocols into the configuration it gets, so
	// each fetch has a copy: two pictures are fetched at the same moment.
	if tc := f.TLS; tc != nil {
		transport.TLSClientConfig = tc.Clone()
	} else if tc := testTLS.Load(); tc != nil {
		transport.TLSClientConfig = tc.Clone()
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > FetchRedirects {
			return fmt.Errorf("%w: too many redirects", ErrFetch)
		}
		if req.URL.Scheme != "https" {
			return fmt.Errorf("%w: a redirect to %s", ErrFetch, req.URL.Scheme)
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ErrFetch
	}
	req.Header.Set("Accept", "image/jpeg, image/png, image/webp, image/gif")
	res, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ssrfguard.ErrBlocked) {
			return nil, fmt.Errorf("%w: %w", ErrFetch, ssrfguard.ErrBlocked)
		}
		var requestError *url.Error
		if errors.As(err, &requestError) {
			if errors.Is(requestError.Err, ErrFetch) {
				return nil, requestError.Err
			}
			switch requestError.Err.(type) {
			case net.Error, *tls.CertificateVerificationError:
				return nil, fmt.Errorf("%w: %w", ErrFetch, requestError.Err)
			}
		}
		return nil, ErrFetch
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: HTTP %d", ErrFetch, res.StatusCode)
	}
	if res.ContentLength > MaxFetchBytes {
		return nil, ErrTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, MaxFetchBytes+1))
	if err == nil && ctx.Err() != nil {
		// The time ran out while the body came: a cut body is no picture
		err = ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFetch, err)
	}
	if len(data) > MaxFetchBytes {
		return nil, ErrTooLarge
	}
	return data, nil
}

func decodeData(payload string) ([]byte, error) {
	if base64.StdEncoding.DecodedLen(len(payload)) > MaxFetchBytes+3 {
		return nil, ErrTooLarge
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(payload); err == nil {
			if len(b) > MaxFetchBytes {
				return nil, ErrTooLarge
			}
			return b, nil
		}
	}
	return nil, ErrBroken
}
