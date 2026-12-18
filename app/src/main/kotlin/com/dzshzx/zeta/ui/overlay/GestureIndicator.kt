package com.dzshzx.zeta.ui.overlay

import android.accessibilityservice.AccessibilityService
import android.animation.Animator
import android.animation.AnimatorListenerAdapter
import android.animation.AnimatorSet
import android.animation.ValueAnimator
import android.content.Context
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.Path
import android.graphics.PathMeasure
import android.graphics.PixelFormat
import android.graphics.RectF
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.view.Gravity
import android.view.View
import android.view.WindowManager
import android.view.animation.DecelerateInterpolator
import android.view.animation.LinearInterpolator
import android.view.animation.OvershootInterpolator
import androidx.compose.ui.graphics.toArgb
import com.dzshzx.zeta.ui.components.GestureIndicatorColor
import kotlin.math.min

internal object GestureIndicator {
    private val main = Handler(Looper.getMainLooper())
    private var active: Active? = null

    @Volatile private var visibleUntil = 0L

    val showing: Boolean
        get() = SystemClock.uptimeMillis() < visibleUntil

    /** 在 [displayId] 上沿 [path]（屏幕像素）画一次手势指示，[durationMs] 和真正注入的手势一样长。 */
    fun show(service: AccessibilityService, displayId: Int, path: Path, durationMs: Long) {
        // 调用方随后会把同一个 Path 交给系统注入，这里拷一份再到主线程上用
        val copy = Path(path)
        val density = service.resources.displayMetrics.density
        val length = PathMeasure(copy, false).length
        val swipe = length >= SWIPE_MIN_DP * density
        val longPress = !swipe && durationMs >= LONG_PRESS_MIN_MS
        val holdMs =
            if (longPress) {
                (durationMs - POP_IN_MS - FADE_OUT_MS).coerceIn(
                    MIN_LONG_PRESS_HOLD_MS,
                    MAX_LONG_PRESS_HOLD_MS,
                )
            } else TAP_HOLD_MS
        val totalMs =
            if (swipe) durationMs.coerceAtLeast(MIN_SWIPE_MS) + SWIPE_FADE_MS
            else POP_IN_MS + holdMs + FADE_OUT_MS
        visibleUntil = maxOf(visibleUntil, SystemClock.uptimeMillis() + totalMs + 200)
        main.post {
            val context = OverlayDisplays.context(service, displayId) ?: return@post
            val windowManager = context.getSystemService(WindowManager::class.java) ?: return@post
            if (swipe) {
                // 窗口只盖住轨迹那一块，不铺满整屏：每一帧要合成的少得多
                val area = RectF().also { copy.computeBounds(it, true) }
                val pad = SWIPE_PAD_DP * density
                area.inset(-pad, -pad)
                copy.offset(-area.left, -area.top)
                attach(
                    windowManager,
                    SwipeIndicatorView(context, copy, durationMs),
                    params(
                        area.width().toInt(),
                        area.height().toInt(),
                        area.left.toInt(),
                        area.top.toInt(),
                    ),
                )
            } else {
                val point = RectF().also { copy.computeBounds(it, true) }
                val sizePx = (PRESS_WINDOW_DP * density).toInt()
                val x = point.centerX().toInt() - sizePx / 2
                val y = point.centerY().toInt() - sizePx / 2
                attach(
                    windowManager,
                    PressIndicatorView(context, longPress, holdMs),
                    params(sizePx, sizePx, x, y),
                )
            }
        }
    }

    fun dismiss() {
        visibleUntil = 0L
        main.post { active?.let(::finish) }
    }

    /** 服务断开：收掉指示。在主线程上调用。 */
    fun release() {
        visibleUntil = 0L
        active?.let(::finish)
    }

    private fun params(width: Int, height: Int, x: Int, y: Int) =
        WindowManager.LayoutParams(
                width,
                height,
                WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
                WindowManager.LayoutParams.FLAG_HARDWARE_ACCELERATED or
                    WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or
                    WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE or
                    WindowManager.LayoutParams.FLAG_LAYOUT_NO_LIMITS or
                    WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN,
                PixelFormat.TRANSLUCENT,
            )
            .apply {
                gravity = Gravity.TOP or Gravity.START
                this.x = x
                this.y = y
                setFitInsetsTypes(0)
                layoutInDisplayCutoutMode =
                    WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS
                title = "ZetaGestureIndicator"
            }

    private fun attach(
        windowManager: WindowManager,
        view: IndicatorView,
        params: WindowManager.LayoutParams,
    ) {
        active?.let(::finish)
        view.importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS
        runCatching { windowManager.addView(view, params) }
            .onSuccess {
                val indicator = Active(windowManager, view)
                active = indicator
                view.start { main.post { finish(indicator) } }
            }
    }

    private fun finish(indicator: Active) {
        if (active === indicator) active = null
        indicator.view.cancel()
        runCatching { indicator.windowManager.removeViewImmediate(indicator.view) }
    }

    private class Active(val windowManager: WindowManager, val view: IndicatorView)

    private const val PRESS_WINDOW_DP = 60f
    private const val SWIPE_MIN_DP = 4f

    /** 轨迹四周留的空：指尖外圈的半径 13，加上线宽。 */
    private const val SWIPE_PAD_DP = 16f
    private const val POP_IN_MS = 200L
    private const val TAP_HOLD_MS = 100L
    private const val FADE_OUT_MS = 180L
    private const val LONG_PRESS_MIN_MS = 300L
    private const val MIN_LONG_PRESS_HOLD_MS = 240L
    private const val MAX_LONG_PRESS_HOLD_MS = 620L
    private const val MIN_SWIPE_MS = 300L
    private const val SWIPE_FADE_MS = 160L
}

private abstract class IndicatorView(context: Context) : View(context) {
    abstract fun start(onFinished: () -> Unit)

    abstract fun cancel()
}

private class PressIndicatorView(
    context: Context,
    private val longPress: Boolean,
    private val holdMs: Long,
) : IndicatorView(context) {
    private val paint =
        Paint(Paint.ANTI_ALIAS_FLAG).apply { color = GestureIndicatorColor.toArgb() }
    private val density = resources.displayMetrics.density

    override fun start(onFinished: () -> Unit) {
        alpha = 0f
        scaleX = 0.5f
        scaleY = 0.5f
        val grow = if (longPress) 1.12f else 1.06f
        animate()
            .alpha(1f)
            .scaleX(1f)
            .scaleY(1f)
            .setDuration(200L)
            .setInterpolator(OvershootInterpolator(2f))
            .withEndAction {
                animate()
                    .alpha(0f)
                    .scaleX(grow)
                    .scaleY(grow)
                    .setDuration(180L)
                    .setStartDelay(holdMs)
                    .setInterpolator(DecelerateInterpolator())
                    .withEndAction { onFinished() }
                    .start()
            }
            .start()
    }

    override fun cancel() {
        animate().cancel()
    }

    override fun onDraw(canvas: Canvas) {
        val cx = width / 2f
        val cy = height / 2f
        val ring = 20f * density
        paint.style = Paint.Style.FILL
        paint.alpha = if (longPress) 0x38 else 0x2A
        canvas.drawCircle(cx, cy, ring, paint)
        paint.style = Paint.Style.STROKE
        paint.strokeWidth = (if (longPress) 2.5f else 2f) * density
        paint.alpha = 255
        canvas.drawCircle(cx, cy, ring, paint)
        paint.style = Paint.Style.FILL
        paint.alpha = 230
        canvas.drawCircle(cx, cy, (if (longPress) 4f else 3f) * density, paint)
        if (longPress) {
            paint.style = Paint.Style.STROKE
            paint.strokeWidth = density
            paint.alpha = 110
            canvas.drawCircle(cx, cy, 25f * density, paint)
        }
    }
}

private class SwipeIndicatorView(
    context: Context,
    private val path: Path,
    private val durationMs: Long,
) : IndicatorView(context) {
    private val paint =
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            color = GestureIndicatorColor.toArgb()
            strokeCap = Paint.Cap.ROUND
            strokeJoin = Paint.Join.ROUND
        }
    private val density = resources.displayMetrics.density
    private val measure = PathMeasure(path, false)
    private val length = measure.length
    private val trail = Path()
    private val head = FloatArray(2)
    private val start = FloatArray(2).also { measure.getPosTan(0f, it, null) }
    private var progress = 0f
    private var fade = 1f
    private var animator: AnimatorSet? = null

    override fun start(onFinished: () -> Unit) {
        val advance =
            ValueAnimator.ofFloat(0f, 1f).apply {
                duration = durationMs.coerceAtLeast(300L)
                interpolator = LinearInterpolator()
                addUpdateListener {
                    progress = it.animatedValue as Float
                    invalidate()
                }
            }
        val fadeOut =
            ValueAnimator.ofFloat(1f, 0f).apply {
                duration = 160L
                addUpdateListener {
                    fade = it.animatedValue as Float
                    invalidate()
                }
            }
        animator =
            AnimatorSet().apply {
                playSequentially(advance, fadeOut)
                addListener(
                    object : AnimatorListenerAdapter() {
                        override fun onAnimationEnd(animation: Animator) = onFinished()
                    },
                )
                start()
            }
    }

    override fun cancel() {
        animator?.removeAllListeners()
        animator?.cancel()
        animator = null
    }

    override fun onDraw(canvas: Canvas) {
        val distance = length * progress
        trail.reset()
        measure.getSegment(0f, distance, trail, true)
        measure.getPosTan(distance, head, null)

        paint.style = Paint.Style.STROKE
        paint.strokeWidth = 2f * density
        paint.alpha = (fade * 0.12f * 255).toInt()
        canvas.drawPath(path, paint)

        paint.strokeWidth = 3f * density
        paint.alpha = (fade * 0.62f * 255).toInt()
        canvas.drawPath(trail, paint)

        paint.style = Paint.Style.FILL
        paint.alpha = (fade * 0.9f * 255).toInt()
        canvas.drawCircle(head[0], head[1], 7f * density, paint)

        paint.style = Paint.Style.STROKE
        paint.strokeWidth = 1.5f * density
        paint.alpha = (fade * 0.48f * 255).toInt()
        canvas.drawCircle(head[0], head[1], 13f * density, paint)

        paint.style = Paint.Style.FILL
        paint.alpha = (fade * 0.5f * 255).toInt()
        canvas.drawCircle(
            start[0],
            start[1],
            min(4f * density, 4f * density * (1f - progress) + density),
            paint,
        )
    }
}
