import 'dart:io';

/// The app's helper program on Windows, next to the app: the fax printer
/// program, which also does what needs Windows' own calls
/// (neopbx-server/winfiles).
String windowsHelper() => '${File(Platform.resolvedExecutable).parent.path}\\neopbx-fax-printer.exe';
