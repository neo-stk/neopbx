# Upstream

Written after neo-stk/neodesk `neodesk-server/console/routes/auth/oidc.go` (authorize,
callback, session) and `console/routes/settings/routes.go` (the OIDC and directory settings) at
commit 48f6d3f3d.

Changed: one server answers the whole flow (no signal server, no one-time code between two
ports); the state cookie is checked before anything else; settings are per provider and the
secrets are write-only; the directory test takes unsaved values; a step-up through the provider is
new.
