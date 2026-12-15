// Writes the script the desktop app starts to install an update on Windows
// (lib/features/desktop/updates/windows_install.dart), for the packages test
// on the Windows runner (tool/ci_desktop_packages.sh): the same text the app
// runs.
//
//   dart run tool/update_install_script.dart <app pid> <install folder> <package> <version> <result file> [--hidden]
import 'dart:io';

import 'package:neopbx/features/desktop/updates/windows_install.dart';

void main(List<String> args) {
  if (args.length < 5) {
    stderr.writeln(
      'usage: update_install_script.dart <app pid> <install folder> <package> <version> <result file> [--hidden]',
    );
    exit(2);
  }
  stdout.write(
    windowsInstallScript(
      app: int.parse(args[0]),
      dir: args[1],
      package: args[2],
      version: args[3],
      result: args[4],
      hidden: args.contains('--hidden'),
    ),
  );
}
