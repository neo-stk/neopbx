// The public key NeoPBX releases are signed with: a copy of the key in
// neopbx-server/updater/release-key.pub, which
// test/features/desktop/updates_test.dart keeps equal. Without a key the
// app installs no update (fail closed).
const releaseKeyPem = r'''
# The public key NeoPBX releases are signed with, as a PEM "PUBLIC KEY"
# block (ed25519). There is no release key yet: until the owner adds it
# here and in install/install.sh, a build refuses to install releases.
# Make it with: go run ./cmd/releasesign keygen
''';
