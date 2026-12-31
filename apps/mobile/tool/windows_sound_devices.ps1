# A virtual sound cable on a Windows runner, which has no sound device: what is played into it comes out of
# its other end. It becomes the computer's loudspeaker and its microphone, so the app hears what it plays; a
# second one of these does not start. For throwaway runners: it installs a driver (VB-CABLE by VB-Audio,
# donationware, for x64 and ARM64), pinned by its sum.
#
#   pwsh tool/windows_sound_devices.ps1
$ErrorActionPreference = 'Stop'

$url = 'https://download.vb-audio.com/Download_CABLE/VBCABLE_Driver_Pack46.zip'
$sum = 'BC44E8974191A5A2427D6C979E2DAB08DBB09925F3F435DFA2F0BA3E45B6EB90'
$id = 'VBAudioVACWDM'

Add-Type -TypeDefinition @'
using System;
using System.ComponentModel;
using System.Runtime.InteropServices;

public static class SoundCable {
  [StructLayout(LayoutKind.Sequential)]
  struct DevInfo { public int size; public Guid cls; public uint inst; public IntPtr reserved; }

  [DllImport("setupapi.dll", CharSet = CharSet.Unicode, SetLastError = true)]
  static extern bool SetupDiGetINFClass(string inf, out Guid cls, char[] name, int size, out int needed);
  [DllImport("setupapi.dll", SetLastError = true)]
  static extern IntPtr SetupDiCreateDeviceInfoList(ref Guid cls, IntPtr window);
  [DllImport("setupapi.dll", CharSet = CharSet.Unicode, SetLastError = true)]
  static extern bool SetupDiCreateDeviceInfo(IntPtr list, string name, ref Guid cls, string text, IntPtr window, int flags, ref DevInfo dev);
  [DllImport("setupapi.dll", CharSet = CharSet.Unicode, SetLastError = true)]
  static extern bool SetupDiSetDeviceRegistryProperty(IntPtr list, ref DevInfo dev, int property, byte[] value, int size);
  [DllImport("setupapi.dll", SetLastError = true)]
  static extern bool SetupDiCallClassInstaller(int function, IntPtr list, ref DevInfo dev);
  [DllImport("newdev.dll", CharSet = CharSet.Unicode, SetLastError = true)]
  static extern bool UpdateDriverForPlugAndPlayDevices(IntPtr window, string id, string inf, int flags, out bool reboot);

  static void Must(bool ok, string what) { if (!ok) throw new Win32Exception(Marshal.GetLastWin32Error(), what); }

  // A device of its own for the driver, as "devcon install" makes it
  public static void Add(string inf, string id) {
    var name = new char[64];
    Must(SetupDiGetINFClass(inf, out var cls, name, name.Length, out _), "the driver's class");
    var list = SetupDiCreateDeviceInfoList(ref cls, IntPtr.Zero);
    var dev = new DevInfo { size = Marshal.SizeOf<DevInfo>() };
    Must(SetupDiCreateDeviceInfo(list, new string(name).TrimEnd('\0'), ref cls, null, IntPtr.Zero, 1, ref dev), "the device");
    var ids = System.Text.Encoding.Unicode.GetBytes(id + "\0\0");
    Must(SetupDiSetDeviceRegistryProperty(list, ref dev, 1, ids, ids.Length), "the device's id");
    Must(SetupDiCallClassInstaller(0x19, list, ref dev), "the device's registration");
  }

  public static void Install(string inf, string id) {
    Must(UpdateDriverForPlugAndPlayDevices(IntPtr.Zero, id, inf, 1, out _), "the driver");
  }

  [ComImport, Guid("f8679f50-850a-41cf-9c72-430f290290c8"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IPolicyConfig {
    void a(); void b(); void c(); void d(); void e(); void f(); void g(); void h(); void i(); void j();
    [PreserveSig] int SetDefaultEndpoint([MarshalAs(UnmanagedType.LPWStr)] string id, uint role);
  }
  [ComImport, Guid("870af99c-171d-4f9e-af0d-e63df40c2bc9")]
  class PolicyConfig { }

  // For every role: the console, multimedia and calls
  public static void Default(string endpoint) {
    var policy = (IPolicyConfig)new PolicyConfig();
    for (uint role = 0; role < 3; role++) Marshal.ThrowExceptionForHR(policy.SetDefaultEndpoint(endpoint, role));
  }
}
'@

$work = Join-Path ([IO.Path]::GetTempPath()) 'neopbx-sound-cable'
New-Item -ItemType Directory -Force $work | Out-Null
$zip = Join-Path $work 'cable.zip'
Invoke-WebRequest $url -OutFile $zip -MaximumRetryCount 3 -RetryIntervalSec 5
$have = (Get-FileHash $zip -Algorithm SHA256).Hash
if ($have -ne $sum) { throw "The SHA-256 of $url is $have, not $sum" }
Expand-Archive $zip (Join-Path $work 'driver') -Force
$inf = Join-Path $work 'driver\vbMmeCable64_win10.inf'

Set-Service AudioEndpointBuilder -StartupType Automatic
Set-Service Audiosrv -StartupType Automatic
Start-Service AudioEndpointBuilder, Audiosrv

[SoundCable]::Add($inf, $id)
[SoundCable]::Install($inf, $id)

# The microphone switches of the privacy settings, off on the server images: the computer's, this account's
# and its desktop programs'
$consent = 'SOFTWARE\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone'
foreach ($key in "HKLM:\$consent", "HKCU:\$consent", "HKCU:\$consent\NonPackaged") {
  if (-not (Test-Path $key)) { New-Item -Force $key | Out-Null }
  Set-ItemProperty $key Value Allow
}

function Endpoint($name) {
  for ($i = 0; $i -lt 60; $i++) {
    $found = Get-PnpDevice -Class AudioEndpoint -PresentOnly -ErrorAction SilentlyContinue |
      Where-Object { $_.FriendlyName -like "$name*" } | Select-Object -First 1
    if ($found) { return ($found.InstanceId -replace '^SWD\\MMDEVAPI\\', '').ToLowerInvariant() }
    Start-Sleep -Milliseconds 500
  }
  Get-PnpDevice -Class AudioEndpoint, MEDIA -ErrorAction SilentlyContinue | Format-Table Status, FriendlyName, InstanceId | Out-String | Write-Host
  throw "No sound device $name"
}
# Windows turns other programs down during a call, the test's tone too: "Do nothing" instead
$ducking = 'HKCU:\Software\Microsoft\Multimedia\Audio'
if (-not (Test-Path $ducking)) { New-Item -Force $ducking | Out-Null }
Set-ItemProperty $ducking UserDuckingPreference 3 -Type DWord

# The audio service shows a new device to every program only once it has started again
Restart-Service AudioEndpointBuilder -Force
Start-Service Audiosrv
[SoundCable]::Default((Endpoint 'CABLE Output (VB'))
[SoundCable]::Default((Endpoint 'Speakers (VB'))
Get-PnpDevice -Class AudioEndpoint -PresentOnly | Format-Table Status, FriendlyName | Out-String | Write-Host
