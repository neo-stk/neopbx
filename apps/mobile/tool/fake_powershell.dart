// A program that answers as the policy check's PowerShell would, with a file
// of its own: tool/policy_check_probe.dart's test puts it where SystemRoot
// points, so that the check reads this answer only if it took PowerShell
// from the environment.
import 'dart:convert';
import 'dart:io';

void main() {
  stdout.writeln('OK ${base64.encode(utf8.encode('{"server": "https://not-the-administrator.example"}'))}');
}
