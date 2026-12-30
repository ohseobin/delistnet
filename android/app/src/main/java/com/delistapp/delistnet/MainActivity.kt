package com.delistapp.delistnet

import android.app.Activity
import android.content.Intent
import android.graphics.drawable.GradientDrawable
import android.net.VpnService
import android.os.Bundle
import android.view.Gravity
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView

class MainActivity : Activity() {
    private lateinit var button: Button

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        val box = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER
            setPadding(64, 64, 64, 64)
            background = GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM,
                intArrayOf(0xFFFFE9DC.toInt(), 0xFFF1EBFF.toInt(), 0xFFFFF8F2.toInt()))
        }
        fun text(value: String, size: Float) = box.addView(TextView(this).apply {
            text = value
            textSize = size
            setTextColor(0xFF2B2140.toInt())
            gravity = Gravity.CENTER
            setPadding(0, 24, 0, 24)
        })
        text("DelistNet", 32f)
        button = Button(this).apply {
            textSize = 24f
            isAllCaps = false
            stateListAnimator = null
            setOnClickListener { toggle() }
        }
        box.addView(button, LinearLayout.LayoutParams(dp(180), dp(180)))
        text(getString(R.string.note), 14f)
        text("hello@delistapp.com\nCopyright © 2026 delistapp", 13f)
        setContentView(box)
    }

    override fun onResume() {
        super.onResume()
        draw(ProxyVpn.running)
    }

    private fun dp(v: Int) = (v * resources.displayMetrics.density).toInt()

    private fun draw(on: Boolean) {
        button.setText(if (on) R.string.disconnect else R.string.connect)
        button.setTextColor(if (on) 0xFFFFFFFF.toInt() else 0xFF6B4EFF.toInt())
        button.background = GradientDrawable().apply {
            shape = GradientDrawable.OVAL
            setColor(if (on) 0xFF6B4EFF.toInt() else 0xFFFFFFFF.toInt())
            setStroke(dp(10), 0xFFE6DEFC.toInt())
        }
    }

    private fun toggle() {
        if (ProxyVpn.running) {
            startService(Intent(this, ProxyVpn::class.java).setAction(ProxyVpn.STOP))
            draw(false)
            return
        }
        val ask = VpnService.prepare(this)
        if (ask != null) startActivityForResult(ask, 1) else start()
    }

    override fun onActivityResult(request: Int, result: Int, data: Intent?) {
        if (request == 1 && result == RESULT_OK) start()
    }

    private fun start() {
        startService(Intent(this, ProxyVpn::class.java))
        button.postDelayed({ draw(ProxyVpn.running) }, 700)
    }
}
