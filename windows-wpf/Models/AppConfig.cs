using System.Text.Json.Serialization;

namespace NetMode.Models;

/// <summary>
/// Persisted user settings (%AppData%\NetMode\config.json). Field names match
/// the v0.2 desktop config so existing settings keep working after upgrade.
/// </summary>
public sealed class AppConfig
{
    public const string DefaultMode = "doh";
    public const string DefaultDoHUrl = "https://cloudflare-dns.com/dns-query";
    public const int DefaultSplitSize = 2;
    public const int MinSplitSize = 2;
    public const int MaxSplitSize = 64;
    public const int DefaultProxyPort = 8080;

    [JsonPropertyName("schema")]
    public int Schema { get; set; } = 1;

    [JsonPropertyName("mode")]
    public string Mode { get; set; } = DefaultMode;

    [JsonPropertyName("doh_url")]
    public string DoHUrl { get; set; } = DefaultDoHUrl;

    [JsonPropertyName("split_size")]
    public int SplitSize { get; set; } = DefaultSplitSize;

    [JsonPropertyName("proxy_port")]
    public int ProxyPort { get; set; } = DefaultProxyPort;

    [JsonPropertyName("welcome_completed")]
    public bool WelcomeCompleted { get; set; }

    /// <summary>
    /// When ON (the default), Connect points the Windows system proxy at
    /// 127.0.0.1:&lt;port&gt; so browsers and WinINET-aware apps use NetMode.
    /// </summary>
    [JsonPropertyName("system_proxy_enabled")]
    public bool SystemProxyEnabled { get; set; } = true;

    [JsonPropertyName("start_minimized")]
    public bool StartMinimized { get; set; }
}
