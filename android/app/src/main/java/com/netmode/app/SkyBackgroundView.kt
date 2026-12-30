package com.netmode.app

import android.content.Context
import android.graphics.Canvas
import android.graphics.LinearGradient
import android.graphics.Paint
import android.graphics.RadialGradient
import android.graphics.Shader
import android.util.AttributeSet
import android.view.View

/**
 * Paints the NetMode sky-blue background: a vertical gradient with two soft
 * radial washes, matching the desktop app's palette.
 */
class SkyBackgroundView @JvmOverloads constructor(
    context: Context,
    attrs: AttributeSet? = null
) : View(context, attrs) {

    private val basePaint = Paint(Paint.ANTI_ALIAS_FLAG)
    private val washPaint = Paint(Paint.ANTI_ALIAS_FLAG)

    private var baseShader: LinearGradient? = null
    private var whiteWash: RadialGradient? = null
    private var mintWash: RadialGradient? = null

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        super.onSizeChanged(w, h, oldw, oldh)
        if (w <= 0 || h <= 0) return
        baseShader = LinearGradient(
            0f, 0f, 0f, h.toFloat(),
            intArrayOf(0xFFB5DCFF.toInt(), 0xFFA8D6FF.toInt(), 0xFF8EC5FA.toInt()),
            floatArrayOf(0f, 0.45f, 1f),
            Shader.TileMode.CLAMP
        )
        // Soft white wash in the top-left corner.
        whiteWash = RadialGradient(
            w * 0.08f, h * 0.05f, w * 0.90f,
            intArrayOf(0x73FFFFFF.toInt(), 0x00FFFFFF),
            null,
            Shader.TileMode.CLAMP
        )
        // Subtle mint wash near the top-right.
        mintWash = RadialGradient(
            w * 0.95f, h * 0.02f, w * 0.55f,
            intArrayOf(0x1F3DF56D, 0x003DF56D),
            null,
            Shader.TileMode.CLAMP
        )
    }

    override fun onDraw(canvas: Canvas) {
        val w = width.toFloat()
        val h = height.toFloat()
        if (w <= 0f || h <= 0f) return

        basePaint.shader = baseShader
        canvas.drawRect(0f, 0f, w, h, basePaint)

        washPaint.shader = whiteWash
        canvas.drawRect(0f, 0f, w, h, washPaint)

        washPaint.shader = mintWash
        canvas.drawRect(0f, 0f, w, h, washPaint)
    }
}
