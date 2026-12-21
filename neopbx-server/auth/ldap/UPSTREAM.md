# Upstream

Written after neo-stk/neodesk `neodesk-server/auth/ldap.go` and its fake directory
(`ldap_fake_test.go`) at commit 48f6d3f3d.

## What changed

- Certificate verification is always on unless the admin turns it off; an extra CA certificate
  can be given. TLS 1.2 is the lowest version.
- The connection goes through a dialer the caller gives (console/ssrfguard), so the directory's
  address is checked at connect.
- The search refuses a filter that finds more than one person.
- The placeholders are `{username}` and `{dn}` (NeoDesk wrote `{{username}}`).
- Role mapping lives in console/identity, by department; this package only answers the person's
  groups and `GroupMatches` (same matching rules: a DN of several parts matches that DN, a name or
  single CN matches the group's CN or the group name a search found).
- The fake directory moved to `internal/fakeldap` and learned StartTLS, LDAPS, and the and, or,
  not and present filters.
