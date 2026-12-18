package com.dzshzx.zeta.ui.overlay

import android.accessibilityservice.AccessibilityService
import android.animation.Animator
import android.animation.AnimatorListenerAdapter
import android.animation.AnimatorSet
import android.animation.ValueAnimator
import android.app.Application
import android.content.Context
import android.content.res.Configuration
import android.graphics.Canvas
import android.graphics.Color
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
import androidx.compose.ui.util.lerp
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import kotlin.math.min
import top.yukonga.miuix.kmp.theme.darkColorScheme
import top.yukonga.miuix.kmp.theme.lightColorScheme

internal object GestureIndicator {
    private val main = Handler(Looper.getMainLooper())
    private val actives = mutableListOf<Active>()

    @Volatile private var visibleUntil = 0L

    val showing: Boolean
        get() = SystemClock.uptimeMillis() < visibleUntil

    internal val activeCount: Int
        get() = actives.size

    /** 按当前主题深浅解析主强调色（随暗色模式与 Zeta 设置切换，不写死裸单色）。 */
    internal fun resolveAccentColor(context: Context): Int {
        val app = context.applicationContext as? Application
        val settingDark = app?.let {
            runCatching { ZetaRuntime.get(it).deviceSettings.darkTheme }.getOrNull()
        }
        val isDark =
            settingDark
                ?: ((context.resources.configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK) ==
                    Configuration.UI_MODE_NIGHT_YES)
        return if (isDark) DarkAccentColor else LightAccentColor
    }

    /** 在 [displayId] 上沿 [path]（屏幕像素）画一次手势指示，[durationMs] 和真正注入的手势一样长。连续并发手势各自播完，不粗暴掐断前一手势。 */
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
            val accent = resolveAccentColor(context)
            if (swipe) {
                // 窗口只盖住轨迹那一块，不铺满整屏：每一帧要合成的少得多
                val area = RectF().also { copy.computeBounds(it, true) }
                val pad = SWIPE_PAD_DP * density
                area.inset(-pad, -pad)
                copy.offset(-area.left, -area.top)
                attach(
                    windowManager,
                    SwipeIndicatorView(context, copy, durationMs, accent),
                    params(
                        area.width().toInt().coerceAtLeast(1),
                        area.height().toInt().coerceAtLeast(1),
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
                    PressIndicatorView(context, longPress, holdMs, accent),
                    params(sizePx, sizePx, x, y),
                )
            }
        }
    }

    fun dismiss() {
        visibleUntil = 0L
        main.post { actives.toList().forEach(::finish) }
    }

    /** 服务断开：收掉所有指示。在主线程上调用。 */
    fun release() {
        visibleUntil = 0L
        actives.toList().forEach(::finish)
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
                title = WINDOW_TITLE
            }

    private fun attach(
        windowManager: WindowManager,
        view: IndicatorView,
        params: WindowManager.LayoutParams,
    ) {
        // 并发手势保留前一手势自然播完；仅超出上限时淘汰最早的一条，避免异常高频调用占满窗口槽位
        while (actives.size >= MAX_CONCURRENT) {
            finish(actives.first())
        }
        view.importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS
        runCatching { windowManager.addView(view, params) }
            .onSuccess {
                val indicator = Active(windowManager, view)
                actives.add(indicator)
                view.start { main.post { finish(indicator) } }
            }
            .onFailure { DiagLog.warn(DiagTopic.Phone, "添加手势指示窗口失败：$it") }
    }

    private fun finish(indicator: Active) {
        if (!actives.remove(indicator)) return
        indicator.view.cancel()
        try {
            indicator.windowManager.removeViewImmediate(indicator.view)
        } catch (_: RuntimeException) {
            // 窗口已被系统移除或宿主已销毁
        }
    }

    private class Active(val windowManager: WindowManager, val view: IndicatorView)

    internal const val WINDOW_TITLE = "ZetaGestureIndicator"
    internal const val MAX_CONCURRENT = 4
    private const val PRESS_WINDOW_DP = 68f
    private const val SWIPE_MIN_DP = 4f

    /** 轨迹四周留的空：指尖外圈 14dp + 黑描边 3dp + 安全余量。 */
    private const val SWIPE_PAD_DP = 20f
    private const val POP_IN_MS = 200L
    private const val TAP_HOLD_MS = 100L
    private const val FADE_OUT_MS = 180L
    private const val LONG_PRESS_MIN_MS = 300L
    private const val MIN_LONG_PRESS_HOLD_MS = 240L
    private const val MAX_LONG_PRESS_HOLD_MS = 620L
    private const val MIN_SWIPE_MS = 300L
    private const val SWIPE_FADE_MS = 160L
}

internal abstract class IndicatorView(context: Context) : View(context) {
    abstract fun start(onFinished: () -> Unit)

    abstract fun cancel()
}

internal class PressIndicatorView(
    context: Context,
    private val longPress: Boolean,
    private val holdMs: Long,
    internal val accentColor: Int,
) : IndicatorView(context) {
    private val paint = Paint(Paint.ANTI_ALIAS_FLAG)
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

        // 柔和强调色涟漪底
        paint.style = Paint.Style.FILL
        paint.color = withAlpha(accentColor, if (longPress) 0.22f else 0.16f)
        canvas.drawCircle(cx, cy, ring, paint)

        // 半透黑色对比外描边：确保纯白、高饱和蓝底上同样清晰可辨
        paint.style = Paint.Style.STROKE
        paint.strokeWidth = (if (longPress) 4.4f else 3.8f) * density
        paint.color = withAlpha(Color.BLACK, 0.46f)
        canvas.drawCircle(cx, cy, ring, paint)

        // 当前主题强调色主环
        paint.strokeWidth = (if (longPress) 2.6f else 2.1f) * density
        paint.color = withAlpha(accentColor, 0.98f)
        canvas.drawCircle(cx, cy, ring, paint)

        // 白色内高光细环
        paint.strokeWidth = 0.9f * density
        paint.color = withAlpha(Color.WHITE, 0.62f)
        canvas.drawCircle(cx, cy, ring - (if (longPress) 1.2f else 1.0f) * density, paint)

        // 中心点：黑底对比圈 + 强调色环体 + 白色高光内核
        paint.style = Paint.Style.FILL
        paint.color = withAlpha(Color.BLACK, 0.42f)
        canvas.drawCircle(cx, cy, (if (longPress) 5.2f else 4.2f) * density, paint)
        paint.color = withAlpha(accentColor, 0.96f)
        canvas.drawCircle(cx, cy, (if (longPress) 4.1f else 3.1f) * density, paint)
        paint.color = withAlpha(Color.WHITE, 0.96f)
        canvas.drawCircle(cx, cy, (if (longPress) 2.0f else 1.5f) * density, paint)

        // 长按外层扩散回声环（同样配对比黑描边）
        if (longPress) {
            val outer = 25f * density
            paint.style = Paint.Style.STROKE
            paint.strokeWidth = 2.4f * density
            paint.color = withAlpha(Color.BLACK, 0.34f)
            canvas.drawCircle(cx, cy, outer, paint)
            paint.strokeWidth = 1.2f * density
            paint.color = withAlpha(accentColor, 0.72f)
            canvas.drawCircle(cx, cy, outer, paint)
        }
    }
}

internal class SwipeIndicatorView(
    context: Context,
    private val path: Path,
    private val durationMs: Long,
    internal val accentColor: Int,
) : IndicatorView(context) {
    private val paint =
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            strokeCap = Paint.Cap.ROUND
            strokeJoin = Paint.Join.ROUND
        }
    private val density = resources.displayMetrics.density
    private val measure = PathMeasure(path, false)
    private val length = measure.length
    private val sampleX = FloatArray(COMET_SEGMENTS + 1)
    private val sampleY = FloatArray(COMET_SEGMENTS + 1)
    private val head = FloatArray(2)
    private val start = FloatArray(2).also { measure.getPosTan(0f, it, null) }
    private var lastSampledDistance = Float.NaN
    private var progress = 0f
    private var fade = 1f
    private var animator: AnimatorSet? = null

    internal fun setFrameForTest(progress: Float, fade: Float = 1f) {
        this.progress = progress.coerceIn(0f, 1f)
        this.fade = fade.coerceIn(0f, 1f)
    }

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

        // 全程极淡导向线（黑底衬托，兼顾浅色与深色画面）
        paint.style = Paint.Style.STROKE
        paint.strokeWidth = 3.2f * density
        paint.color = withAlpha(Color.BLACK, fade * 0.14f)
        canvas.drawPath(path, paint)
        paint.strokeWidth = 1.6f * density
        paint.color = withAlpha(accentColor, fade * 0.18f)
        canvas.drawPath(path, paint)

        // 锥形渐隐滑动彗尾：预分配采样缓冲，淡出期复用末帧采样零重采样
        val tailLength = min(distance, maxOf(length * 0.56f, 44f * density))
        if (tailLength > 0.5f) {
            if (distance != lastSampledDistance) {
                val tailStart = (distance - tailLength).coerceAtLeast(0f)
                for (i in 0..COMET_SEGMENTS) {
                    val d = tailStart + tailLength * (i / COMET_SEGMENTS.toFloat())
                    measure.getPosTan(d, head, null)
                    sampleX[i] = head[0]
                    sampleY[i] = head[1]
                }
                lastSampledDistance = distance
            }
            // 第 1 遍：半透黑色对比外描边
            for (i in 0 until COMET_SEGMENTS) {
                val t = (i + 0.5f) / COMET_SEGMENTS
                val taper = t * t
                paint.strokeWidth = lerp(1.5f, 8.6f, taper) * density
                paint.color = withAlpha(Color.BLACK, fade * 0.42f * taper)
                canvas.drawLine(sampleX[i], sampleY[i], sampleX[i + 1], sampleY[i + 1], paint)
            }
            // 第 2 遍：主题强调色锥形主尾
            for (i in 0 until COMET_SEGMENTS) {
                val t = (i + 0.5f) / COMET_SEGMENTS
                val taper = t * t
                paint.strokeWidth = lerp(0.9f, 5.6f, taper) * density
                paint.color = withAlpha(accentColor, fade * 0.90f * taper)
                canvas.drawLine(sampleX[i], sampleY[i], sampleX[i + 1], sampleY[i + 1], paint)
            }
            // 第 3 遍：接近彗头的白色高光丝线
            for (i in 0 until COMET_SEGMENTS) {
                val t = (i + 0.5f) / COMET_SEGMENTS
                if (t <= 0.35f) continue
                val core = (t - 0.35f) / 0.65f
                paint.strokeWidth = lerp(0.5f, 2.2f, core) * density
                paint.color = withAlpha(Color.WHITE, fade * 0.78f * core)
                canvas.drawLine(sampleX[i], sampleY[i], sampleX[i + 1], sampleY[i + 1], paint)
            }
            head[0] = sampleX[COMET_SEGMENTS]
            head[1] = sampleY[COMET_SEGMENTS]
        } else {
            measure.getPosTan(distance, head, null)
        }

        // 起点弱化锚点
        val startRadius = min(4.2f * density, 4.2f * density * (1f - progress) + 1.2f * density)
        paint.style = Paint.Style.FILL
        paint.color = withAlpha(Color.BLACK, fade * 0.30f)
        canvas.drawCircle(start[0], start[1], startRadius + 0.9f * density, paint)
        paint.color = withAlpha(accentColor, fade * 0.56f)
        canvas.drawCircle(start[0], start[1], startRadius, paint)
        paint.color = withAlpha(Color.WHITE, fade * 0.72f)
        canvas.drawCircle(start[0], start[1], startRadius * 0.45f, paint)

        // 彗头：外光晕 + 黑边外环 + 强调色环 + 黑边圆点 + 强调色核 + 白色高光内核
        paint.style = Paint.Style.FILL
        paint.color = withAlpha(accentColor, fade * 0.18f)
        canvas.drawCircle(head[0], head[1], 14f * density, paint)

        paint.style = Paint.Style.STROKE
        paint.strokeWidth = 3.0f * density
        paint.color = withAlpha(Color.BLACK, fade * 0.42f)
        canvas.drawCircle(head[0], head[1], 13f * density, paint)
        paint.strokeWidth = 1.8f * density
        paint.color = withAlpha(accentColor, fade * 0.90f)
        canvas.drawCircle(head[0], head[1], 13f * density, paint)

        paint.style = Paint.Style.FILL
        paint.color = withAlpha(Color.BLACK, fade * 0.40f)
        canvas.drawCircle(head[0], head[1], 7.4f * density, paint)
        paint.color = withAlpha(accentColor, fade * 0.96f)
        canvas.drawCircle(head[0], head[1], 6.2f * density, paint)
        paint.color = withAlpha(Color.WHITE, fade * 0.96f)
        canvas.drawCircle(head[0], head[1], 2.8f * density, paint)
    }

    private companion object {
        const val COMET_SEGMENTS = 18
    }
}

private val LightAccentColor: Int by lazy { lightColorScheme().primary.toArgb() }
private val DarkAccentColor: Int by lazy { darkColorScheme().primary.toArgb() }

private fun withAlpha(color: Int, alpha: Float): Int =
    Color.argb(
        (alpha.coerceIn(0f, 1f) * 255f).toInt(),
        Color.red(color),
        Color.green(color),
        Color.blue(color),
    )
