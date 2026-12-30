using System;
using System.IO;
using System.Text.Json;
using NetMode.Models;

namespace NetMode.Services;

/// <summary>
/// Reads and writes %AppData%\NetMode\config.json. A missing or corrupt file
/// always falls back to safe defaults and never stops the app from starting.
/// </summary>
public static class ConfigService
{
    public const int CurrentSchema = 1;

    private static readonly JsonSerializerOptions JsonOptions = new()
    {
        WriteIndented = true,
    };

    /// <summary>%AppData%\NetMode - never inside the install folder or the repository.</summary>
    public static string AppDataDir =>
        Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData), "NetMode");

    public static string ConfigPath => Path.Combine(AppDataDir, "config.json");

    public static AppConfig Load()
    {
        try
        {
            if (File.Exists(ConfigPath))
            {
                string json = File.ReadAllText(ConfigPath);
                AppConfig? loaded = JsonSerializer.Deserialize<AppConfig>(json);
                if (loaded != null)
                {
                    Normalize(loaded);
                    return loaded;
                }
            }
        }
        catch
        {
            // Corrupt or unreadable settings: fall back to defaults.
        }

        var fresh = new AppConfig();
        Normalize(fresh);
        return fresh;
    }

    public static void Save(AppConfig config)
    {
        try
        {
            Normalize(config);
            Directory.CreateDirectory(AppDataDir);
            string json = JsonSerializer.Serialize(config, JsonOptions);
            File.WriteAllText(ConfigPath, json);
        }
        catch
        {
            // Settings persistence must never crash the app.
        }
    }

    public static void Normalize(AppConfig config)
    {
        if (config.Schema <= 0)
        {
            config.Schema = CurrentSchema;
        }

        config.Mode = (config.Mode ?? string.Empty).Trim().ToLowerInvariant();
        if (config.Mode is not ("doh" or "split" or "ech"))
        {
            config.Mode = AppConfig.DefaultMode;
        }

        config.DoHUrl = (config.DoHUrl ?? string.Empty).Trim();
        if (!IsValidDoHUrl(config.DoHUrl))
        {
            config.DoHUrl = AppConfig.DefaultDoHUrl;
        }

        if (config.SplitSize < AppConfig.MinSplitSize || config.SplitSize > AppConfig.MaxSplitSize)
        {
            config.SplitSize = AppConfig.DefaultSplitSize;
        }

        if (config.ProxyPort < 1 || config.ProxyPort > 65535)
        {
            config.ProxyPort = AppConfig.DefaultProxyPort;
        }
    }

    public static bool IsValidDoHUrl(string? raw)
    {
        if (string.IsNullOrWhiteSpace(raw))
        {
            return false;
        }

        string value = raw.Trim();
        if (value.Length > 2048)
        {
            return false;
        }

        if (!Uri.TryCreate(value, UriKind.Absolute, out Uri? uri))
        {
            return false;
        }

        bool schemeOk = uri.Scheme == Uri.UriSchemeHttps || uri.Scheme == Uri.UriSchemeHttp;
        return schemeOk && !string.IsNullOrEmpty(uri.Host);
    }
}
