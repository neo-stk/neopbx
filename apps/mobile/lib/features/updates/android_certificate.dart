/// The SHA-256 of the certificate every Android package of ours is signed
/// with: a copy of neopbx-server/cmd/releasesign/android-certificate.txt,
/// which test/features/updates/app_updates_test.dart keeps equal. The app
/// takes an update only with this one.
const androidCertificate = '5c6d5ae5d0cdb38eb78496add32abe3ee2806940dbebcdc78691a4137b4fb17c';

/// The app's package name on Android.
const androidPackage = 'org.neopbx.app';
