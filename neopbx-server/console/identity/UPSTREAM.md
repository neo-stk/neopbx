# Upstream

Written after neo-stk/neodesk `neodesk-server/console/routes/auth/oidc.go`,
`console/authn/oidc.go`, `console/routes/settings/directory.go` and the role mapping in
`auth/oidc.go` and `auth/ldap.go` at commit 48f6d3f3d.

## What changed

- Several OpenID Connect providers instead of one, each a row of `oidc_providers`.
- Sign-ins in progress are rows of `oidc_sign_ins` (hash of the state, nonce, sealed PKCE
  verifier), so they survive a restart and work on every instance of a database.
- An account is found by provider and sub, not by its name. NeoDesk matched the name, which let a
  provider that lets people choose their name take over an account.
- Linking a local account by a verified e-mail address is new; it never links an account with a
  system role.
- Group maps give roles per department and, for the owner only, system roles.
- The client secret and the bind password are sealed with the server secret.
- No Node compatibility: the signal server proxy, the one-time code exchange between two ports and
  the RustDesk desktop flow are gone.
