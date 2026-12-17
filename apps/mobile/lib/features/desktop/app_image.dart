import 'dart:io';

/// What the installer wrote into `package-kind` next to the program [executable]: exe, msi, dmg, deb,
/// rpm, or appimage inside an AppImage. Null without one.
String? packageKindBeside(String executable) {
  final marker = File('${File(executable).parent.path}${Platform.pathSeparator}package-kind');
  try {
    return marker.readAsStringSync().trim();
  } on FileSystemException {
    return null;
  }
}

/// The AppImage this app runs from, or null. The AppImage runtime sets `APPIMAGE` (the file) and
/// `APPDIR` (where it mounted the image) for its program and every program started from it, so a deb or
/// rpm install started from a terminal inside another AppImage inherits that program's values. Only a
/// program that lies in the mounted image, with `appimage` in its package-kind, takes `APPIMAGE` as its own.
String? ownAppImage({String? executable, Map<String, String>? environment}) {
  final env = environment ?? Platform.environment;
  final image = env['APPIMAGE'] ?? '';
  var mount = env['APPDIR'] ?? '';
  if (!image.startsWith('/') || !mount.startsWith('/')) return null;
  final exe = executable ?? Platform.resolvedExecutable;
  try {
    mount = Directory(mount).resolveSymbolicLinksSync();
  } on FileSystemException {
    return null;
  }
  if (!exe.startsWith(mount.endsWith('/') ? mount : '$mount/')) return null;
  return packageKindBeside(exe) == 'appimage' ? image : null;
}
