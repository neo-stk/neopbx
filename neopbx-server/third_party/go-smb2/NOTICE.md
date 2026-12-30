# go-smb2 in NeoPBX

This is the code of github.com/cloudsoda/go-smb2 at commit 95be04a983b8 (5 November 2026, BSD 2-Clause License, see LICENSE),
a maintained fork of github.com/hirochachacha/go-smb2. `neopbx-server/go.mod` replaces the module with this folder.

Changed by NeoPBX:

- `krb5.go` is left out, the sign-in with Kerberos. The SMB backup target signs in with a name and password (NTLMv2), and
  Kerberos would bring seven more modules.
- The tests are left out, which need a file server or modules of their own, and `internal/erref/mkntstatus.go`, a script
  that is no part of the library.

Nothing else is changed. The server runs this code in a process of its own (`backup/target/smb_process.go`).

## Taking a newer version

The project has no releases, and Dependabot does not offer it (`.github/dependabot.yml`). Take a commit by hand:

```sh
go mod download -json github.com/cloudsoda/go-smb2@<commit>   # prints the folder it is in
diff -ru -x '*_test.go' -x krb5.go -x mkntstatus.go neopbx-server/third_party/go-smb2 <that folder>
```

Then run `TestRealServers` in `backup/target` against a Samba server.
