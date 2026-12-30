# go-smb2 in NeoPBX

This is the code of github.com/cloudsoda/go-smb2 at commit 95be04a983b8 (5 November 2026, BSD 2-Clause License, see LICENSE),
a maintained fork of github.com/hirochachacha/go-smb2. `neopbx-server/go.mod` replaces the module with this folder.

Changed by NeoPBX:

- `krb5.go` is left out, the sign-in with Kerberos. The SMB backup target signs in with a name and password (NTLMv2), and
  Kerberos would bring seven more modules.
- The tests are left out, which need a file server or modules of their own, and `internal/erref/mkntstatus.go`, a script
  that is no part of the library.

- With `RequireMessageSigning` a session opens only when the last answer of the sign-in is signed with the key from the
  person's password (`ErrNotSigned` in `session.go`), and nothing in it goes unsigned (`conn.go`).
- From SMB 3 on everything is encrypted when the server can, not only when it asks for it (`canEncrypt`), and an answer in
  the clear is refused then. `Session.Encrypted` says whether it is.
- `validate.go`: below SMB 3.1.1 the server is asked in a signed message what the two agreed on before the sign-in.
- `smbtest`: a small server for the tests of `backup/target`.

The places in the library's own files say NeoPBX. The server runs this code in a process of its own (`backup/target/smb_process.go`).

## Taking a newer version

The project has no releases, and Dependabot does not offer it (`.github/dependabot.yml`). Take a commit by hand:

```sh
go mod download -json github.com/cloudsoda/go-smb2@<commit>   # prints the folder it is in
diff -ru -x '*_test.go' -x krb5.go -x mkntstatus.go -x smbtest -x validate.go neopbx-server/third_party/go-smb2 <that folder>
```

Then run `TestRealServers` in `backup/target` against a Samba server.
