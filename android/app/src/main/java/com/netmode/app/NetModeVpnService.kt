package com.netmode.app

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.ProxyInfo
import android.net.VpnService
import android.os.Build
import android.os.ParcelFileDescriptor
import android.os.SystemClock
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import com.netmode.core.mobile.Mobile
import com.netmode.core.mobile.Protector
import java.io.FileInputStream
import java.net.Inet4Address
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/**
 * Whole-device entry point for NetMode on Android.
 *
 * How the traffic is routed (honest scope):
 *  - The VPN interface exists to advertise NetMode's local HTTP proxy to
 *    Android through [Builder.setHttpProxy] (Android 10 / API 29+).
 *  - Only an unused documentation-range /32 is routed into the TUN device.
 *    No packets are read from or forwarded out of the TUN, so every other
 *    connection keeps using the underlying network directly.
 *  - Apps that follow the system HTTP proxy (browsers, WebView, OkHttp,
 *    HttpURLConnection and most SDKs) send their HTTP/HTTPS traffic to
 *    127.0.0.1:<port>, where the Go core (bundled with gomobile) applies the
 *    selected mode: DoH resolution, TLS ClientHello (SNI) splitting or the
 *    ECH advertisement check.
 *  - The engine's own sockets are protected with [protect] so they always
 *    bypass the VPN interface.
 */
class NetModeVpnService : VpnService() {

    private var tun: ParcelFileDescriptor? = null
    private var drainThread: Thread? = null
    private val engineWorker = Executors.newSingleThreadExecutor()

    override fun onCreate() {
        super.onCreate()
        createNotificationChannel()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_START -> startTunnel()
            ACTION_STOP -> stopTunnel(message = null)
            else -> stopSelf()
        }
        return START_NOT_STICKY
    }

    private fun startTunnel() {
        val config = NetModeConfig(this)
        val mode = config.mode
        val port = config.proxyPort
        val dohUrl = config.dohUrl
        val splitSize = config.splitSize

        // startForeground() must be called promptly after startForegroundService().
        if (!promoteToForeground(buildNotification(mode, port, connected = false, startWallMs = 0L))) {
            NetModeState.update(
                NetModeState.Snapshot(
                    phase = NetModeState.Phase.ERROR,
                    mode = mode,
                    port = port,
                    message = "Android rejected the foreground service."
                )
            )
            stopSelf()
            return
        }

        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            fail(getString(R.string.error_needs_android10), mode, port)
            return
        }

        NetModeState.update(NetModeState.Snapshot(NetModeState.Phase.CONNECTING, mode, port))

        // Changing settings or the mode while connected restarts in place.
        if (tun != null || Mobile.isRunning()) {
            stopEngineBlocking()
            closeTunnel()
        }

        val builder = Builder()
            .setSession("NetMode")
            .addAddress(VPN_ADDRESS, 32)
            .addRoute(VPN_ROUTE, 32)
            .setMtu(1500)
            .setMetered(false)
            .setBlocking(true)
            .setHttpProxy(ProxyInfo.buildDirectProxy("127.0.0.1", port))
        try {
            builder.setConfigureIntent(
                PendingIntent.getActivity(
                    this,
                    3,
                    Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
                    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                )
            )
        } catch (t: Throwable) {
            Log.w(TAG, "Could not set the VPN configure intent", t)
        }
        // Keep DNS working for any socket bound to the VPN network: advertise
        // the underlying network's resolvers. No DNS traffic enters the TUN.
        for (server in underlyingDnsServers()) {
            try {
                builder.addDnsServer(server)
            } catch (t: Throwable) {
                Log.w(TAG, "Could not add DNS server $server", t)
            }
        }
        try {
            builder.addDisallowedApplication(packageName)
        } catch (e: Exception) {
            Log.w(TAG, "Could not exclude NetMode from its own VPN", e)
        }

        val fd = try {
            builder.establish()
        } catch (t: Throwable) {
            Log.e(TAG, "VPN establish failed", t)
            null
        }
        if (fd == null) {
            fail(getString(R.string.error_vpn_permission), mode, port)
            return
        }
        tun = fd
        startDrain(fd)

        val protector = Protector { descriptor -> protect(descriptor.toInt()) }
        try {
            Mobile.start(
                mode,
                "127.0.0.1:$port",
                dohUrl,
                splitSize.toLong(),
                NetModeConfig.SPLIT_DELAY_MS.toLong(),
                protector
            )
        } catch (t: Throwable) {
            Log.e(TAG, "NetMode engine failed to start", t)
            closeTunnel()
            fail(t.message ?: "The NetMode engine could not start.", mode, port)
            return
        }

        val startWallMs = System.currentTimeMillis()
        NetModeState.update(
            NetModeState.Snapshot(
                phase = NetModeState.Phase.CONNECTED,
                mode = mode,
                port = port,
                connectedAtElapsed = SystemClock.elapsedRealtime()
            )
        )
        notify(buildNotification(mode, port, connected = true, startWallMs = startWallMs))
    }

    private fun fail(message: String, mode: String, port: Int) {
        stopEngineBlocking()
        closeTunnel()
        NetModeState.update(
            NetModeState.Snapshot(
                phase = NetModeState.Phase.ERROR,
                mode = mode,
                port = port,
                message = message
            )
        )
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    private fun stopTunnel(message: String?) {
        stopEngineBlocking()
        closeTunnel()
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
        val config = NetModeConfig(this)
        NetModeState.update(
            NetModeState.Snapshot(
                phase = if (message != null) NetModeState.Phase.ERROR else NetModeState.Phase.DISCONNECTED,
                mode = config.mode,
                port = config.proxyPort,
                message = message
            )
        )
        stopSelf()
    }

    /** Stops the Go engine on a worker thread and waits briefly for it. */
    private fun stopEngineBlocking() {
        val latch = CountDownLatch(1)
        try {
            engineWorker.execute {
                try {
                    Mobile.stop()
                } catch (t: Throwable) {
                    Log.w(TAG, "Engine stop failed", t)
                } finally {
                    latch.countDown()
                }
            }
            latch.await(STOP_TIMEOUT_SECONDS, TimeUnit.SECONDS)
        } catch (t: Throwable) {
            Log.w(TAG, "Engine stop wait failed", t)
        }
    }

    private fun closeTunnel() {
        drainThread?.interrupt()
        drainThread = null
        try {
            tun?.close()
        } catch (_: Throwable) {
        }
        tun = null
    }

    /** Reads and discards anything that reaches the TUN so its queue never fills. */
    private fun startDrain(pfd: ParcelFileDescriptor) {
        drainThread?.interrupt()
        drainThread = Thread({
            val buffer = ByteArray(32 * 1024)
            try {
                FileInputStream(pfd.fileDescriptor).use { input ->
                    while (!Thread.currentThread().isInterrupted) {
                        if (input.read(buffer) < 0) break
                    }
                }
            } catch (_: Throwable) {
                // The TUN was closed on disconnect; the reader simply ends.
            }
        }, "netmode-tun-drain").apply {
            isDaemon = true
            start()
        }
    }

    /** DNS servers of the active underlying network (this app is outside the VPN). */
    private fun underlyingDnsServers(): List<String> {
        return try {
            val cm = getSystemService(ConnectivityManager::class.java)
            cm?.activeNetwork?.let { cm.getLinkProperties(it) }?.dnsServers.orEmpty()
                .filterIsInstance<Inet4Address>()
                .mapNotNull { it.hostAddress }
        } catch (t: Throwable) {
            Log.w(TAG, "Could not read underlying DNS servers", t)
            emptyList()
        }
    }

    /** Another VPN took over, or the user disconnected NetMode in system settings. */
    override fun onRevoke() {
        stopTunnel(message = null)
        super.onRevoke()
    }

    /** Swiping the app away from Recents stops the VPN and the engine cleanly. */
    override fun onTaskRemoved(rootIntent: Intent?) {
        stopTunnel(message = null)
        super.onTaskRemoved(rootIntent)
    }

    override fun onDestroy() {
        stopEngineBlocking()
        closeTunnel()
        engineWorker.shutdownNow()
        super.onDestroy()
    }

    private fun promoteToForeground(notification: Notification): Boolean {
        return try {
            val type = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
                ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE
            } else {
                0
            }
            ServiceCompat.startForeground(this, NOTIFICATION_ID, notification, type)
            true
        } catch (t: Throwable) {
            Log.e(TAG, "startForeground failed", t)
            false
        }
    }

    private fun createNotificationChannel() {
        val manager = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        val channel = NotificationChannel(
            CHANNEL_ID,
            getString(R.string.notif_channel_name),
            NotificationManager.IMPORTANCE_LOW
        )
        channel.description = getString(R.string.notif_channel_desc)
        channel.setShowBadge(false)
        channel.lockscreenVisibility = Notification.VISIBILITY_PUBLIC
        manager.createNotificationChannel(channel)
    }

    private fun buildNotification(
        mode: String,
        port: Int,
        connected: Boolean,
        startWallMs: Long
    ): Notification {
        val openIntent = Intent(this, MainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val contentIntent = PendingIntent.getActivity(
            this,
            1,
            openIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        val stopIntent = PendingIntent.getService(
            this,
            2,
            Intent(this, NetModeVpnService::class.java).setAction(ACTION_STOP),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )

        val builder = NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_stat_netmode)
            .setColor(0xFF102A7C.toInt())
            .setContentTitle(
                getString(if (connected) R.string.notif_title_connected else R.string.notif_title_connecting)
            )
            .setContentText(getString(R.string.notif_text_fmt, NetModeConfig.modeLabel(mode), port))
            .setContentIntent(contentIntent)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setCategory(NotificationCompat.CATEGORY_SERVICE)
            .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
            .setVisibility(NotificationCompat.VISIBILITY_PUBLIC)

        if (connected) {
            // Counts up from the moment the connection became live.
            builder.setUsesChronometer(true).setWhen(startWallMs)
            builder.addAction(0, getString(R.string.notif_action_disconnect), stopIntent)
        }
        return builder.build()
    }

    private fun notify(notification: Notification) {
        val manager = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        manager.notify(NOTIFICATION_ID, notification)
    }

    companion object {
        private const val TAG = "NetModeVpn"
        const val ACTION_START = "com.netmode.app.action.START"
        const val ACTION_STOP = "com.netmode.app.action.STOP"
        private const val CHANNEL_ID = "netmode_connection"
        private const val NOTIFICATION_ID = 1001
        private const val STOP_TIMEOUT_SECONDS = 4L

        // The VPN only advertises the local HTTP proxy. Traffic to this unused
        // documentation-range /32 (RFC 5737 TEST-NET-2) enters the TUN buffer
        // and is dropped, so no real traffic is ever captured or forwarded.
        private const val VPN_ADDRESS = "198.51.100.2"
        private const val VPN_ROUTE = "198.51.100.0"
    }
}
