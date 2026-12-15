import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

/// Windows' own programs by their full path: by a bare name Windows would
/// look in the working folder first.
String windowsProgram(String relative, {Map<String, String>? environment}) {
  final root = (environment ?? Platform.environment)['SystemRoot'];
  return '${root == null || root.isEmpty ? r'C:\Windows' : root}\\$relative';
}

String get powershellExe => windowsProgram(r'System32\WindowsPowerShell\v1.0\powershell.exe');

/// A string for PowerShell, in single quotes.
String psQuote(String s) => "'${s.replaceAll("'", "''")}'";

/// The arguments that run [script] in a PowerShell without a window.
List<String> powershellArgs(String script) {
  final units = script.codeUnits;
  final bytes = Uint8List(units.length * 2);
  for (var i = 0; i < units.length; i++) {
    bytes[2 * i] = units[i] & 0xff;
    bytes[2 * i + 1] = units[i] >> 8;
  }
  return [
    '-NoProfile',
    '-NonInteractive',
    '-WindowStyle',
    'Hidden',
    '-ExecutionPolicy',
    'Bypass',
    '-EncodedCommand',
    base64.encode(bytes),
  ];
}

/// Where the install helper leaves what happened, for the app's next start:
/// `ok <version>` or `failed <reason> <version>`.
String windowsUpdateResult({Map<String, String>? environment}) {
  final local = (environment ?? Platform.environment)['LOCALAPPDATA'] ?? '';
  return '$local\\NeoPBX\\update-result';
}

/// The script that installs the per-account installer [package] (P155): it
/// waits until the app [app] has ended and no fax printer program of the
/// install folder [dir] runs any more, so nothing it replaces is in use;
/// runs the installer silently; writes the result to [result]; and starts
/// the app again, hidden when it was, so calls ring again. When the app or a
/// fax printer program does not end, nothing is installed and the app comes
/// back as it was.
String windowsInstallScript({
  required int app,
  required String dir,
  required String package,
  required String version,
  required String result,
  required bool hidden,
}) => [
  r"$ErrorActionPreference = 'Continue'",
  '\$dir = ${psQuote(dir)}',
  '\$package = ${psQuote(package)}',
  '\$version = ${psQuote(version)}',
  '\$result = ${psQuote(result)}',
  r'function Done($text) {',
  r'  New-Item -ItemType Directory -Force -Path (Split-Path -Parent $result) | Out-Null',
  r'  Set-Content -LiteralPath $result -Value $text -Encoding ascii',
  r'}',
  r'function Start-App {',
  '  \$app = Join-Path \$dir ${psQuote('neopbx.exe')}',
  if (hidden) r"  Start-Process -FilePath $app -ArgumentList '--hidden'" else r'  Start-Process -FilePath $app',
  r'}',
  // The app ends by itself once this runs; if it does not, nothing is replaced under it
  '\$running = Get-Process -Id $app -ErrorAction SilentlyContinue',
  r'if ($running -and -not $running.WaitForExit(120000)) { Done ("failed app_running " + $version); exit 1 }',
  // Every fax printer program run from the install folder (the app's, and one at sign-in)
  r'$until = (Get-Date).AddSeconds(60)',
  r"while (@(Get-Process -Name 'neopbx-fax-printer' -ErrorAction SilentlyContinue | Where-Object { $_.Path -and $_.Path.StartsWith($dir + '\', [StringComparison]::OrdinalIgnoreCase) }).Count -gt 0) {",
  r'  if ((Get-Date) -gt $until) { Done ("failed fax_printer " + $version); Start-App; exit 1 }',
  r'  Start-Sleep -Milliseconds 500',
  r'}',
  r'try {',
  r"  $setup = Start-Process -FilePath $package -ArgumentList '/S' -Wait -PassThru",
  r'  if ($setup.ExitCode -eq 0) { Done ("ok " + $version) } else { Done ("failed installer " + $version) }',
  r'} catch { Done ("failed installer " + $version) }',
  r'Remove-Item -LiteralPath (Split-Path -Parent $package) -Recurse -Force -ErrorAction SilentlyContinue',
  r'Start-App',
].join('\r\n');

/// What the install helper left for this start: the version that did not
/// install and why, or null; the file goes once read.
({String reason, String version})? takeWindowsUpdateResult(String path) {
  final file = File(path);
  try {
    final text = file.readAsStringSync().trim();
    file.deleteSync();
    final parts = text.split(RegExp(r'\s+'));
    if (parts.length == 3 && parts[0] == 'failed') return (reason: parts[1], version: parts[2]);
  } on Object {
    // Nothing left, or not readable: nothing to say
  }
  return null;
}
