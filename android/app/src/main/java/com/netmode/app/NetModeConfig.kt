package com.netmode.app

import android.content.Context
import android.content.SharedPreferences
import java.net.URI

/**
 * Persistent app settings, stored on this device only (SharedPreferences).
 * Nothing here is logged or sent anywhere.
 *
 * Defaults mirror the Go core (core/config.go) and the desktop app.
 */
class NetModeConfig(context: Context) {

    private val prefs: SharedPreferences =
        context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

    var mode: String
        get() = normalizeMode(prefs.getString(KEY_MODE, MODE_DOH))
        set(value) = prefs.edit().putString(KEY_MODE, normalizeMode(value)).apply()

    var dohUrl: String
        get() = prefs.getString(KEY_DOH_URL, DEFAULT_DOH_URL)?.takeIf { it.isNotBlank() } ?: DEFAULT_DOH_URL
        set(value) = prefs.edit().putString(KEY_DOH_URL, value.trim()).apply()

    var splitSize: Int
        get() = prefs.getInt(KEY_SPLIT_SIZE, DEFAULT_SPLIT_SIZE).coerceIn(MIN_SPLIT_SIZE, MAX_SPLIT_SIZE)
        set(value) = prefs.edit().putInt(KEY_SPLIT_SIZE, value.coerceIn(MIN_SPLIT_SIZE, MAX_SPLIT_SIZE)).apply()

    var proxyPort: Int
        get() = prefs.getInt(KEY_PROXY_PORT, DEFAULT_PORT).let { if (it in MIN_PORT..MAX_PORT) it else DEFAULT_PORT }
        set(value) = prefs.edit().putInt(KEY_PROXY_PORT, value.coerceIn(MIN_PORT, MAX_PORT)).apply()

    var welcomeCompleted: Boolean
        get() = prefs.getBoolean(KEY_WELCOME_COMPLETED, false)
        set(value) = prefs.edit().putBoolean(KEY_WELCOME_COMPLETED, value).apply()

    companion object {
        const val MODE_DOH = "doh"
        const val MODE_SPLIT = "split"
        const val MODE_ECH = "ech"

        const val MIN_SPLIT_SIZE = 2
        const val MAX_SPLIT_SIZE = 64
        const val DEFAULT_SPLIT_SIZE = 2
        const val SPLIT_DELAY_MS = 10

        const val MIN_PORT = 1024
        const val MAX_PORT = 65535
        const val DEFAULT_PORT = 8080

        const val DEFAULT_DOH_URL = "https://cloudflare-dns.com/dns-query"

        private const val PREFS_NAME = "netmode_settings"
        private const val KEY_MODE = "mode"
        private const val KEY_DOH_URL = "doh_url"
        private const val KEY_SPLIT_SIZE = "split_size"
        private const val KEY_PROXY_PORT = "proxy_port"
        private const val KEY_WELCOME_COMPLETED = "welcome_completed"

        fun normalizeMode(raw: String?): String = when (raw?.lowercase()) {
            MODE_SPLIT -> MODE_SPLIT
            MODE_ECH -> MODE_ECH
            else -> MODE_DOH
        }

        fun modeLabel(mode: String): String = when (normalizeMode(mode)) {
            MODE_SPLIT -> "SNI Split"
            MODE_ECH -> "ECH"
            else -> "DoH"
        }

        /** A DoH URL must be http(s) with a host, like core.Config.Validate. */
        fun isValidDoHUrl(raw: String): Boolean {
            return try {
                val uri = URI(raw)
                val scheme = uri.scheme?.lowercase()
                (scheme == "http" || scheme == "https") && !uri.host.isNullOrBlank()
            } catch (_: Exception) {
                false
            }
        }
    }
}
