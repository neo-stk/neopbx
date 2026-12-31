# Every program, library and package under the given paths carries a valid signature, and those that are ours
# (their names begin with "neopbx", and the uninstaller) one of the publisher.
#
#   pwsh tool/windows_signed.ps1 <publisher> <file or folder> ...
$ErrorActionPreference = 'Stop'
$publisher, $paths = $args
if (-not $paths) { throw 'usage: windows_signed.ps1 <publisher> <file or folder> ...' }

$files = @($paths | ForEach-Object { Get-Item -LiteralPath $_ } | ForEach-Object {
    if ($_.PSIsContainer) { Get-ChildItem -LiteralPath $_.FullName -Recurse -File } else { $_ }
  } | Where-Object { $_.Extension -in '.exe', '.dll', '.msi' })
if (-not $files) { throw 'No programs under these paths' }
$bad = @()
foreach ($f in $files) {
  $s = Get-AuthenticodeSignature -LiteralPath $f.FullName
  $by = if ($s.SignerCertificate) { $s.SignerCertificate.GetNameInfo('SimpleName', $false) } else { 'nobody' }
  $ours = $f.Name -like 'neopbx*' -or $f.Name -eq 'uninstall.exe'
  if ($s.Status -ne 'Valid' -or ($ours -and $by -ne $publisher)) { $bad += "  $($f.FullName): $($s.Status), signed by $by" }
}
if ($bad) { throw "Not signed as they should be:`n$($bad -join "`n")" }
Write-Host "$($files.Count) files, each with a valid signature, ours by $publisher"
