// The public key NeoPBX releases are signed with: a copy of the key in
// neopbx-server/updater/release-key.pub, which
// test/features/desktop/updates_test.dart keeps equal. Without a key the
// app installs no update (fail closed).
const releaseKeyPem = r'''
-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAQFt6U8jEDRTL3/8aPE20bzftW8H5i4O0rSdeSU2tsaY=
-----END PUBLIC KEY-----
''';
