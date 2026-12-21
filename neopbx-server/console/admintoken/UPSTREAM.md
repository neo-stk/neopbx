# Upstream

Copied from neo-stk/neodesk `neodesk-server/console/admintoken/admintoken.go` at commit 48f6d3f3d.

## What changed

- The prefix is `npt_` (`npt_<12 id>_<40 secret>`, the gitleaks rule in .github/gitleaks.toml).
- Kept: SHA-256 stored, full or scoped or read-only, following the creator's permissions at every
  use, last used, expiry of at most a year, revoke, 50 per account.
- Gone: the address allow list per token, the hand-over and admission logic, and what tokens made
  that outlives them (guest links, device tokens), which NeoPBX does not have.
- Added in NeoPBX: a token's purpose. A token made for one purpose (`click_to_call`, the browser
  extension's) holds no permissions and reaches only its purpose's routes (console/authn).
