# MineMedia PC 설정 (pc_* 도구의 PowerShell 쪽). MineMediaMCP 가 Windows PowerShell 5.1 을 하나 띄워 두고 줄마다 PcMain '<base64 JSON>' 을 보냄.
# 대답: "@@PC@@<base64 JSON {ok, r | error}>" 한 줄 (글자 깨짐을 피하려고 base64).
# C# 은 처음 쓸 때만 컴파일 (Use-Cs). 관리자 권한이 필요한 일은 하지 않음.

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
try { [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false) } catch {}  # 콘솔이 없으면 실패 (대답은 base64 라 상관없음)

function PcMain([string]$b64) {
  $res = $null
  try {
    $req = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($b64)) | ConvertFrom-Json
    $r = & ('Pc-' + $req.fn) $req.a
    $res = @{ ok = $true; r = $r }
  } catch {
    $res = @{ ok = $false; error = ($_.Exception.Message -replace '\s+', ' ') }
  }
  $json = ConvertTo-Json -InputObject $res -Depth 8 -Compress
  [Console]::Out.WriteLine('@@PC@@' + [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($json)))
  [Console]::Out.Flush()
}

function Arg($a, [string]$name, $def = $null) {
  if ($null -ne $a -and $a.PSObject.Properties[$name] -and $null -ne $a.$name) { return $a.$name }
  return $def
}

# ---------------- C# ----------------

$global:CsAudio = @'
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
namespace MMPc {
  [StructLayout(LayoutKind.Sequential)] public struct PKEY { public Guid fmtid; public int pid; public PKEY(Guid g, int p) { fmtid = g; pid = p; } }
  [StructLayout(LayoutKind.Explicit, Size = 24)] public struct PROPVAR { [FieldOffset(0)] public ushort vt; [FieldOffset(8)] public IntPtr p; }
  [StructLayout(LayoutKind.Sequential)] public struct KSPROP { public Guid Set; public uint Id; public uint Flags; }

  [ComImport, Guid("A95664D2-9614-4F35-A746-DE8DB63617E6"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IMMDeviceEnumerator {
    void EnumAudioEndpoints(int flow, int mask, out IMMDeviceCollection col);
    void GetDefaultAudioEndpoint(int flow, int role, out IMMDevice dev);
    void GetDevice([MarshalAs(UnmanagedType.LPWStr)] string id, out IMMDevice dev);
  }
  [ComImport, Guid("0BD7A1BE-7A1A-44DB-8397-CC5392387B5E"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IMMDeviceCollection { void GetCount(out int n); void Item(int i, out IMMDevice d); }
  [ComImport, Guid("D666063F-1587-4E43-81F1-B948E807363F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IMMDevice {
    void Activate(ref Guid iid, int ctx, IntPtr p, [MarshalAs(UnmanagedType.IUnknown)] out object o);
    void OpenPropertyStore(int access, out IPropertyStore ps);
    void GetId([MarshalAs(UnmanagedType.LPWStr)] out string id);
    void GetState(out int st);
  }
  [ComImport, Guid("886d8eeb-8cf2-4446-8d02-cdba1dbdcf99"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IPropertyStore { void GetCount(out int c); void GetAt(int i, out PKEY k); void GetValue(ref PKEY k, out PROPVAR v); }
  [ComImport, Guid("5CDF2C82-841E-4546-9722-0CF74078229A"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IAudioEndpointVolume {
    void RegisterControlChangeNotify(IntPtr p); void UnregisterControlChangeNotify(IntPtr p);
    void GetChannelCount(out uint n);
    void SetMasterVolumeLevel(float db, ref Guid ctx); void SetMasterVolumeLevelScalar(float v, ref Guid ctx);
    void GetMasterVolumeLevel(out float db); void GetMasterVolumeLevelScalar(out float v);
    void SetChannelVolumeLevel(uint c, float db, ref Guid ctx); void SetChannelVolumeLevelScalar(uint c, float v, ref Guid ctx);
    void GetChannelVolumeLevel(uint c, out float db); void GetChannelVolumeLevelScalar(uint c, out float v);
    void SetMute([MarshalAs(UnmanagedType.Bool)] bool m, ref Guid ctx); void GetMute([MarshalAs(UnmanagedType.Bool)] out bool m);
  }
  [ComImport, Guid("F8679F50-850A-41CF-9C72-430F290290C8"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IPolicyConfig {
    [PreserveSig] int GetMixFormat(); [PreserveSig] int GetDeviceFormat(); [PreserveSig] int ResetDeviceFormat(); [PreserveSig] int SetDeviceFormat();
    [PreserveSig] int GetProcessingPeriod(); [PreserveSig] int SetProcessingPeriod(); [PreserveSig] int GetShareMode(); [PreserveSig] int SetShareMode();
    [PreserveSig] int GetPropertyValue(); [PreserveSig] int SetPropertyValue();
    [PreserveSig] int SetDefaultEndpoint([MarshalAs(UnmanagedType.LPWStr)] string id, int role);
  }
  [ComImport, Guid("77AA99A0-1BD6-484F-8BC7-2C654C9A9B6F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IAudioSessionManager2 { [PreserveSig] int GetAudioSessionControl(); [PreserveSig] int GetSimpleAudioVolume(); void GetSessionEnumerator(out IAudioSessionEnumerator e); }
  [ComImport, Guid("E2F5BB11-0570-40CA-ACDD-3AA01277DEE8"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IAudioSessionEnumerator { void GetCount(out int n); void GetSession(int i, [MarshalAs(UnmanagedType.IUnknown)] out object s); }
  [ComImport, Guid("bfb7ff88-7239-4fc9-8fa2-07c950be9c6d"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IAudioSessionControl2 {
    [PreserveSig] int GetState(out int s); [PreserveSig] int GetDisplayName([MarshalAs(UnmanagedType.LPWStr)] out string n);
    [PreserveSig] int SetDisplayName(); [PreserveSig] int GetIconPath(); [PreserveSig] int SetIconPath(); [PreserveSig] int GetGroupingParam(); [PreserveSig] int SetGroupingParam();
    [PreserveSig] int RegisterAudioSessionNotification(); [PreserveSig] int UnregisterAudioSessionNotification();
    [PreserveSig] int GetSessionIdentifier(); [PreserveSig] int GetSessionInstanceIdentifier();
    [PreserveSig] int GetProcessId(out uint pid);
  }
  [ComImport, Guid("87CE5498-68D6-44E5-9215-6F4E2B6E4BF5"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface ISimpleAudioVolume {
    void SetMasterVolume(float v, ref Guid ctx); void GetMasterVolume(out float v);
    void SetMute([MarshalAs(UnmanagedType.Bool)] bool m, ref Guid ctx); void GetMute([MarshalAs(UnmanagedType.Bool)] out bool m);
  }
  [ComImport, Guid("2A07407E-6497-4A18-9787-32F79BD0D98F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IDeviceTopology { void GetConnectorCount(out uint n); void GetConnector(uint i, out IConnector c); }
  [ComImport, Guid("9c2c4058-23f5-41de-877a-df3af236a09e"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IConnector {
    [PreserveSig] int GetType_(out int t); [PreserveSig] int GetDataFlow(out int f); [PreserveSig] int ConnectTo(IntPtr c); [PreserveSig] int Disconnect();
    [PreserveSig] int IsConnected(out int b); void GetConnectedTo(out IConnector c);
  }
  [ComImport, Guid("AE2DE0E4-5BCA-4F2D-AA46-5D13F8FDB3A9"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IPart {
    [PreserveSig] int GetName(); [PreserveSig] int GetLocalId(); [PreserveSig] int GetGlobalId(); [PreserveSig] int GetPartType(); [PreserveSig] int GetSubType();
    [PreserveSig] int GetControlInterfaceCount(); [PreserveSig] int GetControlInterface(); [PreserveSig] int EnumPartsIncoming(); [PreserveSig] int EnumPartsOutgoing();
    [PreserveSig] int GetTopologyObject();
    void Activate(int ctx, ref Guid iid, [MarshalAs(UnmanagedType.IUnknown)] out object o);
  }
  [ComImport, Guid("28F54685-06FD-11D2-B27A-00A0C9223196"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IKsControl { [PreserveSig] int KsProperty(ref KSPROP p, uint len, IntPtr data, uint dlen, out uint ret); }

  public static class Audio {
    static IMMDeviceEnumerator En() { return (IMMDeviceEnumerator)Activator.CreateInstance(Type.GetTypeFromCLSID(new Guid("BCDE0395-E52F-467C-8E3D-C4579291692E"))); }
    static Guid Empty = Guid.Empty;
    static IAudioEndpointVolume Vol(IMMDevice d) {
      Guid iid = typeof(IAudioEndpointVolume).GUID; object o; d.Activate(ref iid, 23, IntPtr.Zero, out o); return (IAudioEndpointVolume)o;
    }
    static IMMDevice Def(int flow) { IMMDevice d; En().GetDefaultAudioEndpoint(flow, 1, out d); return d; }
    public static string Name(object dev) {
      IMMDevice d = (IMMDevice)dev; IPropertyStore ps; d.OpenPropertyStore(0, out ps);
      PKEY k = new PKEY(new Guid("a45c254e-df1c-4efd-8020-67d146a850e0"), 14); PROPVAR v; ps.GetValue(ref k, out v);
      return v.vt == 31 ? Marshal.PtrToStringUni(v.p) : "";
    }
    public static int Get(int flow) { float v; Vol(Def(flow)).GetMasterVolumeLevelScalar(out v); return (int)Math.Round(v * 100); }
    public static void Set(int flow, int pct) { Vol(Def(flow)).SetMasterVolumeLevelScalar(Math.Max(0, Math.Min(100, pct)) / 100f, ref Empty); }
    public static bool GetMute(int flow) { bool m; Vol(Def(flow)).GetMute(out m); return m; }
    public static void SetMute(int flow, bool m) { Vol(Def(flow)).SetMute(m, ref Empty); }
    public static string DefaultName(int flow) { return Name(Def(flow)); }
    public static string DefaultId(int flow) { string id; Def(flow).GetId(out id); return id; }
    // "id\tname\tstate" (state 1 = 켜짐, 8 = 빠짐)
    public static string[] List(int flow, int mask) {
      IMMDeviceCollection col; En().EnumAudioEndpoints(flow, mask, out col); int n; col.GetCount(out n);
      var r = new List<string>();
      for (int i = 0; i < n; i++) { IMMDevice d; col.Item(i, out d); string id; d.GetId(out id); int st; d.GetState(out st); r.Add(id + "\t" + Name(d) + "\t" + st); }
      return r.ToArray();
    }
    public static void SetDefault(string id) {
      var pc = (IPolicyConfig)Activator.CreateInstance(Type.GetTypeFromCLSID(new Guid("870AF99C-171D-4F9E-AF0D-E63DF40C2BC9")));
      for (int role = 0; role < 3; role++) { int hr = pc.SetDefaultEndpoint(id, role); if (hr != 0) Marshal.ThrowExceptionForHR(hr); }
    }
    static List<object> Sessions() {
      Guid iid = typeof(IAudioSessionManager2).GUID; object o; Def(0).Activate(ref iid, 23, IntPtr.Zero, out o);
      IAudioSessionEnumerator e; ((IAudioSessionManager2)o).GetSessionEnumerator(out e); int n; e.GetCount(out n);
      var r = new List<object>(); for (int i = 0; i < n; i++) { object s; e.GetSession(i, out s); r.Add(s); } return r;
    }
    // "pid\tvol\tmute"
    public static string[] Apps() {
      var r = new List<string>();
      foreach (var s in Sessions()) {
        uint pid; ((IAudioSessionControl2)s).GetProcessId(out pid); if (pid == 0) continue;
        float v; bool m; var sv = (ISimpleAudioVolume)s; sv.GetMasterVolume(out v); sv.GetMute(out m);
        r.Add(pid + "\t" + (int)Math.Round(v * 100) + "\t" + m);
      }
      return r.ToArray();
    }
    public static int SetApp(int[] pids, int pct, int mute) {
      int k = 0;
      foreach (var s in Sessions()) {
        uint pid; ((IAudioSessionControl2)s).GetProcessId(out pid); if (Array.IndexOf(pids, (int)pid) < 0) continue;
        var sv = (ISimpleAudioVolume)s;
        if (pct >= 0) sv.SetMasterVolume(Math.Max(0, Math.Min(100, pct)) / 100f, ref Empty);
        if (mute >= 0) sv.SetMute(mute == 1, ref Empty);
        k++;
      }
      return k;
    }
    // 블루투스 소리 기기 연결·끊기 (KSPROPSETID_BtAudio ONESHOT_RECONNECT/DISCONNECT, 비공식)
    public static int BtAudio(string nameLike, bool connect) {
      int ok = 0; string want = nameLike.ToLowerInvariant().Replace(" ", "");
      foreach (int flow in new int[] { 0, 1 }) {
        IMMDeviceCollection col; En().EnumAudioEndpoints(flow, 1 | 8, out col); int n; col.GetCount(out n);
        for (int i = 0; i < n; i++) {
          IMMDevice d; col.Item(i, out d);
          string nm = Name(d).ToLowerInvariant().Replace(" ", "");
          if (want.Length == 0 || !nm.Contains(want)) continue;
          try {
            Guid iidT = typeof(IDeviceTopology).GUID; object t; d.Activate(ref iidT, 23, IntPtr.Zero, out t);
            IConnector c; ((IDeviceTopology)t).GetConnector(0, out c);
            IConnector other; c.GetConnectedTo(out other);
            Guid iidK = typeof(IKsControl).GUID; object ks; ((IPart)other).Activate(23, ref iidK, out ks);
            KSPROP p = new KSPROP(); p.Set = new Guid("7FA06C40-B8F6-4C7E-8556-E8C33A12E54D"); p.Id = connect ? 0u : 1u; p.Flags = 1;
            uint ret; int hr = ((IKsControl)ks).KsProperty(ref p, (uint)Marshal.SizeOf(typeof(KSPROP)), IntPtr.Zero, 0, out ret);
            if (hr == 0) ok++;
          } catch { }
        }
      }
      return ok;
    }
  }
}
'@

$global:CsDisplay = @'
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
namespace MMPc {
  public static class Disp {
    delegate bool MonEnum(IntPtr hMon, IntPtr hdc, IntPtr rect, IntPtr data);
    [DllImport("user32.dll")] static extern bool EnumDisplayMonitors(IntPtr hdc, IntPtr clip, MonEnum cb, IntPtr data);
    [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)] public struct PHYS { public IntPtr h; [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 128)] public string desc; }
    [DllImport("dxva2.dll")] static extern bool GetNumberOfPhysicalMonitorsFromHMONITOR(IntPtr h, out uint n);
    [DllImport("dxva2.dll")] static extern bool GetPhysicalMonitorsFromHMONITOR(IntPtr h, uint n, [Out] PHYS[] arr);
    [DllImport("dxva2.dll")] static extern bool GetMonitorBrightness(IntPtr h, out uint min, out uint cur, out uint max);
    [DllImport("dxva2.dll")] static extern bool SetMonitorBrightness(IntPtr h, uint v);
    [DllImport("dxva2.dll")] static extern bool DestroyPhysicalMonitors(uint n, PHYS[] arr);
    // 외부 모니터 밝기 (DDC/CI). set < 0 이면 읽기만. "이름\t퍼센트" (지원 안 하면 -1)
    public static string[] Brightness(int set) {
      var mons = new List<IntPtr>();
      EnumDisplayMonitors(IntPtr.Zero, IntPtr.Zero, delegate (IntPtr h, IntPtr dc, IntPtr r, IntPtr d) { mons.Add(h); return true; }, IntPtr.Zero);
      var res = new List<string>();
      foreach (var hm in mons) {
        uint n; if (!GetNumberOfPhysicalMonitorsFromHMONITOR(hm, out n) || n == 0) continue;
        var arr = new PHYS[n]; if (!GetPhysicalMonitorsFromHMONITOR(hm, n, arr)) continue;
        foreach (var p in arr) {
          uint mn, cur, mx; int pct = -1;
          if (GetMonitorBrightness(p.h, out mn, out cur, out mx) && mx > mn) {
            if (set >= 0) { uint v = (uint)(mn + (mx - mn) * Math.Max(0, Math.Min(100, set)) / 100.0); if (SetMonitorBrightness(p.h, v)) cur = v; }
            pct = (int)Math.Round((cur - mn) * 100.0 / (mx - mn));
          }
          res.Add(p.desc + "\t" + pct);
        }
        DestroyPhysicalMonitors(n, arr);
      }
      return res.ToArray();
    }

    [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
    public struct DEVMODE {
      [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 32)] public string dmDeviceName;
      public short dmSpecVersion; public short dmDriverVersion; public short dmSize; public short dmDriverExtra; public int dmFields;
      public int dmPositionX; public int dmPositionY; public int dmDisplayOrientation; public int dmDisplayFixedOutput;
      public short dmColor; public short dmDuplex; public short dmYResolution; public short dmTTOption; public short dmCollate;
      [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 32)] public string dmFormName;
      public short dmLogPixels; public int dmBitsPerPel; public int dmPelsWidth; public int dmPelsHeight;
      public int dmDisplayFlags; public int dmDisplayFrequency;
      public int dmICMMethod; public int dmICMIntent; public int dmMediaType; public int dmDitherType;
      public int dmReserved1; public int dmReserved2; public int dmPanningWidth; public int dmPanningHeight;
    }
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern bool EnumDisplaySettings(string dev, int mode, ref DEVMODE dm);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int ChangeDisplaySettingsEx(string dev, ref DEVMODE dm, IntPtr hwnd, int flags, IntPtr p);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int ChangeDisplaySettingsEx(string dev, IntPtr dm, IntPtr hwnd, int flags, IntPtr p);
    static DEVMODE New() { var d = new DEVMODE(); d.dmSize = (short)Marshal.SizeOf(typeof(DEVMODE)); return d; }
    // 주 모니터: 지금 "가로x세로@Hz"
    public static string Current() { var d = New(); EnumDisplaySettings(null, -1, ref d); return d.dmPelsWidth + "x" + d.dmPelsHeight + "@" + d.dmDisplayFrequency; }
    public static string[] Modes() {
      var r = new List<string>(); var d = New();
      for (int i = 0; EnumDisplaySettings(null, i, ref d); i++) { string s = d.dmPelsWidth + "x" + d.dmPelsHeight + "@" + d.dmDisplayFrequency; if (!r.Contains(s)) r.Add(s); }
      return r.ToArray();
    }
    // keep=false: 잠시만 (저장 안 함 → Restore 로 되돌림), keep=true: 저장
    public static int Set(int w, int h, int hz, bool keep) {
      var d = New(); EnumDisplaySettings(null, -1, ref d);
      if (w > 0) { d.dmPelsWidth = w; d.dmPelsHeight = h; d.dmFields |= 0x80000 | 0x100000; }
      if (hz > 0) { d.dmDisplayFrequency = hz; d.dmFields |= 0x400000; }
      return ChangeDisplaySettingsEx(null, ref d, IntPtr.Zero, keep ? 1 : 0, IntPtr.Zero);
    }
    public static int Restore() { return ChangeDisplaySettingsEx(null, IntPtr.Zero, IntPtr.Zero, 0, IntPtr.Zero); }
  }
}
'@

$global:CsShell = @'
using System;
using System.Runtime.InteropServices;
namespace MMPc {
  [StructLayout(LayoutKind.Sequential)] public struct SPKEY { public Guid fmtid; public int pid; }
  [StructLayout(LayoutKind.Sequential)] public struct SORTCOL { public SPKEY key; public int dir; }
  [ComImport, Guid("85CB6900-4D95-11CF-960C-0080C7F4EE85"), InterfaceType(ComInterfaceType.InterfaceIsDual)]
  interface IShellWindows {
    [PreserveSig] int get_Count(out int n); [PreserveSig] int Item(); [PreserveSig] int _NewEnum(); [PreserveSig] int Register(); [PreserveSig] int RegisterPending();
    [PreserveSig] int Revoke(); [PreserveSig] int OnNavigate(); [PreserveSig] int OnActivated();
    [return: MarshalAs(UnmanagedType.IDispatch)]
    object FindWindowSW([MarshalAs(UnmanagedType.Struct)] ref object loc, [MarshalAs(UnmanagedType.Struct)] ref object root, int cls, out int hwnd, int opts);
  }
  [ComImport, Guid("6d5140c1-7436-11ce-8034-00aa006009fa"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IServiceProvider_ { void QueryService(ref Guid sid, ref Guid iid, [MarshalAs(UnmanagedType.IUnknown)] out object o); }
  [ComImport, Guid("000214E2-0000-0000-C000-000000000046"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IShellBrowser {
    [PreserveSig] int GetWindow(out IntPtr h); [PreserveSig] int ContextSensitiveHelp(int f); [PreserveSig] int InsertMenusSB(); [PreserveSig] int SetMenuSB();
    [PreserveSig] int RemoveMenusSB(); [PreserveSig] int SetStatusTextSB(); [PreserveSig] int EnableModelessSB(); [PreserveSig] int TranslateAcceleratorSB();
    [PreserveSig] int BrowseObject(); [PreserveSig] int GetViewStateStream(); [PreserveSig] int GetControlWindow(); [PreserveSig] int SendControlMsg();
    void QueryActiveShellView([MarshalAs(UnmanagedType.IUnknown)] out object v);
  }
  [ComImport, Guid("1af3a467-214f-4298-908e-06b03e0b39f9"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IFolderView2 {
    [PreserveSig] int GetCurrentViewMode(); [PreserveSig] int SetCurrentViewMode(); [PreserveSig] int GetFolder(); [PreserveSig] int Item(); [PreserveSig] int ItemCount();
    [PreserveSig] int Items(); [PreserveSig] int GetSelectionMarkedItem(); [PreserveSig] int GetFocusedItem(); [PreserveSig] int GetItemPosition(); [PreserveSig] int GetSpacing();
    [PreserveSig] int GetDefaultSpacing(); [PreserveSig] int GetAutoArrange(); [PreserveSig] int SelectItem(); [PreserveSig] int SelectAndPositionItems();
    [PreserveSig] int SetGroupBy(); [PreserveSig] int GetGroupBy(); [PreserveSig] int SetViewProperty(); [PreserveSig] int GetViewProperty();
    [PreserveSig] int SetTileViewProperties(); [PreserveSig] int SetExtendedTileViewProperties(); [PreserveSig] int SetText();
    [PreserveSig] int SetCurrentFolderFlags(uint mask, uint flags); [PreserveSig] int GetCurrentFolderFlags(out uint f);
    [PreserveSig] int GetSortColumnCount(out int n); [PreserveSig] int SetSortColumns([In, MarshalAs(UnmanagedType.LPArray)] SORTCOL[] c, int n);
  }
  public static class Desk {
    static IFolderView2 View() {
      var sw = (IShellWindows)Activator.CreateInstance(Type.GetTypeFromCLSID(new Guid("9BA05972-F6A8-11CF-A442-00A0C90A8F39")));
      object loc = null, root = null; int hwnd;
      object disp = sw.FindWindowSW(ref loc, ref root, 8, out hwnd, 1);
      Guid sid = new Guid("4C96BE40-915C-11CF-99D3-00AA004AE837"), iid = typeof(IShellBrowser).GUID; object b;
      ((IServiceProvider_)disp).QueryService(ref sid, ref iid, out b);
      object v; ((IShellBrowser)b).QueryActiveShellView(out v);
      return (IFolderView2)v;
    }
    // 아이콘 자동 정렬 켜기·끄기
    public static void AutoArrange(bool on) { int hr = View().SetCurrentFolderFlags(1, on ? 1u : 0u); if (hr < 0) Marshal.ThrowExceptionForHR(hr); }
    public static bool IsAutoArrange() { uint f; View().GetCurrentFolderFlags(out f); return (f & 1) != 0; }
    // 정렬: name·type·date·size, desc
    public static void Sort(string by, bool desc) {
      var k = new SPKEY(); k.fmtid = new Guid("B725F130-47EF-101A-A5F1-02608C9EEBAC");
      k.pid = by == "type" ? 4 : by == "date" ? 14 : by == "size" ? 12 : 10;
      var c = new SORTCOL[] { new SORTCOL { key = k, dir = desc ? -1 : 1 } };
      int hr = View().SetSortColumns(c, 1); if (hr < 0) Marshal.ThrowExceptionForHR(hr);
    }
  }
}
'@

function Use-Cs([string]$name) {
  if (-not ("MMPc.$name" -as [type])) {
    $src = @{ Audio = $global:CsAudio; Disp = $global:CsDisplay; Desk = $global:CsShell }[$name]
    Add-Type -TypeDefinition $src -Language CSharp
  }
}

# ---------------- WinRT (무선·와이파이·블루투스) ----------------

$global:WinRtReady = $false
function Use-WinRt {
  if ($global:WinRtReady) { return }
  Add-Type -AssemblyName System.Runtime.WindowsRuntime
  $ms = [System.WindowsRuntimeSystemExtensions].GetMethods()
  $global:AsTaskOp = ($ms | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation`1' })[0]
  $global:AsTaskAct = ($ms | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncAction' })[0]
  [void][Windows.Devices.Radios.Radio,Windows.System.Devices,ContentType=WindowsRuntime]
  [void][Windows.Devices.WiFi.WiFiAdapter,Windows.System.Devices,ContentType=WindowsRuntime]
  [void][Windows.Networking.Connectivity.NetworkInformation,Windows.Networking.Connectivity,ContentType=WindowsRuntime]
  [void][Windows.Networking.NetworkOperators.NetworkOperatorTetheringManager,Windows.Networking.NetworkOperators,ContentType=WindowsRuntime]
  [void][Windows.Devices.Bluetooth.BluetoothDevice,Windows.Devices.Bluetooth,ContentType=WindowsRuntime]
  [void][Windows.Devices.Bluetooth.BluetoothLEDevice,Windows.Devices.Bluetooth,ContentType=WindowsRuntime]
  [void][Windows.Devices.Enumeration.DeviceInformation,Windows.Devices.Enumeration,ContentType=WindowsRuntime]
  $global:WinRtReady = $true
}
function Await($op, [Type]$t, [int]$ms = 20000) {
  $task = $global:AsTaskOp.MakeGenericMethod($t).Invoke($null, @($op))
  if (-not $task.Wait($ms)) { throw '시간이 너무 걸려요' }
  $task.Result
}
function AwaitAct($act) {
  $task = $global:AsTaskAct.Invoke($null, @($act))
  if (-not $task.Wait(20000)) { throw '시간이 너무 걸려요' }
}

function Get-Radios {
  Use-WinRt
  [void](Await ([Windows.Devices.Radios.Radio]::RequestAccessAsync()) ([Windows.Devices.Radios.RadioAccessStatus]))
  Await ([Windows.Devices.Radios.Radio]::GetRadiosAsync()) ([System.Collections.Generic.IReadOnlyList[Windows.Devices.Radios.Radio]])
}
function Set-Radio([string]$kind, [bool]$on) {
  $rs = @(Get-Radios | Where-Object { $_.Kind -eq $kind })
  if ($rs.Count -eq 0) { throw ($(if ($kind -eq 'WiFi') { '와이파이' } else { '블루투스' }) + ' 장치가 없어요') }
  foreach ($r in $rs) {
    $st = Await ($r.SetStateAsync($(if ($on) { 'On' } else { 'Off' }))) ([Windows.Devices.Radios.RadioAccessStatus])
    if ("$st" -ne 'Allowed') { throw "Windows 가 허락하지 않았어요 ($st)" }
  }
  return $true
}

# ---------------- 소리 ----------------

function Pc-Sound($a) {
  Use-Cs Audio
  $act = Arg $a 'action' 'get'
  $flow = 0
  if ($act -like 'mic_*') { $flow = 1; $act = $act.Substring(4) }
  switch ($act) {
    'get' { return @{ volume = [MMPc.Audio]::Get($flow); muted = [MMPc.Audio]::GetMute($flow); device = [MMPc.Audio]::DefaultName($flow) } }
    'set' { [MMPc.Audio]::Set($flow, [int](Arg $a 'value' 50)); if ([int](Arg $a 'value' 50) -gt 0) { [MMPc.Audio]::SetMute($flow, $false) } }
    'up' { [MMPc.Audio]::Set($flow, [MMPc.Audio]::Get($flow) + [int](Arg $a 'value' 10)); [MMPc.Audio]::SetMute($flow, $false) }
    'down' { [MMPc.Audio]::Set($flow, [MMPc.Audio]::Get($flow) - [int](Arg $a 'value' 10)) }
    'mute' { [MMPc.Audio]::SetMute($flow, $true) }
    'unmute' { [MMPc.Audio]::SetMute($flow, $false) }
    'devices' {
      $defR = [MMPc.Audio]::DefaultId(0); $defC = ''
      try { $defC = [MMPc.Audio]::DefaultId(1) } catch {}
      $out = @()
      foreach ($f in 0, 1) {
        foreach ($l in [MMPc.Audio]::List($f, 1)) {
          $p = $l -split "`t"
          $out += @{ kind = $(if ($f -eq 0) { 'speaker' } else { 'mic' }); id = $p[0]; name = $p[1]; default = ($p[0] -eq $defR -or $p[0] -eq $defC) }
        }
      }
      return , $out
    }
    'use' {
      $want = ([string](Arg $a 'device' '')).ToLower().Replace(' ', '')
      if (-not $want) { throw 'device 가 필요해요' }
      $kind = Arg $a 'kind' 'speaker'
      $f = $(if ($kind -eq 'mic') { 1 } else { 0 })
      foreach ($l in [MMPc.Audio]::List($f, 1)) {
        $p = $l -split "`t"
        if ($p[1].ToLower().Replace(' ', '').Contains($want)) { [MMPc.Audio]::SetDefault($p[0]); return @{ device = $p[1] } }
      }
      throw "'$(Arg $a 'device')' 장치를 찾지 못했어요"
    }
    'apps' {
      $out = @()
      foreach ($l in [MMPc.Audio]::Apps()) {
        $p = $l -split "`t"
        $n = ''; try { $n = (Get-Process -Id ([int]$p[0])).ProcessName } catch {}
        $out += @{ app = $n; pid = [int]$p[0]; volume = [int]$p[1]; muted = ($p[2] -eq 'True') }
      }
      return , $out
    }
    'app' {
      $want = ([string](Arg $a 'app' '')).ToLower()
      $pids = @(Get-Process | Where-Object { $_.ProcessName.ToLower().Contains($want) -or ($_.MainWindowTitle -and $_.MainWindowTitle.ToLower().Contains($want)) } | ForEach-Object { $_.Id })
      if (-not $want -or $pids.Count -eq 0) { throw "'$want' 앱을 찾지 못했어요" }
      $v = [int](Arg $a 'value' -1); $m = -1
      if ($null -ne (Arg $a 'mute')) { $m = $(if (Arg $a 'mute') { 1 } else { 0 }) }
      $k = [MMPc.Audio]::SetApp([int[]]$pids, $v, $m)
      if ($k -eq 0) { throw "'$want' 은(는) 지금 소리를 내고 있지 않아요" }
      return @{ sessions = $k }
    }
    default { throw "모르는 action: $act" }
  }
  return @{ volume = [MMPc.Audio]::Get($flow); muted = [MMPc.Audio]::GetMute($flow) }
}

# ---------------- 화면 ----------------

function Pc-Brightness($a) {
  $set = [int](Arg $a 'value' -1)
  $out = @()
  try {
    $wb = Get-CimInstance -Namespace root/WMI -ClassName WmiMonitorBrightness -ErrorAction Stop
    if ($set -ge 0) {
      Get-CimInstance -Namespace root/WMI -ClassName WmiMonitorBrightnessMethods | Invoke-CimMethod -MethodName WmiSetBrightness -Arguments @{ Timeout = [uint32]1; Brightness = [byte]$set } | Out-Null
      $wb = Get-CimInstance -Namespace root/WMI -ClassName WmiMonitorBrightness
    }
    foreach ($w in @($wb)) { $out += @{ monitor = '노트북 화면'; brightness = [int]$w.CurrentBrightness } }
  } catch {}
  Use-Cs Disp
  foreach ($l in [MMPc.Disp]::Brightness($set)) {
    $p = $l -split "`t"
    $out += @{ monitor = $p[0]; brightness = [int]$p[1] }
  }
  if ($out.Count -eq 0) { throw '밝기를 바꿀 수 있는 화면이 없어요 (모니터의 DDC/CI 를 켜야 할 수 있어요)' }
  return , $out
}

function Pc-Resolution($a) {
  Use-Cs Disp
  switch (Arg $a 'action' 'get') {
    'get' { return @{ current = [MMPc.Disp]::Current() } }
    'modes' { return @{ current = [MMPc.Disp]::Current(); modes = @([MMPc.Disp]::Modes()) } }
    'try' {
      $r = [MMPc.Disp]::Set([int](Arg $a 'width' 0), [int](Arg $a 'height' 0), [int](Arg $a 'hz' 0), $false)
      if ($r -ne 0) { throw "이 화면에서 쓸 수 없는 설정이에요 ($r)" }
      return @{ current = [MMPc.Disp]::Current() }
    }
    'keep' {
      $cur = [MMPc.Disp]::Current() -split '[x@]'
      $r = [MMPc.Disp]::Set([int]$cur[0], [int]$cur[1], [int]$cur[2], $true)
      return @{ current = [MMPc.Disp]::Current(); saved = ($r -eq 0) }
    }
    'restore' { [void][MMPc.Disp]::Restore(); return @{ current = [MMPc.Disp]::Current() } }
  }
}

function Pc-DesktopIcons($a) {
  Use-Cs Desk
  switch (Arg $a 'action' 'get') {
    'arrange_on' { [MMPc.Desk]::AutoArrange($true) }
    'arrange_off' { [MMPc.Desk]::AutoArrange($false) }
    'sort' { [MMPc.Desk]::Sort([string](Arg $a 'by' 'name'), [bool](Arg $a 'desc' $false)) }
  }
  return @{ auto_arrange = [MMPc.Desk]::IsAutoArrange() }
}

# ---------------- 무선 ----------------

function Pc-Radio($a) {
  $kind = Arg $a 'kind' 'WiFi'
  switch (Arg $a 'action' 'get') {
    'on' { [void](Set-Radio $kind $true) }
    'off' { [void](Set-Radio $kind $false) }
    'airplane_on' { foreach ($r in Get-Radios) { [void](Await ($r.SetStateAsync('Off')) ([Windows.Devices.Radios.RadioAccessStatus])) } }
    'airplane_off' { foreach ($r in Get-Radios) { [void](Await ($r.SetStateAsync('On')) ([Windows.Devices.Radios.RadioAccessStatus])) } }
  }
  $out = @()
  foreach ($r in Get-Radios) { $out += @{ kind = "$($r.Kind)"; name = $r.Name; on = ("$($r.State)" -eq 'On') } }
  return , $out
}

function Get-WifiAdapter {
  Use-WinRt
  $acc = Await ([Windows.Devices.WiFi.WiFiAdapter]::RequestAccessAsync()) ([Windows.Devices.WiFi.WiFiAccessStatus])
  if ("$acc" -ne 'Allowed') { throw "와이파이에 접근할 수 없어요 ($acc) — Windows 설정 › 개인 정보 › 위치에서 데스크톱 앱 허용이 필요할 수 있어요" }
  $ads = Await ([Windows.Devices.WiFi.WiFiAdapter]::FindAllAdaptersAsync()) ([System.Collections.Generic.IReadOnlyList[Windows.Devices.WiFi.WiFiAdapter]])
  if ($ads.Count -eq 0) { throw '와이파이 장치가 없어요' }
  return $ads[0]
}

function Wifi-Status {
  Use-WinRt
  $p = [Windows.Networking.Connectivity.NetworkInformation]::GetInternetConnectionProfile()
  $r = @{ internet = ($null -ne $p) }
  foreach ($cp in [Windows.Networking.Connectivity.NetworkInformation]::GetConnectionProfiles()) {
    if ($cp.IsWlanConnectionProfile -and "$($cp.GetNetworkConnectivityLevel())" -ne 'None') {
      $r.wifi = $cp.WlanConnectionProfileDetails.GetConnectedSsid()
      $bars = $cp.GetSignalBars(); if ($null -ne $bars) { $r.bars = [int]$bars }
    }
  }
  if ($p -and -not $p.IsWlanConnectionProfile) { $r.wired = $p.ProfileName }
  return $r
}

function Pc-Wifi($a) {
  switch (Arg $a 'action' 'status') {
    'status' { return Wifi-Status }
    'list' {
      $ad = Get-WifiAdapter
      AwaitAct ($ad.ScanAsync())
      $seen = @{}; $out = @()
      foreach ($n in $ad.NetworkReport.AvailableNetworks | Sort-Object -Property NetworkRssiInDecibelMilliwatts -Descending) {
        if (-not $n.Ssid -or $seen[$n.Ssid]) { continue }
        $seen[$n.Ssid] = 1
        $out += @{ ssid = $n.Ssid; bars = [int]$n.SignalBars; secure = ("$($n.SecuritySettings.NetworkAuthenticationType)" -ne 'Open80211') }
      }
      return , $out
    }
  }
}

function Pc-Hotspot($a) {
  Use-WinRt
  $p = [Windows.Networking.Connectivity.NetworkInformation]::GetInternetConnectionProfile()
  if (-not $p) { throw '인터넷에 연결돼 있지 않아 핫스팟을 켤 수 없어요' }
  $tm = [Windows.Networking.NetworkOperators.NetworkOperatorTetheringManager]::CreateFromConnectionProfile($p)
  switch (Arg $a 'action' 'status') {
    'on' { $r = Await ($tm.StartTetheringAsync()) ([Windows.Networking.NetworkOperators.NetworkOperatorTetheringOperationResult]); if ("$($r.Status)" -ne 'Success') { throw "핫스팟을 켜지 못했어요 ($($r.Status))" } }
    'off' { $r = Await ($tm.StopTetheringAsync()) ([Windows.Networking.NetworkOperators.NetworkOperatorTetheringOperationResult]) }
  }
  return @{ on = ("$($tm.TetheringOperationalState)" -eq 'On'); name = $tm.GetCurrentAccessPointConfiguration().Ssid; clients = [int]$tm.ClientCount }
}

# ---------------- 블루투스 ----------------

function Pc-Bluetooth($a) {
  switch (Arg $a 'action' 'devices') {
    'on' { [void](Set-Radio 'Bluetooth' $true); return @{ on = $true } }
    'off' { [void](Set-Radio 'Bluetooth' $false); return @{ on = $false } }
    'devices' {
      $out = @()
      # 1) WinRT 장치 목록 (연결 여부가 정확함) — 6초 안에 답이 없으면 2) 장치 관리자 목록
      try {
        Use-WinRt
        $props = [string[]]@('System.Devices.Aep.IsConnected')
        foreach ($pr in @(@('{e0cbf06c-cd8b-4647-bb8a-263b43f0f974}', 'classic'), @('{bb7bb05e-5972-42b5-94fc-76eaa7084d49}', 'le'))) {
          $q = 'System.Devices.Aep.ProtocolId:="' + $pr[0] + '" AND System.Devices.Aep.IsPaired:=System.StructuredQueryType.Boolean#True'
          $op = [Windows.Devices.Enumeration.DeviceInformation]::FindAllAsync($q, $props, [Windows.Devices.Enumeration.DeviceInformationKind]::AssociationEndpoint)
          foreach ($d in (Await $op ([Windows.Devices.Enumeration.DeviceInformationCollection]) 6000)) {
            if (-not $d.Name) { continue }
            $c = $false; try { $c = [bool]$d.Properties['System.Devices.Aep.IsConnected'] } catch {}
            $out += @{ name = $d.Name; connected = $c; type = $pr[1] }
          }
        }
      } catch {
        $out = @()
        $seen = @{}
        foreach ($p in @(Get-PnpDevice -Class Bluetooth -ErrorAction SilentlyContinue | Where-Object { $_.InstanceId -like 'BTHENUM\DEV_*' -or $_.InstanceId -like 'BTHLE\DEV_*' })) {
          $n = $p.FriendlyName
          if (-not $n -or $seen[$n]) { continue }
          $seen[$n] = $true
          $out += @{ name = $n; connected = ($p.Status -eq 'OK' -and $p.Present); type = $(if ($p.InstanceId -like 'BTHLE*') { 'le' } else { 'classic' }); note = '연결 여부는 대략' }
        }
      }
      # 배터리 (기기가 알려 줄 때만) — 항목마다 묻으면 수십 초라 한 번에, 8초 넘으면 건너뜀
      try {
        $job = Start-Job -ScriptBlock {
          $ids = @(Get-PnpDevice -PresentOnly -ErrorAction Stop | Where-Object { $_.InstanceId -like 'BTHENUM\*' -or $_.InstanceId -like 'BTHLE\*' -or $_.InstanceId -like 'BTHLEDEVICE\*' })
          if ($ids.Count -eq 0) { return }
          $names = @{}; foreach ($p in $ids) { $names[$p.InstanceId] = $p.FriendlyName }
          foreach ($r in @(Get-PnpDeviceProperty -InstanceId ([string[]]($ids.InstanceId)) -KeyName '{104EA319-6EE2-4701-BD47-8DDBF425BBE5} 2' -ErrorAction SilentlyContinue)) {
            if ($null -ne $r.Data) { [pscustomobject]@{ name = $names[$r.InstanceId]; battery = [int]$r.Data } }
          }
        }
        if (Wait-Job $job -Timeout 8) {
          foreach ($r in @(Receive-Job $job)) { foreach ($o in $out) { if (-not $o.battery -and $r.name -and $r.name.Contains($o.name)) { $o.battery = $r.battery } } }
        }
        Remove-Job $job -Force -ErrorAction SilentlyContinue
      } catch {}
      return , $out
    }
    'connect' { Use-Cs Audio; $n = [MMPc.Audio]::BtAudio([string](Arg $a 'name' ''), $true); if ($n -eq 0) { throw '연결하지 못했어요 (페어링된 소리 기기만 되고, 기기가 켜져 있어야 해요)' }; return @{ ok = $n } }
    'disconnect' { Use-Cs Audio; $n = [MMPc.Audio]::BtAudio([string](Arg $a 'name' ''), $false); if ($n -eq 0) { throw '끊지 못했어요 (페어링된 소리 기기만 돼요)' }; return @{ ok = $n } }
  }
}

# ---------------- 그 밖의 설정 ----------------

function Pc-Culture($a) {
  $c = [string](Arg $a 'value' '')
  if ($c) { Set-Culture -CultureInfo $c }
  return @{ culture = (Get-Culture).Name }
}

function Pc-Printer($a) {
  $act = Arg $a 'action' 'list'
  $want = ([string](Arg $a 'name' '')).ToLower()
  $find = {
    $p = @(Get-CimInstance -ClassName Win32_Printer) | Where-Object { $_.Name.ToLower().Contains($want) } | Select-Object -First 1
    if (-not $p) { throw "'$want' 프린터를 찾지 못했어요" }
    $p
  }
  switch ($act) {
    'default' {
      $p = & $find
      Set-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows NT\CurrentVersion\Windows' -Name LegacyDefaultPrinterMode -Value 1 -Type DWord
      Invoke-CimMethod -InputObject $p -MethodName SetDefaultPrinter | Out-Null
    }
    # 공유된 네트워크 프린터 연결 (\\PC이름\프린터). 드라이버를 받아야 하면 Windows 가 권한 창을 띄울 수 있음 (사용자가)
    'connect' {
      $path = [string](Arg $a 'path' '')
      if ($path -notmatch '^\\\\[^\\]+\\.+') { throw '공유 프린터 주소(\\PC이름\프린터)가 필요해요. 새 프린터 찾기·드라이버 설치는 Windows 설정 › 프린터에서 해 주세요' }
      Add-Printer -ConnectionName $path
    }
    'queue' {
      $out = @()
      foreach ($p in @(Get-Printer)) {
        foreach ($j in @(Get-PrintJob -PrinterName $p.Name -ErrorAction SilentlyContinue)) {
          $out += @{ printer = $p.Name; id = [int]$j.Id; document = $j.DocumentName; status = "$($j.JobStatus)"; pages = [int]$j.TotalPages }
        }
      }
      return , $out
    }
    'cancel' {
      $n = 0
      foreach ($p in @(Get-Printer)) {
        if ($want -and -not $p.Name.ToLower().Contains($want)) { continue }
        foreach ($j in @(Get-PrintJob -PrinterName $p.Name -ErrorAction SilentlyContinue)) { Remove-PrintJob -InputObject $j -ErrorAction SilentlyContinue; $n++ }
      }
      return @{ cancelled = $n }
    }
    # 파일 인쇄: 그 파일을 여는 프로그램의 '인쇄' (PDF 는 PDF 프로그램이 인쇄를 지원해야 함)
    'print' {
      $path = [string](Arg $a 'path' '')
      if (-not (Test-Path -LiteralPath $path -PathType Leaf)) { throw "파일이 없어요: $path" }
      $copies = [Math]::Max(1, [Math]::Min(20, [int](Arg $a 'copies' 1)))
      $pn = $null
      if ($want) { $pn = (& $find).Name }
      for ($i = 0; $i -lt $copies; $i++) {
        if ($pn) { Start-Process -FilePath $path -Verb PrintTo -ArgumentList ('"' + $pn + '"') -WindowStyle Hidden }
        else { Start-Process -FilePath $path -Verb Print -WindowStyle Hidden }
        Start-Sleep -Milliseconds 800
      }
      return @{ printing = [IO.Path]::GetFileName($path); copies = $copies; printer = $(if ($pn) { $pn } else { (Get-CimInstance Win32_Printer -Filter 'Default=True').Name }) }
    }
  }
  return , @(Get-CimInstance -ClassName Win32_Printer | ForEach-Object { @{ name = $_.Name; default = [bool]$_.Default; offline = [bool]$_.WorkOffline; shared = [bool]$_.Network } })
}

# 시작 프로그램 (내 계정: HKCU Run + 시작 폴더)
function Pc-Startup($a) {
  $runKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
  $appr = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run'
  $apprF = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\StartupFolder'
  $items = @()
  $rk = Get-Item -Path $runKey -ErrorAction SilentlyContinue
  if ($rk) { foreach ($n in $rk.GetValueNames()) { if ($n) { $items += @{ name = $n; where = 'run'; cmd = [string]$rk.GetValue($n) } } } }
  $sf = [Environment]::GetFolderPath('Startup')
  foreach ($f in Get-ChildItem -LiteralPath $sf -File -ErrorAction SilentlyContinue) { if ($f.Name -ne 'desktop.ini') { $items += @{ name = $f.Name; where = 'folder'; cmd = $f.FullName } } }
  foreach ($i in $items) {
    $k = $(if ($i.where -eq 'run') { $appr } else { $apprF })
    $v = (Get-ItemProperty -Path $k -Name $i.name -ErrorAction SilentlyContinue).($i.name)
    $i.on = -not ($v -and ($v[0] % 2 -eq 1))
  }
  $act = Arg $a 'action' 'list'
  if ($act -eq 'enable' -or $act -eq 'disable') {
    $want = ([string](Arg $a 'name' '')).ToLower()
    $it = $items | Where-Object { $_.name.ToLower().Contains($want) } | Select-Object -First 1
    if (-not $want -or -not $it) { throw "'$want' 시작 프로그램을 찾지 못했어요 (내 계정 것만 바꿀 수 있어요)" }
    $k = $(if ($it.where -eq 'run') { $appr } else { $apprF })
    if (-not (Test-Path $k)) { New-Item -Path $k -Force | Out-Null }
    $bytes = [byte[]](0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
    $bytes[0] = $(if ($act -eq 'enable') { 2 } else { 3 })
    if ($act -eq 'disable') { [BitConverter]::GetBytes((Get-Date).ToFileTime()).CopyTo($bytes, 4) }
    Set-ItemProperty -Path $k -Name $it.name -Value $bytes -Type Binary
    $it.on = ($act -eq 'enable')
  }
  return , $items
}

function Pc-Recycle($a) {
  Add-Type -AssemblyName Microsoft.VisualBasic
  $n = 0
  foreach ($p in @($a.paths)) {
    if (Test-Path -LiteralPath $p -PathType Container) { [Microsoft.VisualBasic.FileIO.FileSystem]::DeleteDirectory($p, 'OnlyErrorDialogs', 'SendToRecycleBin') }
    else { [Microsoft.VisualBasic.FileIO.FileSystem]::DeleteFile($p, 'OnlyErrorDialogs', 'SendToRecycleBin') }
    $n++
  }
  return @{ recycled = $n }
}

function Pc-Info($a) {
  $os = Get-CimInstance Win32_OperatingSystem
  $r = @{}
  $r.uptime_hours = [math]::Round(((Get-Date) - $os.LastBootUpTime).TotalHours, 1)
  $r.ram_used_gb = [math]::Round(($os.TotalVisibleMemorySize - $os.FreePhysicalMemory) / 1MB, 1)
  $r.ram_total_gb = [math]::Round($os.TotalVisibleMemorySize / 1MB, 1)
  try { $r.cpu_percent = [int](Get-CimInstance Win32_PerfFormattedData_PerfOS_Processor -Filter "Name='_Total'").PercentProcessorTime } catch {}
  try {
    $b = @(Get-CimInstance Win32_Battery)
    if ($b.Count -gt 0) { $r.battery_percent = [int]$b[0].EstimatedChargeRemaining; $r.charging = ($b[0].BatteryStatus -eq 2 -or $b[0].BatteryStatus -ge 6) }
  } catch {}
  try {
    $n = @(Get-CimInstance Win32_PerfFormattedData_Tcpip_NetworkInterface)
    $r.net_down_mbps = [math]::Round((($n | Measure-Object BytesReceivedPersec -Sum).Sum) * 8 / 1MB, 2)
    $r.net_up_mbps = [math]::Round((($n | Measure-Object BytesSentPersec -Sum).Sum) * 8 / 1MB, 2)
  } catch {}
  $smi = Get-Command nvidia-smi.exe -ErrorAction SilentlyContinue
  if ($smi) {
    $g = (& $smi.Source --query-gpu=name,utilization.gpu,memory.used,memory.total,temperature.gpu --format=csv,noheader,nounits 2>$null | Select-Object -First 1) -split ',\s*'
    if ($g.Count -ge 5) { $r.gpu = @{ name = $g[0]; percent = [int]$g[1]; mem_used_mb = [int]$g[2]; mem_total_mb = [int]$g[3]; temp_c = [int]$g[4] } }
  }
  return $r
}

function Pc-Vpn($a) {
  return , @(Get-VpnConnection -ErrorAction SilentlyContinue | ForEach-Object { @{ name = $_.Name; server = $_.ServerAddress; connected = ("$($_.ConnectionStatus)" -eq 'Connected') } })
}
