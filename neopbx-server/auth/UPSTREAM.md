# Upstream

Written after neo-stk/neodesk `neodesk-server/auth` at commit 48f6d3f3d: `password.go`,
`password_rule.go`, `totp.go`, `recovery.go`, `permissions.go`, `roles.go` and `custom_roles.go`.

## What changed

- Passwords: the same stored form (`pbkdf2-sha256$600000$<salt>$<hash>`) and rule (8 to 128
  characters counted in UTF-16 units), on the standard library's `crypto/pbkdf2`. bcrypt hashes and
  the old `salt:hash` form are not read: NeoPBX has no old accounts. `SpendPasswordTime` is new, so
  a sign-in for an unknown account takes as long as a wrong password.
- TOTP: the same RFC 6238 code, plus replay protection (`CheckTOTP` refuses a step at or before the
  last one used) and `Sealer`, which seals the secrets in the store under the server secret.
- Recovery codes: 8 codes as in NeoDesk, but 10 characters from an unambiguous alphabet (50 bits
  instead of 32) and stored as salted PBKDF2-SHA256 instead of bcrypt.
- Permissions and roles are new for a phone system: NeoDesk's names (devices, organisations, the
  `pro` and `guest_issuer` roles) are gone. The roles are owner, system admin, manager, group admin,
  receptionist and user, each with defaults, a rank and a ceiling. JWT, LDAP and OIDC are not
  copied yet; later parts add LDAP and OIDC.
