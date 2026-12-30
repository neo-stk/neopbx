$ErrorActionPreference = 'Stop'
$root = (Get-Location).Path
$old = (Get-ChildItem p/old/*.exe)[0].FullName; $new = (Get-ChildItem p/new/*.exe)[0].FullName
$dir = "$env:LOCALAPPDATA\Programs\NeoPBX"; $app = "$dir\neopbx.exe"
function Ver { try { (Get-Item $app -ErrorAction Stop).VersionInfo.ProductVersion } catch { '-' } }
function Apps { @(Get-Process neopbx -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $app -and $_.MainWindowTitle -ne 'x' }) }
$plans = @(@(), @(0), @(0, 400, 800), @(0, 300, 600, 900, 1200, 1500, 2000, 2500, 3000, 4000, 5000, 6000), @(1000, 3000, 5000, 8000))
function Tree { Get-ChildItem $dir -Recurse -File | Where-Object { $_.Name -ne 'neopbx-fax-printer.old' -and $_.FullName -notlike '*old-files*' } | ForEach-Object { "$($_.FullName.Substring($dir.Length)) $((Get-FileHash $_.FullName).Hash)" } | Sort-Object }
Start-Process $new -ArgumentList '/S' -Wait; $want = Tree
"a clean install has $($want.Count) files"
$n = 0
foreach ($plan in $plans) {
  $n++
  Get-Process neopbx, neopbx-fax-printer -ErrorAction SilentlyContinue | Stop-Process -Force; Start-Sleep 1
  Start-Process $old -ArgumentList '/S' -Wait
  $p = Start-Process $app -ArgumentList '--hidden' -PassThru; Start-Sleep 10
  $w = "$root\w$n"; New-Item -ItemType Directory $w | Out-Null; Copy-Item $new "$w\"; $pkg = (Get-ChildItem "$w\*.exe")[0].FullName
  Copy-Item "$dir\neopbx-fax-printer.exe" "$w\helper.exe"
  $h = Start-Process "$w\helper.exe" -PassThru -WindowStyle Hidden -ArgumentList 'update', 'helper', '--kind', 'exe', '--dir', "`"$dir`"", '--package', "`"$pkg`"", '--version', '1.9.1', '--app-pid', $p.Id, '--status', "`"$w\status`"", '--cancel', "`"$w\cancel`"", '--result', "`"$w\result`"", '--hidden'
  while (-not (Test-Path "$w\status")) { Start-Sleep -Milliseconds 50 }
  Start-Process $app -ArgumentList '--quit'
  $p.WaitForExit()
  $t = [Diagnostics.Stopwatch]::StartNew(); $said = @()
  foreach ($at in $plan) {
    while ($t.ElapsedMilliseconds -lt $at) { Start-Sleep -Milliseconds 20 }
    try { $s = Start-Process $app -PassThru; $said += "$at ms: started" } catch { $said += "$at ms: no program there" }
  }
  Start-Sleep 1; $left = @(Get-Process | Where-Object { $_.Path -like "$dir\*" -and $_.Id -ne $h.Id } | ForEach-Object { "$($_.Name) $($_.Id) '$($_.MainWindowTitle)'" })
  "   a second after the last start: $($left -join ', ')"
  $done = $h.WaitForExit(90000); Start-Sleep 5
  "== try $n, starts at [$($plan -join ', ')] ms after the app's end"
  "   $($said -join '; ')"
  "   folders left: $((Get-ChildItem $dir -Directory).Name -join ', ')"
  "   helper $(if ($done) { "ended after $($t.ElapsedMilliseconds - 5000) ms" } else { 'still runs' }), said: $(Get-Content "$w\result" -ErrorAction SilentlyContinue), version now: $(Ver), files that differ from a clean install: $(@(Compare-Object $want (Tree)).Count)"
}
