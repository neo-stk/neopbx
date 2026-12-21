# Upstream

Written after neo-stk/neodesk `neodesk-server/auth/oidc.go` and `oidc_url.go` at commit
48f6d3f3d.

## What changed

- The ID token is verified: a JWS with one signature in an asymmetric algorithm (never `none` or
  an HMAC), checked with the provider's JWKS (read again once when a token names an unknown key).
  NeoDesk read the payload without checking the signature and relied on TLS to the token endpoint.
- iss, aud, azp, exp, iat, nonce, sub and, for a step-up, auth_time are all checked. The userinfo
  answer must name the same sub.
- The client keeps no state. NeoDesk's in-memory and cluster KV of states, one-time codes and the
  RustDesk desktop client's polling flow are gone; console/identity stores the sign-ins in the
  database instead.
- Discovery must name the issuer it was asked for, and the JWKS endpoint.
- The client secret goes as HTTP Basic, or in the form when the provider only takes that.
- Group to role mapping, account provisioning and the panel's split-port redirect are not here:
  console/identity maps groups to roles and departments; there is one port.
- The HTTP client comes from the caller (console/ssrfguard), so every request of a provider is
  checked at connect.
