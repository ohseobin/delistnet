package com.netmode.app

import android.annotation.SuppressLint
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.DashPathEffect
import android.graphics.LinearGradient
import android.graphics.Paint
import android.graphics.Path
import android.graphics.RectF
import android.graphics.Shader
import android.util.AttributeSet
import android.view.View
import android.view.animation.PathInterpolator
import kotlin.math.abs
import kotlin.math.min
import kotlin.math.sin

/**
 * The NetMode signature line: a rounded arch above the logo mark while
 * disconnected that morphs (in 0.62 s) into a straight mint dashed stream
 * flowing left to right while connecting or connected.
 *
 * The geometry is the same 560 x 262 design space used by the desktop app
 * (windows-wpf/MainWindow.xaml.cs).
 */
class SignatureLineView @JvmOverloads constructor(
    context: Context,
    attrs: AttributeSet? = null
) : View(context, attrs) {

    enum class Phase { DISCONNECTED, CONNECTING, CONNECTED }

    private companion object {
        const val DESIGN_W = 560f
        const val DESIGN_H = 262f
        const val BASELINE_Y = 238f
        const val CENTER_X = 280f
        const val ARCH_R = 84f
        const val ARCH_H = 152f
        const val SHOULDER = 46f
        const val CIRCLE_K = 0.5523f
        const val STROKE = 5.4f
        const val DASH_ON = 15f
        const val DASH_OFF = 17f
        const val DASH_PERIOD = 32f
        const val DASH_CYCLE_SECONDS = 0.82f
        const val MORPH_MS = 620f
        const val BREATH_SECONDS = 2.6f
    }

    private val path = Path()
    private val logoRect = RectF()
    private val logo: Bitmap? = BitmapFactory.decodeResource(resources, R.drawable.logo_mark)

    private val linePaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        style = Paint.Style.STROKE
        strokeCap = Paint.Cap.BUTT
        strokeJoin = Paint.Join.ROUND
    }
    private val glowPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        style = Paint.Style.STROKE
        strokeCap = Paint.Cap.BUTT
        strokeJoin = Paint.Join.ROUND
    }
    private val logoPaint = Paint(Paint.ANTI_ALIAS_FLAG or Paint.FILTER_BITMAP_FLAG)

    private val gradient = LinearGradient(
        0f, 0f, DESIGN_W, 0f,
        intArrayOf(
            0xFFFFFFFF.toInt(),
            0xFFBFFFD3.toInt(),
            0xFF3DF56D.toInt(),
            0xFFBFFFD3.toInt(),
            0xFFFFFFFF.toInt()
        ),
        floatArrayOf(0f, 0.28f, 0.5f, 0.72f, 1f),
        Shader.TileMode.CLAMP
    )

    private var phase = Phase.DISCONNECTED

    // Morph state: lift 1 = rounded arch, 0 = flat straight line.
    private var lift = 1f
    private var liftFrom = 1f
    private var liftTo = 1f
    private var morphStartNanos = 0L
    private var morphing = false
    private val morphInterpolator = PathInterpolator(0.65f, 0f, 0.35f, 1f)

    private var dashPhase = 0f
    private var clock = 0f
    private var lastFrameNanos = 0L

    private val ticker = object : Runnable {
        override fun run() {
            val now = System.nanoTime()
            val dt = if (lastFrameNanos == 0L) 0f else ((now - lastFrameNanos) / 1_000_000_000f).coerceIn(0f, 0.05f)
            lastFrameNanos = now
            advance(dt)
            invalidate()
            if (isAttachedToWindow) postOnAnimation(this)
        }
    }

    init {
        isFocusable = false
        importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO
    }

    fun setPhase(newPhase: Phase) {
        if (newPhase == phase) return
        phase = newPhase
        val target = if (newPhase == Phase.DISCONNECTED) 1f else 0f
        if (abs(lift - target) < 0.0001f && !morphing) {
            lift = target
            liftTo = target
        } else {
            liftFrom = lift
            liftTo = target
            morphStartNanos = System.nanoTime()
            morphing = true
        }
        if (newPhase == Phase.DISCONNECTED) dashPhase = 0f
        invalidate()
    }

    private fun advance(dt: Float) {
        clock += dt
        if (morphing) {
            val elapsedMs = (System.nanoTime() - morphStartNanos) / 1_000_000f
            val t = (elapsedMs / MORPH_MS).coerceIn(0f, 1f)
            lift = liftFrom + (liftTo - liftFrom) * morphInterpolator.getInterpolation(t)
            if (t >= 1f) {
                lift = liftTo
                morphing = false
            }
        }
        if (phase != Phase.DISCONNECTED) {
            // Dash pattern flows left to right: 32 design units every 0.82 s.
            dashPhase -= (DASH_PERIOD / DASH_CYCLE_SECONDS) * dt
            if (dashPhase < -DASH_PERIOD) dashPhase += DASH_PERIOD
        }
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

    // The dash phase changes every frame, so the DashPathEffect is rebuilt per
    // frame; it is a tiny allocation next to the canvas work.
    @SuppressLint("DrawAllocation")
    override fun onDraw(canvas: Canvas) {
        super.onDraw(canvas)
        val availW = width - paddingLeft - paddingRight
        val availH = height - paddingTop - paddingBottom
        if (availW <= 0 || availH <= 0) return

        val scale = min(availW / DESIGN_W, availH / DESIGN_H)
        val tx = paddingLeft + (availW - DESIGN_W * scale) / 2f
        val ty = paddingTop + (availH - DESIGN_H * scale) / 2f

        buildPath()

        canvas.save()
        canvas.translate(tx, ty)
        canvas.scale(scale, scale)

        // 1) Soft glow behind the line.
        glowPaint.strokeWidth = STROKE * 2.8f
        glowPaint.pathEffect = null
        when (phase) {
            Phase.DISCONNECTED -> {
                // Gentle breathing glow behind the solid arch (2.6 s cycle).
                val breathe = 0.5f + 0.5f * sin(clock * (2f * Math.PI.toFloat() / BREATH_SECONDS))
                glowPaint.color = 0xFFFFFFFF.toInt()
                glowPaint.alpha = ((0.14f + 0.22f * breathe) * 255f).toInt().coerceIn(0, 255)
            }
            Phase.CONNECTING -> {
                glowPaint.color = 0xFFD9FFE6.toInt()
                glowPaint.alpha = 120
            }
            Phase.CONNECTED -> {
                glowPaint.color = 0xFF3DF56D.toInt()
                glowPaint.alpha = 110
            }
        }
        canvas.drawPath(path, glowPaint)

        // 2) Main line.
        linePaint.strokeWidth = STROKE
        if (phase == Phase.DISCONNECTED) {
            linePaint.shader = null
            linePaint.color = 0xFFFFFFFF.toInt()
            linePaint.alpha = 245
            linePaint.pathEffect = null
        } else {
            linePaint.shader = gradient
            linePaint.alpha = 255
            linePaint.pathEffect = DashPathEffect(floatArrayOf(DASH_ON, DASH_OFF), dashPhase)
        }
        canvas.drawPath(path, linePaint)

        // 3) Logo mark sitting inside the arch / above the line.
        drawLogo(canvas)

        canvas.restore()
    }

    private fun buildPath() {
        val xl = CENTER_X - ARCH_R
        val xr = CENTER_X + ARCH_R
        fun y(height: Float) = BASELINE_Y - lift * height

        path.reset()
        path.moveTo(0f, y(0f))
        path.lineTo(xl - SHOULDER, y(0f))
        path.cubicTo(
            xl - SHOULDER * 0.45f, y(0f),
            xl, y(SHOULDER * 0.45f),
            xl, y(SHOULDER)
        )
        path.lineTo(xl, y(ARCH_H - ARCH_R))
        path.cubicTo(
            xl, y(ARCH_H - ARCH_R + ARCH_R * CIRCLE_K),
            CENTER_X - ARCH_R * CIRCLE_K, y(ARCH_H),
            CENTER_X, y(ARCH_H)
        )
        path.cubicTo(
            CENTER_X + ARCH_R * CIRCLE_K, y(ARCH_H),
            xr, y(ARCH_H - ARCH_R + ARCH_R * CIRCLE_K),
            xr, y(ARCH_H - ARCH_R)
        )
        path.lineTo(xr, y(SHOULDER))
        path.cubicTo(
            xr, y(SHOULDER * 0.45f),
            xr + SHOULDER * 0.45f, y(0f),
            xr + SHOULDER, y(0f)
        )
        path.lineTo(DESIGN_W, y(0f))
    }

    private fun drawLogo(canvas: Canvas) {
        val bitmap = logo ?: return
        val logoHeight = 106f
        val logoWidth = logoHeight * bitmap.width / bitmap.height
        val left = CENTER_X - logoWidth / 2f
        val bottom = BASELINE_Y - 2f
        val top = bottom - logoHeight
        logoRect.set(left, top, left + logoWidth, bottom)
        canvas.drawBitmap(bitmap, null, logoRect, logoPaint)
    }
}
