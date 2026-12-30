package com.delistapp.delistnet

import android.content.Intent
import android.net.ProxyInfo
import android.net.VpnService
import android.os.ParcelFileDescriptor
import mobile.Mobile

/** Publishes the local proxy to Android. No packets are routed through it. */
class ProxyVpn : VpnService() {
    private var tun: ParcelFileDescriptor? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == STOP) {
            shutdown()
            stopSelf()
        } else if (tun == null) {
            try {
                val port = Mobile.start().toInt()
                tun = Builder()
                    .setSession("DelistNet")
                    .addAddress("10.111.0.1", 32)
                    .addRoute("198.51.100.1", 32)
                    .addDisallowedApplication(packageName)
                    .setHttpProxy(ProxyInfo.buildDirectProxy("127.0.0.1", port))
                    .establish()
                running = tun != null
            } catch (e: Exception) {
                shutdown()
                stopSelf()
            }
        }
        return START_NOT_STICKY
    }

    private fun shutdown() {
        tun?.close()
        tun = null
        Mobile.stop()
        running = false
    }

    override fun onRevoke() {
        shutdown()
        stopSelf()
    }

    override fun onDestroy() = shutdown()

    companion object {
        const val STOP = "stop"
        @Volatile var running = false
    }
}
