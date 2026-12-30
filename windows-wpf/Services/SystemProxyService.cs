using System;
using System.IO;
using System.Runtime.InteropServices;
using System.Text.Json;
using System.Text.Json.Serialization;
using Microsoft.Win32;

namespace NetMode.Services;

/// <summary>
/// Snapshot of the user's original Windows Internet Settings proxy values.
/// Persisted to %AppData%\NetMode\proxy-backup.json BEFORE the registry is
/// touched so that even a hard crash cannot lose the original settings.
/// </summary>
public sealed class ProxySnapshot
{
    [JsonPropertyName("taken_at_utc")]
    public string TakenAtUtc { get; set; } = string.Empty;

    [JsonPropertyName("applied_server")]
    public string AppliedServer { get; set; } = string.Empty;

    [JsonPropertyName("proxy_enable_existed")]
    public bool ProxyEnableExisted { get; set; }

    [JsonPropertyName("proxy_enable")]
    public int ProxyEnable { get; set; }

    [JsonPropertyName("proxy_server_existed")]
    public bool ProxyServerExisted { get; set; }

    [JsonPropertyName("proxy_server")]
    public string? ProxyServer { get; set; }

    [JsonPropertyName("proxy_override_existed")]
    public bool ProxyOverrideExisted { get; set; }

    [JsonPropertyName("proxy_override")]
    public string? ProxyOverride { get; set; }
}

/// <summary>
/// Safe automatic Windows system proxy. Reads and snapshots the user's original
/// HKCU\...\Internet Settings values, applies ProxyEnable/ProxyServer/ProxyOverride,
/// and notifies WinINET (InternetSetOptionW) so Chromium/Electron apps pick it up.
/// Restore puts the exact original values back and is safe to call repeatedly.
/// </summary>
public static class SystemProxyService
{
    private const string InternetSettingsKey = @"Software\Microsoft\Windows\CurrentVersion\Internet Settings";
    private const string ProxyEnableName = "ProxyEnable";
    private const string ProxyServerName = "ProxyServer";
    private const string ProxyOverrideName = "ProxyOverride";

    /// <summary>Bypass list applied while connected (LAN and loopback stay direct).</summary>
    public const string DefaultOverride = "<local>;localhost;127.*;10.*;172.16.*;192.168.*";

    private const int InternetOptionRefresh = 37;
    private const int InternetOptionSettingsChanged = 39;

    public const string BackupFileName = "proxy-backup.json";

    private static readonly JsonSerializerOptions JsonOptions = new()
    {
        WriteIndented = true,
    };

    private static readonly object Gate = new();
    private static ProxySnapshot? _active;

    private static string BackupPath => Path.Combine(ConfigService.AppDataDir, BackupFileName);

    [DllImport("wininet.dll", SetLastError = true, EntryPoint = "InternetSetOptionW")]
    private static extern bool InternetSetOptionW(IntPtr hInternet, int dwOption, IntPtr lpBuffer, int dwBufferLength);

    /// <summary>True while NetMode owns the system proxy in this process.</summary>
    public static bool IsApplied
    {
        get
        {
            lock (Gate)
            {
                return _active != null;
            }
        }
    }

    /// <summary>
    /// Points the Windows system proxy at 127.0.0.1:&lt;port&gt;. The original values are
    /// snapshotted and written to proxy-backup.json before the registry changes.
    /// </summary>
    public static bool Apply(int port, out string? error)
    {
        error = null;
        lock (Gate)
        {
            try
            {
                // If an older backup is still lying around (for example from a crash),
                // restore it first so the new snapshot captures the true original values.
                if (_active == null && File.Exists(BackupPath))
                {
                    RestoreLocked();
                }

                string appliedServer = "127.0.0.1:" + port;
                ProxySnapshot snapshot;
                if (_active != null)
                {
                    snapshot = _active;
                    snapshot.AppliedServer = appliedServer;
                }
                else
                {
                    snapshot = ReadCurrent();
                    snapshot.AppliedServer = appliedServer;
                    snapshot.TakenAtUtc = DateTime.UtcNow.ToString("o");
                }

                // Backup first, then modify the registry.
                WriteBackup(snapshot);
                _active = snapshot;

                WriteProxy(enabled: true, server: appliedServer, overrides: DefaultOverride);
                NotifyInternetSettingsChanged();
                return true;
            }
            catch (Exception ex)
            {
                error = ex.Message;
                return false;
            }
        }
    }

    /// <summary>
    /// Restores the exact original proxy values (or recovers from proxy-backup.json
    /// after a crash). Safe to call when nothing was applied.
    /// </summary>
    public static void Restore()
    {
        lock (Gate)
        {
            RestoreLocked();
        }
    }

    /// <summary>Called once at startup: repairs the system proxy if a previous run crashed.</summary>
    public static void RecoverFromCrashIfNeeded()
    {
        lock (Gate)
        {
            if (_active == null && File.Exists(BackupPath))
            {
                RestoreLocked();
            }
        }
    }

    private static void RestoreLocked()
    {
        ProxySnapshot? snapshot = _active;
        if (snapshot == null)
        {
            if (!File.Exists(BackupPath))
            {
                return;
            }

            snapshot = ReadBackup();
            if (snapshot == null)
            {
                // Unreadable backup: nothing safe to restore from, drop the stale file.
                TryDeleteBackup();
                return;
            }
        }

        try
        {
            ProxySnapshot current = ReadCurrent();

            // Only put the original values back if the current value is still the one
            // NetMode wrote. If the user changed the system proxy themselves in the
            // meantime, leave their newer setting alone.
            bool stillOurs = !string.IsNullOrEmpty(snapshot.AppliedServer)
                && string.Equals(current.ProxyServer ?? string.Empty, snapshot.AppliedServer, StringComparison.OrdinalIgnoreCase);

            if (stillOurs)
            {
                WriteOriginal(snapshot);
                NotifyInternetSettingsChanged();
            }

            _active = null;
            TryDeleteBackup();
        }
        catch
        {
            // Keep the in-memory snapshot and the backup file so a later attempt
            // (App.OnExit) or the next launch can retry the restore.
        }
    }

    private static ProxySnapshot ReadCurrent()
    {
        using RegistryKey key = Registry.CurrentUser.OpenSubKey(InternetSettingsKey, writable: false)
            ?? throw new InvalidOperationException("The Windows Internet Settings registry key could not be opened.");

        var snapshot = new ProxySnapshot();

        object? enable = key.GetValue(ProxyEnableName);
        snapshot.ProxyEnableExisted = enable != null;
        snapshot.ProxyEnable = enable == null ? 0 : Convert.ToInt32(enable);

        object? server = key.GetValue(ProxyServerName);
        snapshot.ProxyServerExisted = server != null;
        snapshot.ProxyServer = server as string;

        object? overrides = key.GetValue(ProxyOverrideName);
        snapshot.ProxyOverrideExisted = overrides != null;
        snapshot.ProxyOverride = overrides as string;

        return snapshot;
    }

    private static void WriteProxy(bool enabled, string server, string overrides)
    {
        using RegistryKey key = Registry.CurrentUser.OpenSubKey(InternetSettingsKey, writable: true)
            ?? throw new InvalidOperationException("The Windows Internet Settings registry key could not be opened for writing.");

        key.SetValue(ProxyEnableName, enabled ? 1 : 0, RegistryValueKind.DWord);
        key.SetValue(ProxyServerName, server, RegistryValueKind.String);
        key.SetValue(ProxyOverrideName, overrides, RegistryValueKind.String);
    }

    private static void WriteOriginal(ProxySnapshot snapshot)
    {
        using RegistryKey key = Registry.CurrentUser.OpenSubKey(InternetSettingsKey, writable: true)
            ?? throw new InvalidOperationException("The Windows Internet Settings registry key could not be opened for writing.");

        if (snapshot.ProxyEnableExisted)
        {
            key.SetValue(ProxyEnableName, snapshot.ProxyEnable, RegistryValueKind.DWord);
        }
        else
        {
            key.DeleteValue(ProxyEnableName, throwOnMissingValue: false);
        }

        if (snapshot.ProxyServerExisted)
        {
            key.SetValue(ProxyServerName, snapshot.ProxyServer ?? string.Empty, RegistryValueKind.String);
        }
        else
        {
            key.DeleteValue(ProxyServerName, throwOnMissingValue: false);
        }

        if (snapshot.ProxyOverrideExisted)
        {
            key.SetValue(ProxyOverrideName, snapshot.ProxyOverride ?? string.Empty, RegistryValueKind.String);
        }
        else
        {
            key.DeleteValue(ProxyOverrideName, throwOnMissingValue: false);
        }
    }

    private static void WriteBackup(ProxySnapshot snapshot)
    {
        Directory.CreateDirectory(ConfigService.AppDataDir);
        File.WriteAllText(BackupPath, JsonSerializer.Serialize(snapshot, JsonOptions));
    }

    private static ProxySnapshot? ReadBackup()
    {
        try
        {
            string json = File.ReadAllText(BackupPath);
            return JsonSerializer.Deserialize<ProxySnapshot>(json);
        }
        catch
        {
            return null;
        }
    }

    private static void TryDeleteBackup()
    {
        try
        {
            if (File.Exists(BackupPath))
            {
                File.Delete(BackupPath);
            }
        }
        catch
        {
            // Best effort.
        }
    }

    private static void NotifyInternetSettingsChanged()
    {
        try
        {
            InternetSetOptionW(IntPtr.Zero, InternetOptionSettingsChanged, IntPtr.Zero, 0);
            InternetSetOptionW(IntPtr.Zero, InternetOptionRefresh, IntPtr.Zero, 0);
        }
        catch
        {
            // WinINET notification is best effort; the registry values are already written.
        }
    }
}
