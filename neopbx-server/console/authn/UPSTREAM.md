# Upstream

Written after neo-stk/neodesk `neodesk-server/console/authn` and the password and second
factor parts of `neodesk-server/auth` at commit 48f6d3f3d.

## What changed

- One package for sign-in: NeoDesk split password and second factor between `auth` and
  `console/authn`.
- Kept: the lockout per account and address (A68) and the limit per address, IPv6 counted per /64,
  the challenge between password and second factor, recovery codes, the switch that makes a second
  factor mandatory, disabled accounts refused.
- New: the `Factor` interface (TOTP now, passkeys later), `Identify` and `Access` as the
  pipeline seams, the CSRF binding, step-up (`RequireStepUp`, NeoDesk's `console/stepup`) and
  `SessionOnly`. bcrypt, JWT, the Node compatibility layer, device logins, OIDC and passkeys are not
  copied here.
