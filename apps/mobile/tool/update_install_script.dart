// Writes the scripts the desktop app runs to install an update on Windows
// (lib/features/desktop/updates/windows_install.dart), for the packages
// test on the Windows runner (tool/ci_desktop_packages.sh): the same text
// the app runs.
//
//   dart run tool/update_install_script.dart <app pid> <install folder> <package> <version> <result file> [--hidden]
//   dart run tool/update_install_script.dart raised <app pid> <install folder> <source folder> <package name> <version> <result file>
import 'dart:io';

import 'package:neopbx/features/desktop/updates/windows_install.dart';

void main(List<String> args) {
  if (args.isNotEmpty && args.first == 'raised' && args.length == 7) {
    stdout.write(
      windowsElevateScript(
        windowsRaisedInstallScript(
          app: int.parse(args[1]),
          dir: args[2],
          source: args[3],
          name: args[4],
          version: args[5],
          result: args[6],
        ),
      ),
    );
    return;
  }
  if (args.length < 5) {
    stderr.writeln(
      'usage: update_install_script.dart <app pid> <install folder> <package> <version> <result file> [--hidden]',
    );
    stderr.writeln(
      '       update_install_script.dart raised <app pid> <install folder> <source> <name> <version> <result file>',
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
