# Upstream

Written new for NeoPBX after neo-stk/neodesk `neodesk-server/console/csrf` at commit 48f6d3f3d.

NeoDesk's format (a plain SHA-256 of token and secret, cookie names __csrf and __csrf_h, the j: JSON cookie values, the _csrf body field) stays compatible with the Node console. NeoPBX starts clean: one cookie neopbx_csrf with the token and its HMAC-SHA256, the X-CSRF-Token header only, and a 403 in the answer envelope.

Kept: the double-submit design, Provider and Gate, a new token when the cookie is missing or broken, and bearer requests that no cookie authenticates passing the gate.


## Bound to the session

The token's MAC covers the session's binding (issue #22), so a pair made for one session fails in
another and after sign-in or sign-out. Requests a bearer token signs without a cookie session get
no token cookie.
