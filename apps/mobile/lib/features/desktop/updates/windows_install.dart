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

/// Why the administrator's raised step did not go ahead.
class UpdateInstallRefused implements Exception {
  const UpdateInstallRefused(this.reason);

  /// `cancelled` (the system's prompt was declined), `others_open` (another
  /// person on the computer has NeoPBX open), `refused` (the package did not
  /// check against the signed list), `failed`.
  final String reason;

  @override
  String toString() => 'UpdateInstallRefused($reason)';
}

/// What the exit code of the raised step's first part means.
String? raisedStepRefusal(int code) => switch (code) {
  0 => null,
  2 => 'cancelled',
  3 => 'refused',
  4 => 'others_open',
  _ => 'failed',
};

/// The raised step for an app installed for the whole computer, run by an
/// administrator through the system's prompt (P155). Its first part, while
/// the app still runs: copy the signed list, its signature and the package
/// from the account's folder [source] into a new folder under ProgramData
/// that only administrators can write; check them there with the fax
/// printer program of the install folder [dir] (which only administrators
/// can change); refuse while NeoPBX runs in another person's session; then
/// hand over to the second part and end with 0. The second part waits until
/// the app [app] and the install folder's fax printer programs have ended,
/// runs Windows' own msiexec on the checked copy, and writes the result to
/// [result], a file the account can read.
String windowsRaisedInstallScript({
  required int app,
  required String dir,
  required String source,
  required String name,
  required String version,
  required String result,
}) {
  final second = [
    r"$ErrorActionPreference = 'Continue'",
    '\$work = WORK',
    '\$result = ${psQuote(result)}',
    '\$version = ${psQuote(version)}',
    '\$dir = ${psQuote(dir)}',
    r'function Done($text) { Set-Content -LiteralPath $result -Value $text -Encoding ascii }',
    '\$running = Get-Process -Id $app -ErrorAction SilentlyContinue',
    r'if ($running -and -not $running.WaitForExit(120000)) { Done ("failed app_running " + $version); exit 1 }',
    r'$until = (Get-Date).AddSeconds(60)',
    r"while (@(Get-Process -Name 'neopbx-fax-printer' -ErrorAction SilentlyContinue | Where-Object { $_.Path -and $_.Path.StartsWith($dir + '\', [StringComparison]::OrdinalIgnoreCase) }).Count -gt 0) {",
    r'  if ((Get-Date) -gt $until) { Done ("failed fax_printer " + $version); exit 1 }',
    r'  Start-Sleep -Milliseconds 500',
    r'}',
    '\$msi = Join-Path \$work ${psQuote(name)}',
    "\$p = Start-Process -FilePath (Join-Path \$env:SystemRoot 'System32\\msiexec.exe') -ArgumentList @('/i', ('\"' + \$msi + '\"'), '/qn', '/norestart') -Wait -PassThru",
    r'if ($p.ExitCode -eq 0 -or $p.ExitCode -eq 3010) { Done ("ok " + $version) } else { Done ("failed installer " + $version) }',
    r'Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue',
  ].join('\r\n');
  return [
    r"$ErrorActionPreference = 'Stop'",
    'try {',
    "  \$root = Join-Path \$env:ProgramData 'NeoPBX\\updates'",
    r'  New-Item -ItemType Directory -Force -Path $root | Out-Null',
    // Only administrators and the system: nothing of the account's can change what is checked here
    r"  & (Join-Path $env:SystemRoot 'System32\icacls.exe') $root /inheritance:r /grant:r '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-18:(OI)(CI)F' | Out-Null",
    r'  if ($LASTEXITCODE -ne 0) { exit 5 }',
    r'  $work = Join-Path $root ([guid]::NewGuid().ToString())',
    r'  New-Item -ItemType Directory -Path $work | Out-Null',
    "  foreach (\$f in @('manifest.json', 'manifest.json.sig', ${psQuote(name)})) { Copy-Item -LiteralPath (Join-Path ${psQuote(source)} \$f) -Destination \$work }",
    "  & (Join-Path ${psQuote(dir)} 'neopbx-fax-printer.exe') check-update --dir \$work --name ${psQuote(name)} --version ${psQuote(version)} | Out-Null",
    r'  if ($LASTEXITCODE -ne 0) { Remove-Item -LiteralPath $work -Recurse -Force; exit 3 }',
    // Another person's NeoPBX would run from the files the install replaces
    r'  $mine = (Get-Process -Id $PID).SessionId',
    r"  if (@(Get-Process -Name 'neopbx' -ErrorAction SilentlyContinue | Where-Object { $_.SessionId -ne $mine }).Count -gt 0) { Remove-Item -LiteralPath $work -Recurse -Force; exit 4 }",
    '  \$second = ${psQuote(second)}.Replace(\'WORK\', "\'" + \$work.Replace("\'", "\'\'") + "\'")',
    r'  $bytes = [Text.Encoding]::Unicode.GetBytes($second)',
    r"  Start-Process -WindowStyle Hidden -FilePath (Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe') -ArgumentList '-NoProfile','-NonInteractive','-ExecutionPolicy','Bypass','-EncodedCommand',([Convert]::ToBase64String($bytes))",
    '  exit 0',
    '} catch { exit 5 }',
  ].join('\r\n');
}

/// Runs [raised] through the system's prompt and gives its exit code; 2 when
/// the prompt was declined.
String windowsElevateScript(String raised) {
  final args = powershellArgs(raised).map(psQuote).join(',');
  return [
    r"$ErrorActionPreference = 'Stop'",
    'try {',
    "  \$p = Start-Process -FilePath (Join-Path \$env:SystemRoot 'System32\\WindowsPowerShell\\v1.0\\powershell.exe') -Verb RunAs -WindowStyle Hidden -ArgumentList $args -Wait -PassThru",
    r'  exit $p.ExitCode',
    '} catch { exit 2 }',
  ].join('\r\n');
}

/// The account's side after the raised step took over: it waits until the
/// app [app] has ended and the raised step wrote [machineResult], keeps a
/// failure for the app's next start in [result], and starts the app again,
/// hidden when it was.
String windowsAfterRaisedScript({
  required int app,
  required String dir,
  required String machineResult,
  required String result,
  required bool hidden,
}) => [
  r"$ErrorActionPreference = 'Continue'",
  '\$machine = ${psQuote(machineResult)}',
  '\$result = ${psQuote(result)}',
  '\$running = Get-Process -Id $app -ErrorAction SilentlyContinue',
  r'if ($running) { [void]$running.WaitForExit(120000) }',
  r'$until = (Get-Date).AddMinutes(20)',
  r'while (-not (Test-Path -LiteralPath $machine) -and (Get-Date) -lt $until) { Start-Sleep -Seconds 1 }',
  r"$text = if (Test-Path -LiteralPath $machine) { (Get-Content -LiteralPath $machine -Raw).Trim() } else { 'failed no_result ?' }",
  r"if ($text -like 'failed*') { New-Item -ItemType Directory -Force -Path (Split-Path -Parent $result) | Out-Null; Set-Content -LiteralPath $result -Value $text -Encoding ascii }",
  '\$exe = Join-Path ${psQuote(dir)} ${psQuote('neopbx.exe')}',
  if (hidden) r"Start-Process -FilePath $exe -ArgumentList '--hidden'" else r'Start-Process -FilePath $exe',
].join('\r\n');
