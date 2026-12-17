# Prints each top-level window of the running neopbx.exe processes, one per
# line: its title, then "visible" or "hidden" (the Windows package test reads it).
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
$ids = New-Object 'System.Collections.Generic.HashSet[uint32]'
Get-CimInstance Win32_Process -Filter "Name='neopbx.exe'" | ForEach-Object { [void]$ids.Add([uint32]$_.ProcessId) }
[NeoWindows]::Of($ids)
