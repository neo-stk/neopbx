import 'dart:io';

/// Where the macOS app runs from, as far as its update cares.
enum MacPlace {
  /// In a folder where this account may replace it.
  own,

  /// Installed where only an administrator changes something.
  administrator,

  /// From its disk image, or from the place macOS moves a download to: it is
  /// not installed yet.
  elsewhere,
}

/// The app that holds [executable] (`…/NeoPBX.app`); null outside of one.
String? macApp({String? executable}) {
  final program = File(executable ?? Platform.resolvedExecutable);
  final app = program.parent.parent.parent;
  return program.parent.path.endsWith('.app/Contents/MacOS') ? app.path : null;
}

/// Asks the folder itself: it takes a new file or not.
Future<MacPlace> macPlace({String? executable}) async {
  final app = macApp(executable: executable);
  if (app == null) return MacPlace.elsewhere;
  final folder = Directory(app).parent.path;
  final probe = File('$folder/.NeoPBX-look-${DateTime.now().microsecondsSinceEpoch}');
  try {
    await probe.create(exclusive: true);
    await probe.delete();
    return MacPlace.own;
  } on Object {
    return app.startsWith('/Volumes/') || app.contains('/AppTranslocation/')
        ? MacPlace.elsewhere
        : MacPlace.administrator;
  }
}

/// Where the install helper leaves what happened: `ok <version>` or
/// `failed <reason> <version>`.
String macUpdateResult({Map<String, String>? environment}) =>
    '${(environment ?? Platform.environment)['HOME'] ?? ''}/Library/Application Support/org.neopbx.app/update-result';
