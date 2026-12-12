// Runs the desktop app's policy check (lib/features/desktop/policy_file.dart)
// on this Windows computer and prints what it read: the file's text, or why
// not. tool/ci_desktop_smoke.sh starts it with SystemRoot and windir
// pointing at a folder whose PowerShell is tool/fake_powershell.dart, and
// expects the file as written: the check must take PowerShell from the
// folder Windows names, not from the environment.
//
//   policy_check_probe <path of policy.json>
import 'dart:io';

import 'package:neopbx/features/desktop/policy_file.dart';

Future<void> main(List<String> args) async {
  final file = await readPolicyFileOn(args.single, system: PolicySystem.windows, deadline: const Duration(seconds: 60));
  stdout.writeln(file.text ?? 'refused: ${file.problem}');
}
