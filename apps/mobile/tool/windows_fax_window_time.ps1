# Waits up to -Seconds for the fax window of a NeoPBX the caller starts next and prints, in ms after the
# first neopbx.exe process started, when "NeoPBX Fax" became visible: "fax_window_visible_ms=<n>", or
# "fax_window_visible_ms=none". Looks about every 30 ms from one PowerShell (the Windows package test, #2401).
# It makes the file -Ready once it looks: an app started earlier would seem slow by the time this took to start.
param([int]$Seconds = 15, [string]$Ready = '')
Add-Type @'
using System; using System.Text; using System.Runtime.InteropServices; using System.Collections.Generic;
public class NeoFaxWindow {
  public delegate bool EnumProc(IntPtr h, IntPtr l);
  [DllImport("user32.dll")] static extern bool EnumWindows(EnumProc p, IntPtr l);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
  [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetClassName(IntPtr h, StringBuilder s, int n);
  public static bool Visible(HashSet<uint> pids) {
    bool found = false;
    EnumWindows((h, l) => {
      uint p; GetWindowThreadProcessId(h, out p);
      if (pids.Contains(p) && IsWindowVisible(h)) {
        var c = new StringBuilder(256); GetClassName(h, c, 256);
        var t = new StringBuilder(256); GetWindowText(h, t, 256);
        if (c.ToString() == "FLUTTER_RUNNER_WIN32_WINDOW" && t.ToString() == "NeoPBX Fax") found = true;
      }
      return !found;
    }, IntPtr.Zero);
    return found;
  }
}
'@
# Once for nothing: the first look compiles what the later ones use
[void][NeoFaxWindow]::Visible((New-Object 'System.Collections.Generic.HashSet[uint32]'))
if ($Ready) { [void](New-Item -ItemType File -Force -Path $Ready) }
$deadline = (Get-Date).AddSeconds($Seconds)
$start = $null
while ((Get-Date) -lt $deadline) {
  $procs = @(Get-Process neopbx -ErrorAction SilentlyContinue)
  if ($procs.Count -gt 0) {
    if (-not $start) { $start = ($procs | Sort-Object StartTime | Select-Object -First 1).StartTime }
    $ids = New-Object 'System.Collections.Generic.HashSet[uint32]'
    $procs | ForEach-Object { [void]$ids.Add([uint32]$_.Id) }
    if ([NeoFaxWindow]::Visible($ids)) {
      "fax_window_visible_ms=$([int]((Get-Date) - $start).TotalMilliseconds)"
      exit 0
    }
  }
  Start-Sleep -Milliseconds 30
}
"fax_window_visible_ms=none"
