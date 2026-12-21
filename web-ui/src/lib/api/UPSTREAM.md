# Where the API client comes from

Copied from neo-stk/neodesk, `web-ui/src/lib/api`, at commit 48f6d3f3d. Kept as NeoPBX's own code from here on: a fix
that NeoDesk gets later is copied over by hand.

Only `client.ts`, `console.ts`, `impersonation.ts` and `accessibility.ts` were kept; every area file
of NeoDesk is gone. What changed:

- `client.ts`: no Node/Express layer: no `{}` body for empty writes, no login-redirect detection, no
  English message matching. Errors come as `{ success: false, error, code, permission }`; a refused
  CSRF token is `code: "csrf_invalid"`. `wrapped()` and `Ok` require `success: true`. The lenient
  `BoolLike`, `NumLike` and `Text` schemas are gone. Headers are `X-NeoPBX-Background` and
  `X-NeoPBX-Viewing-As`. A 403 `second_factor_enrolment_required` sends the console to the sign-in
  page, which sets the required second factor up.
- `console.ts`: the NeoPBX bootstrap schema (API-NEEDS.md).
- `impersonation.ts`: only what the Sign in as bar needs (extend, stop, the tab channel).
- `signin.ts` is written for NeoPBX after NeoDesk's `signin.ts` and `passwordlinks.ts`: the calls
  of the sign-in page, the first-run setup and the password link page in NeoPBX's shapes
  (`neopbx-server/openapi/openapi.json`). NeoDesk's login page answer, OIDC, SAML, passkeys, the
  client fingerprint, the reset by mail and the required password change are not part of it.
