# Where the public page helpers comes from

Copied from neo-stk/neodesk, `web-ui/src/lib/public`, at commit 48f6d3f3d. Kept as NeoPBX's own code from here on: a fix
that NeoDesk gets later is copied over by hand.

Kept for the error pages and the public layout: `ErrorPage`, `ErrorView`, `boot.svelte.ts`,
`server-error.ts`, `returnUrl.ts`. Downloads, the "Powered by" badge, the promo panel, the code
pages and the other NeoDesk-only public pages are gone. What changed:

- `ErrorPage` learns from the boot object (`signed_in`, `app_name`) whether there is a session,
  instead of asking `/api/auth/login-page`.
- `server-error.ts` reads `<meta name="neopbx-error">`.
- `ErrorView` shows the role by the name the server sends.
- `returnUrl.ts` also refuses the setup and the password link page as a way back, and no longer
  knows NeoDesk's `/app` and `/remote` prefixes.

The sign-in page started from NeoDesk's `LoginView.svelte` and `login.ts`, and the password link
page from NeoDesk's `routes/(public)/set-password/+page.svelte`, with the same look and
behaviour:

- `LoginView.svelte`: the password step, the second step with the authenticator code or a recovery
  code (the sixth digit sends it), the set-up of a required second factor with its recovery codes,
  the notice why a session ended, the way back to `?return=`, and (added back for NeoPBX's
  identity part) one button per OpenID Connect provider and the provider's refusal from
  `?error=`. Cut: passkeys, SAML, the
  promo panel and wallpaper classes, the desktop mode, `?username=`, the required password change,
  the attestation badge, the client fingerprint, the demo mode. New: the page asks
  `GET /api/auth/state` itself and goes on to the setup or the console.
- `login.ts`: the address (`return`, `expired`, `reason`), the refusal sentences, the code digits;
  new is the password rule of the server (`#lib/account/password-rules.ts`). Cut: the SSO rules and codes.
- `PublicFrame.svelte` replaces NeoDesk's `LoginBrand` and `DownloadFrame`: one frame with the logo,
  the heading, the language menu and the accessibility panel for all three pages.
- `PasswordField.svelte` replaces NeoDesk's `people/PasswordField.svelte` for these pages, without
  the strength meter.
- `SetPasswordView.svelte` and `link-token.ts`: the link page without the reset by mail and the
  link's end date, which NeoPBX's answer does not carry.
- `SetupView.svelte` is new: NeoDesk makes its first admin from the installer's password, NeoPBX
  asks for the owner and the company name on the first visit.
