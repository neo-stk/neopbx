# Prints each top-level window of the running neopbx.exe processes, one per
# line: its title, then "visible" or "hidden", again and again until the file
# -Stop is there (tool/ci_desktop_packages.sh). It makes the file -Ready once it
# looks: getting there takes seconds, on ARM ten.
param([Parameter(Mandatory)][string]$Ready, [Parameter(Mandatory)][string]$Stop)
Add-Type @'
using System; using System.Text; using System.Runtime.InteropServices; using System.Collections.Generic;
public class NeoWindows {
  public delegate bool EnumProc(IntPtr h, IntPtr l);
  [DllImport("user32.dll")] static extern bool EnumWindows(EnumProc p, IntPtr l);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
  [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetClassName(IntPtr h, StringBuilder s, int n);
  public static List<string> Of(HashSet<uint> pids) {
    var o = new List<string>();
    EnumWindows((h, l) => {
      uint p; GetWindowThreadProcessId(h, out p);
      var c = new StringBuilder(256); GetClassName(h, c, 256);
      if (pids.Contains(p) && c.ToString() == "FLUTTER_RUNNER_WIN32_WINDOW") {
        var t = new StringBuilder(256); GetWindowText(h, t, 256);
        o.Add(t + "|" + (IsWindowVisible(h) ? "visible" : "hidden"));
      }
      return true;
    }, IntPtr.Zero);
    return o;
  }
}
'@
$until = (Get-Date).AddMinutes(3)
while (-not (Test-Path -LiteralPath $Stop) -and (Get-Date) -lt $until) {
  $ids = New-Object 'System.Collections.Generic.HashSet[uint32]'
  Get-Process neopbx -ErrorAction SilentlyContinue | ForEach-Object { [void]$ids.Add([uint32]$_.Id) }
  [NeoWindows]::Of($ids)
  if (-not (Test-Path -LiteralPath $Ready)) { New-Item -ItemType File $Ready | Out-Null }
  Start-Sleep -Milliseconds 300
}
