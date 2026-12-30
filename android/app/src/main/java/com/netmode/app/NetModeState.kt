package com.netmode.app

import android.os.Handler
import android.os.Looper
import java.util.concurrent.CopyOnWriteArrayList

/**
 * Process-wide connection state shared between the VPN service and the UI.
 * All updates are delivered on the main thread.
 */
object NetModeState {

    enum class Phase { DISCONNECTED, CONNECTING, CONNECTED, ERROR }

    data class Snapshot(
        val phase: Phase = Phase.DISCONNECTED,
        val mode: String = NetModeConfig.MODE_DOH,
        val port: Int = NetModeConfig.DEFAULT_PORT,
        val connectedAtElapsed: Long = 0L,
        val message: String? = null
    )

    interface Listener {
        fun onStateChanged(snapshot: Snapshot)
    }

    private val main = Handler(Looper.getMainLooper())
    private val listeners = CopyOnWriteArrayList<Listener>()

    @Volatile
    var snapshot: Snapshot = Snapshot()
        private set

    fun addListener(listener: Listener) {
        listeners.addIfAbsent(listener)
        listener.onStateChanged(snapshot)
    }

    fun removeListener(listener: Listener) {
        listeners.remove(listener)
    }

    fun update(value: Snapshot) {
        if (Looper.myLooper() == Looper.getMainLooper()) {
            apply(value)
        } else {
            main.post { apply(value) }
        }
    }

    private fun apply(value: Snapshot) {
        snapshot = value
        for (listener in listeners) {
            listener.onStateChanged(value)
        }
    }
}
