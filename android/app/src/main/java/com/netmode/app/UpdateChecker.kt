package com.netmode.app

import android.os.Handler
import android.os.Looper
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URI
import java.net.URL

/**
 * Checks GitHub for the latest NetMode release using the same endpoint as the
 * desktop app: https://api.github.com/repos/ohseobin/delistnet/releases/latest
 *
 * This is the only network request the app itself makes; it runs only when
 * the user presses "Check for updates".
 */
object UpdateChecker {

    const val REPO_URL = "https://github.com/ohseobin/delistnet"
    const val RELEASES_URL = "https://github.com/ohseobin/delistnet/releases"

    private const val API_URL = "https://api.github.com/repos/ohseobin/delistnet/releases/latest"
    private const val ALLOWED_PREFIX = "https://github.com/ohseobin/delistnet/"

    data class Result(
        val ok: Boolean,
        val latestVersion: String? = null,
        val releaseUrl: String? = null,
        val updateAvailable: Boolean = false,
        val error: String? = null
    )

    fun check(currentVersion: String, onResult: (Result) -> Unit) {
        val main = Handler(Looper.getMainLooper())
        Thread {
            val result = try {
                fetch(currentVersion)
            } catch (t: Throwable) {
                Result(ok = false, error = t.message ?: "request failed")
            }
            main.post { onResult(result) }
        }.apply {
            isDaemon = true
            name = "NetModeUpdateCheck"
        }.start()
    }

    private fun fetch(currentVersion: String): Result {
        val conn = (URL(API_URL).openConnection() as HttpURLConnection).apply {
            connectTimeout = 8000
            readTimeout = 8000
            requestMethod = "GET"
            setRequestProperty("Accept", "application/vnd.github+json")
            setRequestProperty("User-Agent", "NetMode/$currentVersion")
            setRequestProperty("X-GitHub-Api-Version", "2022-11-28")
        }
        try {
            val code = conn.responseCode
            if (code != 200) return Result(ok = false, error = "GitHub API returned HTTP $code")
            val body = conn.inputStream.bufferedReader().use { it.readText() }
            val json = JSONObject(body)
            val tag = json.optString("tag_name").trim()
            val url = json.optString("html_url").trim()
            if (tag.isEmpty()) return Result(ok = false, error = "release has no tag_name")
            val newer = compareVersions(tag, currentVersion) > 0
            return Result(
                ok = true,
                latestVersion = tag,
                releaseUrl = if (isAllowedReleaseUrl(url)) url else null,
                updateAvailable = newer
            )
        } finally {
            conn.disconnect()
        }
    }

    /** Only HTTPS URLs under the NetMode repository may ever be opened. */
    fun isAllowedReleaseUrl(raw: String?): Boolean {
        if (raw == null || !raw.startsWith(ALLOWED_PREFIX)) return false
        return try {
            val uri = URI(raw)
            uri.scheme == "https" &&
                uri.host.equals("github.com", ignoreCase = true) &&
                uri.userInfo == null &&
                !(uri.path ?: "").contains("..")
        } catch (_: Exception) {
            false
        }
    }

    // ---- Semantic version comparison (mirrors core/update.go) ----

    data class SemVer(val major: Int, val minor: Int, val patch: Int, val pre: List<String>)

    fun parseSemVer(raw: String): SemVer? {
        var s = raw.trim()
        if (s.startsWith("v") || s.startsWith("V")) s = s.substring(1)
        if (s.isEmpty()) return null
        val plus = s.indexOf('+')
        if (plus >= 0) {
            s = s.substring(0, plus)
            if (s.isEmpty()) return null
        }
        var pre = emptyList<String>()
        val dash = s.indexOf('-')
        if (dash >= 0) {
            val prePart = s.substring(dash + 1)
            s = s.substring(0, dash)
            if (prePart.isEmpty()) return null
            pre = prePart.split('.')
            if (pre.any { it.isEmpty() }) return null
        }
        val parts = s.split('.')
        if (parts.isEmpty() || parts.size > 3) return null
        val nums = IntArray(3)
        for ((i, part) in parts.withIndex()) {
            if (part.isEmpty() || !part.all { it in '0'..'9' }) return null
            nums[i] = part.toIntOrNull() ?: return null
        }
        return SemVer(nums[0], nums[1], nums[2], pre)
    }

    /** Returns -1, 0 or 1; unparseable versions compare as equal (0). */
    fun compareVersions(a: String, b: String): Int {
        val pa = parseSemVer(a) ?: return 0
        val pb = parseSemVer(b) ?: return 0
        return compareSemVer(pa, pb)
    }

    fun compareSemVer(a: SemVer, b: SemVer): Int {
        if (a.major != b.major) return a.major.compareTo(b.major)
        if (a.minor != b.minor) return a.minor.compareTo(b.minor)
        if (a.patch != b.patch) return a.patch.compareTo(b.patch)
        if (a.pre.isEmpty() && b.pre.isEmpty()) return 0
        if (a.pre.isEmpty()) return 1
        if (b.pre.isEmpty()) return -1
        var i = 0
        while (i < a.pre.size && i < b.pre.size) {
            val c = comparePreId(a.pre[i], b.pre[i])
            if (c != 0) return c
            i++
        }
        return a.pre.size.compareTo(b.pre.size)
    }

    private fun comparePreId(a: String, b: String): Int {
        val aNum = a.isNotEmpty() && a.all { it in '0'..'9' }
        val bNum = b.isNotEmpty() && b.all { it in '0'..'9' }
        if (aNum && bNum) return (a.toIntOrNull() ?: 0).compareTo(b.toIntOrNull() ?: 0)
        if (aNum) return -1
        if (bNum) return 1
        return a.compareTo(b)
    }
}
