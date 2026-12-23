package lookup

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The end of a sign-in (#2851): signing out, deleting a provider and every
// change that ends its sign-in forget the tokens first and then tell the
// provider, at its revocation address (RFC 7009). The address is a setting
// or comes from the provider's metadata (RFC 8414), and is always on the
// host of the token address, because the client's secret and the refresh
// token go there and nowhere else.

// revokeTimeout is how long telling a provider may take altogether.
const revokeTimeout = 8 * time.Second

// What became of a sign-in at the provider.
const (
	// RevokeNone: there was no sign-in to end.
	RevokeNone = "none"
	// Revoked: the provider ended it.
	Revoked = "done"
	// RevokeFailed: the provider did not answer or refused.
	RevokeFailed = "failed"
	// RevokeNoAddress: neither the settings nor the provider's metadata name
	// an address for it.
	RevokeNoAddress = "no_address"
)

// Ended is a sign-in the store forgot, with the settings it was made with.
type Ended struct {
	provider Provider
	sealed   string
}

// endOf is the sign-in that old had and that the change to now ends.
func endOf(old, now Provider) Ended {
	if old.OAuth == nil || old.OAuth.SealedTokens == "" || now.AuthKind == AuthOAuth2 && sameSignIn(old, now) {
		return Ended{}
	}
	return Ended{provider: old, sealed: old.OAuth.SealedTokens}
}

// lockOAuth waits for a renewal that is storing its tokens and keeps
// others off until tx ends, so what is read next is what is forgotten.
func lockOAuth(ctx context.Context, tx *store.Tx, id int64) error {
	_, err := tx.Exec(ctx, `UPDATE lookup_provider_oauth SET revision = revision WHERE provider_id = ?`, id)
	return err
}

// SignOut forgets a provider's tokens. Hand what it answers to Revoke once
// the transaction is through.
func SignOut(ctx context.Context, tx *store.Tx, id int64) (Ended, error) {
	if err := lockOAuth(ctx, tx, id); err != nil {
		return Ended{}, err
	}
	old, err := Get(ctx, tx, id)
	if err != nil {
		return Ended{}, err
	}
	_, err = tx.Exec(ctx, `UPDATE lookup_provider_oauth SET tokens = '', signed_in_at = NULL, signed_in_by = '', error = '',
		error_at = NULL, revision = revision + 1 WHERE provider_id = ?`, id)
	return endOf(old, Provider{}), err
}

// Revoke tells the provider that a sign-in is over, and answers what became
// of it there. It goes on when the request that asked for it is cancelled.
func (s *Service) Revoke(ctx context.Context, e Ended) string {
	if e.sealed == "" {
		return RevokeNone
	}
	p := e.provider
	t, err := s.openTokens(p)
	if err != nil {
		s.log.Warn("lookup: the ended sign-in at a provider does not open", "provider", p.ID, "err", err)
		return RevokeFailed
	}
	s.oauthMu.Lock()
	if st := s.oauth[p.ID]; st != nil && st.revision == p.OAuth.Revision {
		if st.unsaved {
			// The store never got the newest ones
			t = st.tok
		}
		delete(s.oauth, p.ID)
	}
	s.oauthMu.Unlock()
	return s.revoke(ctx, p, t)
}

func (s *Service) revoke(ctx context.Context, p Provider, t oauthTokens) string {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), revokeTimeout)
	defer cancel()
	target := p.OAuth.RevokeURL
	if target == "" && p.OAuth.Issuer != "" {
		m, err := s.metadata(ctx, p)
		if err != nil {
			s.log.Warn("lookup: a provider's metadata", "provider", p.ID, "err", err)
			return RevokeFailed
		}
		if p.OAuth.revokesAt(m.RevocationEndpoint, len(p.AllowedNetworks) > 0) {
			target = m.RevocationEndpoint
		}
	}
	if target == "" {
		return RevokeNoAddress
	}
	outcome := Revoked
	// The refresh token first: it is the one that lives on, and its end
	// ends the access token at most providers
	for _, x := range []struct{ hint, token string }{{"refresh_token", t.Refresh}, {"access_token", t.Access}} {
		if x.token == "" {
			continue
		}
		code, raw, err := s.clientPost(ctx, p, target, url.Values{"token": {x.token}, "token_type_hint": {x.hint}})
		if err == nil && (code < 200 || code > 299) {
			var a tokenAnswer
			_ = json.Unmarshal(raw, &a)
			if a.Error == "unsupported_token_type" && x.hint == "access_token" && t.Refresh != "" {
				continue
			}
			err = &Failure{Code: FailStatus, Status: code}
		}
		if err != nil {
			s.log.Warn("lookup: a provider did not end a sign-in", "provider", p.ID, "token", x.hint, "err", err)
			outcome = RevokeFailed
		}
	}
	return outcome
}

// revokeLeftover ends tokens that came after their sign-in was over. When
// somebody signed in meanwhile it leaves them: some providers end all of a
// client's tokens with one.
func (s *Service) revokeLeftover(p Provider, t oauthTokens) {
	ctx, cancel := context.WithTimeout(context.Background(), revokeTimeout)
	defer cancel()
	now, err := Get(ctx, s.db, p.ID)
	if err != nil && !errors.Is(err, ErrNotFound) || err == nil && now.OAuth != nil && now.OAuth.SealedTokens != "" {
		return
	}
	s.revoke(ctx, p, t)
}

// revokesAt reports whether raw can be the revocation address: a good
// address on the host of the token address.
func (o OAuth) revokesAt(raw string, allowHTTP bool) bool {
	_, err := ssrfguard.CheckURL(raw, allowHTTP)
	return err == nil && len(raw) <= 1000 && origin(raw) == origin(o.TokenURL)
}

// metadata is what a provider says about itself (RFC 8414).
type metadata struct {
	Issuer             string `json:"issuer"`
	RevocationEndpoint string `json:"revocation_endpoint"`
	// NamesIssuer: its answers always hold iss (RFC 9207).
	NamesIssuer bool `json:"authorization_response_iss_parameter_supported"`
}

// metadata reads the metadata of the provider's issuer at the address of
// RFC 8414, else at OpenID Connect's, through the address check and
// without following a redirect.
func (s *Service) metadata(ctx context.Context, p Provider) (metadata, error) {
	ctx, cancel := context.WithTimeout(ctx, tokenTimeout)
	defer cancel()
	u, err := url.Parse(p.OAuth.Issuer)
	if err != nil {
		return metadata{}, ErrOAuthURL
	}
	host, path := u.Scheme+"://"+u.Host, strings.TrimRight(u.EscapedPath(), "/")
	var m metadata
	for _, target := range []string{host + "/.well-known/oauth-authorization-server" + path, host + path + "/.well-known/openid-configuration"} {
		if m, err = s.metadataAt(ctx, p, target); err == nil {
			return m, nil
		}
	}
	return metadata{}, err
}

func (s *Service) metadataAt(ctx context.Context, p Provider, target string) (metadata, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return metadata{}, ErrOAuthURL
	}
	req.Header.Set("User-Agent", "NeoPBX lookup")
	req.Header.Set("Accept", "application/json")
	res, err := s.tokenClient(p).Do(req)
	if err != nil {
		return metadata{}, classify(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return metadata{}, &Failure{Code: FailStatus, Status: res.StatusCode}
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxTokenAnswer))
	if err != nil {
		return metadata{}, classify(err)
	}
	var m metadata
	if json.Unmarshal(raw, &m) != nil || m.Issuer != p.OAuth.Issuer {
		return metadata{}, &Failure{Code: FailAnswer, Err: errors.New("lookup: the metadata is not the issuer's")}
	}
	return m, nil
}
