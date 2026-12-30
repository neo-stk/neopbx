# Signs the unsigned programs, libraries and packages under the given paths with a certificate made for this
# computer, which it then trusts: for throwaway runners, where nobody has the publisher's key (CI's packages
# and a dry run of the desktop release). The key is not kept: each run on a computer takes the certificate
# the first one left in its store.
#
#   pwsh tool/windows_sign_test.ps1 <file or folder> ...
$ErrorActionPreference = 'Stop'
if (-not $args) { throw 'usage: windows_sign_test.ps1 <file or folder> ...' }

$subject = 'CN=NeoPBX test signature'
$cert = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert | Where-Object Subject -EQ $subject | Select-Object -First 1
if (-not $cert) {
  $cert = New-SelfSignedCertificate -Type CodeSigningCert -Subject $subject -CertStoreLocation Cert:\CurrentUser\My `
    -NotAfter (Get-Date).AddDays(2)
  $public = Join-Path ([IO.Path]::GetTempPath()) 'neopbx-test-signature.cer'
  Export-Certificate -Cert $cert -FilePath $public | Out-Null
  Import-Certificate -FilePath $public -CertStoreLocation Cert:\LocalMachine\Root | Out-Null
}
$files = @($args | ForEach-Object { Get-Item -LiteralPath $_ } | ForEach-Object {
    if ($_.PSIsContainer) { Get-ChildItem -LiteralPath $_.FullName -Recurse -File } else { $_ }
  } | Where-Object { $_.Extension -in '.exe', '.dll', '.msi' } |
  Where-Object { (Get-AuthenticodeSignature -LiteralPath $_.FullName).Status -eq 'NotSigned' })
if (-not $files) { throw 'Nothing to sign under these paths' }
foreach ($f in $files) {
  $s = Set-AuthenticodeSignature -LiteralPath $f.FullName -Certificate $cert -HashAlgorithm SHA256
  if ($s.Status -ne 'Valid') { throw "$($f.FullName): $($s.Status) $($s.StatusMessage)" }
}
Write-Host "$($files.Count) files signed with a test certificate"
