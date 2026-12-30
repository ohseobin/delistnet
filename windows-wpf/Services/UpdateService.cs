using System;
using System.Diagnostics;
using System.Net;
using System.Net.Http;
using System.Text.Json;
using System.Threading;
using System.Threading.Tasks;

namespace NetMode.Services;

public enum UpdateStatus
{
    Idle,
    Checking,
    Available,
    UpToDate,
    NoRelease,
    Error,
}

public sealed record UpdateResult(UpdateStatus Status, string? Latest, string? ReleaseUrl, string? Message);

/// <summary>
/// GitHub Releases update check for the WPF app. The only URL it will ever open
/// in a browser is under https://github.com/ohseobin/delistnet/.
/// </summary>
public static class UpdateService
{
    public const string CurrentVersion = "v0.3.1";
    public const string ReleaseApiUrl = "https://api.github.com/repos/ohseobin/delistnet/releases/latest";
    public const string ReleasesUrl = "https://github.com/ohseobin/delistnet/releases";
    public const string RepoUrl = "https://github.com/ohseobin/delistnet";
    private const string AllowedReleasePrefix = "https://github.com/ohseobin/delistnet/";

    private static readonly HttpClient Http = CreateClient();

    private static HttpClient CreateClient()
    {
        // UseProxy=false: the update check must work independently of NetMode's own proxy.
        var handler = new SocketsHttpHandler
        {
            UseProxy = false,
            AllowAutoRedirect = true,
        };
        var client = new HttpClient(handler)
        {
            Timeout = TimeSpan.FromSeconds(8),
        };
        return client;
    }

    public static async Task<UpdateResult> CheckAsync(CancellationToken cancellationToken = default)
    {
        try
        {
            using var request = new HttpRequestMessage(HttpMethod.Get, ReleaseApiUrl);
            request.Headers.TryAddWithoutValidation("Accept", "application/vnd.github+json");
            request.Headers.TryAddWithoutValidation("User-Agent", "NetMode/" + CurrentVersion);
            request.Headers.TryAddWithoutValidation("X-GitHub-Api-Version", "2022-11-28");

            using HttpResponseMessage response = await Http
                .SendAsync(request, HttpCompletionOption.ResponseHeadersRead, cancellationToken)
                .ConfigureAwait(false);

            if (response.StatusCode == HttpStatusCode.NotFound)
            {
                return new UpdateResult(UpdateStatus.NoRelease, null, null, null);
            }

            if (!response.IsSuccessStatusCode)
            {
                return new UpdateResult(
                    UpdateStatus.Error,
                    null,
                    null,
                    "GitHub API returned HTTP " + (int)response.StatusCode + ".");
            }

            await using var stream = await response.Content.ReadAsStreamAsync(cancellationToken).ConfigureAwait(false);
            using JsonDocument document = await JsonDocument
                .ParseAsync(stream, cancellationToken: cancellationToken)
                .ConfigureAwait(false);

            string? tag = null;
            string? htmlUrl = null;
            if (document.RootElement.ValueKind == JsonValueKind.Object)
            {
                if (document.RootElement.TryGetProperty("tag_name", out JsonElement tagElement)
                    && tagElement.ValueKind == JsonValueKind.String)
                {
                    tag = tagElement.GetString()?.Trim();
                }

                if (document.RootElement.TryGetProperty("html_url", out JsonElement urlElement)
                    && urlElement.ValueKind == JsonValueKind.String)
                {
                    htmlUrl = urlElement.GetString()?.Trim();
                }
            }

            if (string.IsNullOrEmpty(tag))
            {
                return new UpdateResult(UpdateStatus.Error, null, null, "The release response had no version tag.");
            }

            if (CompareVersions(tag!, CurrentVersion) > 0)
            {
                return new UpdateResult(UpdateStatus.Available, tag, htmlUrl, null);
            }

            return new UpdateResult(UpdateStatus.UpToDate, tag, htmlUrl, null);
        }
        catch
        {
            return new UpdateResult(
                UpdateStatus.Error,
                null,
                null,
                "Could not reach GitHub. Check your connection and try again.");
        }
    }

    public static string StatusLabel(UpdateResult result)
    {
        switch (result.Status)
        {
            case UpdateStatus.Checking:
                return "Checking GitHub releases...";
            case UpdateStatus.Available:
                return "Update available: " + result.Latest;
            case UpdateStatus.UpToDate:
                return result.Latest == null ? "Up to date." : "Up to date (" + result.Latest + ").";
            case UpdateStatus.NoRelease:
                return "No published release yet.";
            case UpdateStatus.Error:
                return string.IsNullOrEmpty(result.Message) ? "Could not check for updates." : result.Message!;
            default:
                return "Not checked yet.";
        }
    }

    /// <summary>
    /// Only HTTPS URLs inside the NetMode GitHub area may ever be opened,
    /// plus the bare repository home and releases page.
    /// </summary>
    public static bool IsAllowedUrl(string? raw)
    {
        if (string.IsNullOrWhiteSpace(raw))
        {
            return false;
        }

        string url = raw.Trim();
        if (url == RepoUrl || url == ReleasesUrl)
        {
            return true;
        }

        if (!url.StartsWith(AllowedReleasePrefix, StringComparison.Ordinal))
        {
            return false;
        }

        if (!Uri.TryCreate(url, UriKind.Absolute, out Uri? uri))
        {
            return false;
        }

        if (!string.Equals(uri.Scheme, Uri.UriSchemeHttps, StringComparison.OrdinalIgnoreCase))
        {
            return false;
        }

        if (!string.Equals(uri.Host, "github.com", StringComparison.OrdinalIgnoreCase))
        {
            return false;
        }

        if (!string.IsNullOrEmpty(uri.UserInfo))
        {
            return false;
        }

        string path = uri.AbsolutePath;
        if (!path.StartsWith("/ohseobin/delistnet/", StringComparison.Ordinal))
        {
            return false;
        }

        if (path.Contains("..", StringComparison.Ordinal))
        {
            return false;
        }

        return true;
    }

    public static bool OpenInBrowser(string url)
    {
        if (!IsAllowedUrl(url))
        {
            return false;
        }

        try
        {
            Process.Start(new ProcessStartInfo(url) { UseShellExecute = true });
            return true;
        }
        catch
        {
            return false;
        }
    }

    // ---------------------------------------------------------------------
    // Semantic version parsing and comparison (same rules as core/update.go)
    // ---------------------------------------------------------------------

    private readonly record struct SemVer(int Major, int Minor, int Patch, string[] Pre);

    private static bool TryParseSemVer(string? raw, out SemVer version)
    {
        version = default;
        if (raw == null)
        {
            return false;
        }

        string s = raw.Trim();
        if (s.Length > 0 && (s[0] == 'v' || s[0] == 'V'))
        {
            s = s[1..];
        }

        if (s.Length == 0)
        {
            return false;
        }

        int plus = s.IndexOf('+');
        if (plus >= 0)
        {
            s = s[..plus];
            if (s.Length == 0)
            {
                return false;
            }
        }

        string[] pre = Array.Empty<string>();
        int dash = s.IndexOf('-');
        if (dash >= 0)
        {
            string prePart = s[(dash + 1)..];
            s = s[..dash];
            if (prePart.Length == 0)
            {
                return false;
            }

            pre = prePart.Split('.');
            foreach (string id in pre)
            {
                if (id.Length == 0)
                {
                    return false;
                }
            }
        }

        string[] parts = s.Split('.');
        if (parts.Length < 1 || parts.Length > 3)
        {
            return false;
        }

        var numbers = new int[3];
        for (int i = 0; i < parts.Length; i++)
        {
            string part = parts[i];
            if (part.Length == 0)
            {
                return false;
            }

            foreach (char ch in part)
            {
                if (ch < '0' || ch > '9')
                {
                    return false;
                }
            }

            if (!int.TryParse(part, out numbers[i]))
            {
                return false;
            }
        }

        version = new SemVer(numbers[0], numbers[1], numbers[2], pre);
        return true;
    }

    private static int CompareVersions(string a, string b)
    {
        if (!TryParseSemVer(a, out SemVer pa) || !TryParseSemVer(b, out SemVer pb))
        {
            return 0;
        }

        int c = pa.Major.CompareTo(pb.Major);
        if (c != 0)
        {
            return Math.Sign(c);
        }

        c = pa.Minor.CompareTo(pb.Minor);
        if (c != 0)
        {
            return Math.Sign(c);
        }

        c = pa.Patch.CompareTo(pb.Patch);
        if (c != 0)
        {
            return Math.Sign(c);
        }

        bool aHasPre = pa.Pre.Length > 0;
        bool bHasPre = pb.Pre.Length > 0;
        if (!aHasPre && !bHasPre)
        {
            return 0;
        }

        if (!aHasPre)
        {
            return 1;
        }

        if (!bHasPre)
        {
            return -1;
        }

        int count = Math.Min(pa.Pre.Length, pb.Pre.Length);
        for (int i = 0; i < count; i++)
        {
            c = ComparePreIdentifier(pa.Pre[i], pb.Pre[i]);
            if (c != 0)
            {
                return c;
            }
        }

        return pa.Pre.Length.CompareTo(pb.Pre.Length);
    }

    private static int ComparePreIdentifier(string a, string b)
    {
        bool aNumeric = IsNumeric(a);
        bool bNumeric = IsNumeric(b);
        if (aNumeric && bNumeric)
        {
            if (long.TryParse(a, out long x) && long.TryParse(b, out long y))
            {
                return x.CompareTo(y);
            }

            return string.CompareOrdinal(a, b);
        }

        if (aNumeric)
        {
            return -1;
        }

        if (bNumeric)
        {
            return 1;
        }

        return Math.Sign(string.CompareOrdinal(a, b));
    }

    private static bool IsNumeric(string s)
    {
        if (s.Length == 0)
        {
            return false;
        }

        foreach (char ch in s)
        {
            if (ch < '0' || ch > '9')
            {
                return false;
            }
        }

        return true;
    }
}
