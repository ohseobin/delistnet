package com.netmode.app

import android.content.Context
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.RadialGradient
import android.graphics.Shader
import android.graphics.Typeface
import android.util.AttributeSet
import android.view.View
import kotlin.math.min
import kotlin.math.sin

/**
 * The circular frosted Connect / Connected button with the NetMode mark,
 * a mint ring and slow pulse rings while connected.
 */
class ConnectButtonView @JvmOverloads constructor(
    context: Context,
    attrs: AttributeSet? = null
) : View(context, attrs) {

    enum class Phase { DISCONNECTED, CONNECTING, CONNECTED }

    private val density = resources.displayMetrics.density
    private val logo = BitmapFactory.decodeResource(resources, R.drawable.logo_mark)

    private val fillPaint = Paint(Paint.ANTI_ALIAS_FLAG)
    private val tintPaint = Paint(Paint.ANTI_ALIAS_FLAG)
    private val ringPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply { style = Paint.Style.STROKE }
    private val glowPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply { style = Paint.Style.STROKE }
    private val logoPaint = Paint(Paint.ANTI_ALIAS_FLAG or Paint.FILTER_BITMAP_FLAG)
    private val labelPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        textAlign = Paint.Align.CENTER
        typeface = Typeface.create("sans-serif", Typeface.BOLD)
    }

    private var phase = Phase.DISCONNECTED
    private var clock = 0f
    private var lastFrameNanos = 0L
    private var builtRadius = -1f
    private var tintShader: RadialGradient? = null
    private val logoRect = android.graphics.RectF()

    private val ticker = object : Runnable {
        override fun run() {
            val now = System.nanoTime()
            val dt = if (lastFrameNanos == 0L) 0f else ((now - lastFrameNanos) / 1_000_000_000f).coerceIn(0f, 0.05f)
            lastFrameNanos = now
            clock += dt
            invalidate()
            if (isAttachedToWindow) postOnAnimation(this)
        }
    }

    init {
        isClickable = true
        isFocusable = true
    }

    fun setPhase(newPhase: Phase) {
        if (newPhase == phase) return
        phase = newPhase
        invalidate()
    }

    override fun onAttachedToWindow() {
        super.onAttachedToWindow()
        lastFrameNanos = 0L
        postOnAnimation(ticker)
    }

    override fun onDetachedFromWindow() {
        removeCallbacks(ticker)
        super.onDetachedFromWindow()
    }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        super.onSizeChanged(w, h, oldw, oldh)
        builtRadius = -1f
        tintShader = null
    }

    override fun onDraw(canvas: Canvas) {
        super.onDraw(canvas)
        val w = width.toFloat()
        val h = height.toFloat()
        if (w <= 0f || h <= 0f) return

        val cx = w / 2f
        val cy = h / 2f
        val outer = min(w, h) / 2f
        val r = outer * 0.79f

        canvas.save()
        if (isPressed) canvas.scale(0.97f, 0.97f, cx, cy)

        // 1) Pulse rings (connected only): two rings expanding outward.
        if (phase == Phase.CONNECTED) {
            ringPaint.style = Paint.Style.STROKE
            for (i in 0..1) {
                val t = ((clock / PULSE_SECONDS) + i * 0.5f) % 1f
                val ringR = r * (1.0f + 0.30f * t)
                ringPaint.strokeWidth = 2.0f * density
                ringPaint.color = 0xFF3DF56D.toInt()
                ringPaint.alpha = ((0.40f * (1f - t)) * 255f).toInt().coerceIn(0, 255)
                canvas.drawCircle(cx, cy, ringR, ringPaint)
            }
        }

        // 2) Soft outer glow around the circle.
        glowPaint.strokeWidth = 18f * density
        glowPaint.color = if (phase == Phase.CONNECTED) 0xFF3DF56D.toInt() else 0xFFFFFFFF.toInt()
        glowPaint.alpha = when (phase) {
            Phase.CONNECTED -> 52
            Phase.CONNECTING -> {
                val pulse = 0.5f + 0.5f * sin(clock * 2f * Math.PI.toFloat() / 1.2f)
                (40f + 60f * pulse).toInt()
            }
            Phase.DISCONNECTED -> 70
        }
        canvas.drawCircle(cx, cy, r + 2f * density, glowPaint)

        // 3) Frosted circle fill.
        if (builtRadius != r) {
            fillPaint.shader = RadialGradient(
                cx, cy - r * 0.25f, r * 1.45f,
                intArrayOf(0x8CFFFFFF.toInt(), 0x2EFFFFFF),
                floatArrayOf(0f, 1f),
                Shader.TileMode.CLAMP
            )
            builtRadius = r
        }
        canvas.drawCircle(cx, cy, r, fillPaint)

        if (phase == Phase.CONNECTED) {
            val cachedTint = tintShader
            val shader = cachedTint ?: RadialGradient(
                cx, cy, r,
                intArrayOf(0x553DF56D, 0x223DF56D),
                floatArrayOf(0f, 1f),
                Shader.TileMode.CLAMP
            ).also { tintShader = it }
            tintPaint.shader = shader
            canvas.drawCircle(cx, cy, r, tintPaint)
        }

        // 4) Ring border.
        ringPaint.style = Paint.Style.STROKE
        when (phase) {
            Phase.CONNECTED -> {
                ringPaint.strokeWidth = 2.6f * density
                ringPaint.color = 0xFF3DF56D.toInt()
                ringPaint.alpha = 255
            }
            Phase.CONNECTING -> {
                ringPaint.strokeWidth = 2.0f * density
                ringPaint.color = 0xFFFFFFFF.toInt()
                ringPaint.alpha = 235
            }
            Phase.DISCONNECTED -> {
                ringPaint.strokeWidth = 1.3f * density
                ringPaint.color = 0x66102A7C.toInt()
                ringPaint.alpha = 255
            }
        }
        canvas.drawCircle(cx, cy, r, ringPaint)

        // 5) Logo mark.
        val logoHeight = r * 0.80f
        val logoWidth = logoHeight * logo.width / logo.height
        val logoCenterY = cy - r * 0.17f
        logoRect.set(
            cx - logoWidth / 2f,
            logoCenterY - logoHeight / 2f,
            cx + logoWidth / 2f,
            logoCenterY + logoHeight / 2f
        )
        canvas.drawBitmap(logo, null, logoRect, logoPaint)

        // 6) Label.
        val label = when (phase) {
            Phase.DISCONNECTED -> context.getString(R.string.btn_connect)
            Phase.CONNECTING -> context.getString(R.string.btn_connecting)
            Phase.CONNECTED -> context.getString(R.string.btn_connected)
        }
        labelPaint.textSize = r * if (phase == Phase.CONNECTING) 0.165f else 0.205f
        labelPaint.color = if (phase == Phase.CONNECTED) 0xFF0A3A26.toInt() else 0xFF0D1E52.toInt()
        canvas.drawText(label, cx, cy + r * 0.60f, labelPaint)

        canvas.restore()
    }

    private companion object {
        const val PULSE_SECONDS = 2.4f
    }
}
