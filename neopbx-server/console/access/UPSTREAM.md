# Upstream

Written after neo-stk/neodesk `neodesk-server/console/access` at commit 48f6d3f3d (`policy.go`,
`policy_resolve.go`, `scope.go`, `nav.go`, `catalog.go`).

## What changed

- Kept the model: role permissions with overrides under a ceiling, panel access per section with
  account rows over role rows, the navigation built on the server and filtered by permission and
  panel level.
- New: departments. Department roles come through memberships, and `Grants.Scope` and
  `Grants.HasIn` answer for a department; NeoDesk's organisation and device scopes are gone.
- Panel access only lowers what permissions allow. NeoDesk's group rows, JavaScript value
  handling and client feature flags are not copied.
- The navigation lists NeoPBX's sections and pages.
