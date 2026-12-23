package com.dzshzx.zeta.ui.overlay

import android.accessibilityservice.AccessibilityService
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
import androidx.compose.ui.graphics.toArgb
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.phone.GestureKind
import com.dzshzx.zeta.phone.GestureMotionSpec
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.math.min
import top.yukonga.miuix.kmp.theme.darkColorScheme
import top.yukonga.miuix.kmp.theme.lightColorScheme

/**
 * 主屏手势视觉指示（短驻热复用单窗 + 零 GC 原生 Canvas + `uptimeMillis` 零延迟起笔）：
 * - 同一屏幕至多维护 1 个 `TYPE_ACCESSIBILITY_OVERLAY` 透明画布窗口，同时承载最多 [MAX_CONCURRENT] 个并发手势；
 * - 全部动画播完瞬间置 [View.GONE]，立即释放 Surface、退出 InputDispatcher 与 120Hz ARR；
 * - 2.5s 内再次触发直接复用已有窗口（零 `addView` IPC），超 2.5s 空闲或遇到敏感弹窗 / 截屏 / `release_gui` / 断开时立即
 *   `removeViewImmediate` 拆窗。
 */
internal object GestureIndicator {
    private val main = Handler(Looper.getMainLooper())
    private val stateLock = Any()

    private var host: WindowHost? = null
    private var generation = 0L
    private var visibleUntil = 0L
    private var captureHideCount = 0
    private var captureEpoch = 0L

    private val idleDetachRunnable = Runnable { detachHostIfIdle() }

    val showing: Boolean
        get() =
            synchronized(stateLock) {
                captureHideCount == 0 && SystemClock.uptimeMillis() < visibleUntil
            }

    internal val activeCount: Int
        get() = host?.view?.activeCount ?: 0

    internal val windowAttached: Boolean
        get() = host != null

    internal val windowVisibility: Int
        get() = host?.view?.visibility ?: View.GONE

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

    /**
     * 在 [displayId] 上沿 [path]（屏幕像素）画一次手势指示，[durationMs] 和真正注入的手势一样长。 起始时刻在派发线程同步读取
     * `SystemClock.uptimeMillis()`，保证零延迟起笔；连续并发手势各自播完，不粗暴掐断前一手势。
     */
    fun show(
        service: AccessibilityService,
        displayId: Int,
        path: Path,
        durationMs: Long,
        isScrollAction: Boolean = false,
    ) {
        val startedAtUptimeMs = SystemClock.uptimeMillis()
        // 调用方随后会把同一个 Path 交给系统注入，这里拷一份再到主线程上用
        val copy = Path(path)
        val density = service.resources.displayMetrics.density
        val length = PathMeasure(copy, false).length
        val swipe = isScrollAction || length >= SWIPE_MIN_DP * density
        val longPress = !swipe && durationMs >= LONG_PRESS_MIN_MS
        val kind =
            GestureMotionSpec.kindOf(
                swipe = swipe,
                longPress = longPress,
                isScrollAction = isScrollAction,
            )
        val totalMs = GestureMotionSpec.totalDurationMs(kind, durationMs)
        val token =
            synchronized(stateLock) {
                if (captureHideCount > 0) return
                visibleUntil = maxOf(visibleUntil, startedAtUptimeMs + totalMs + 100L)
                generation
            }
        main.post {
            if (SystemClock.uptimeMillis() - startedAtUptimeMs >= totalMs) {
                synchronized(stateLock) {
                    if (token == generation && activeCount == 0) visibleUntil = 0L
                }
                return@post
            }
            synchronized(stateLock) {
                // 防止前一手势的 onAllAnimationsFinished() 在本回调执行前清零 visibleUntil，导致新指示可见但 showing=false
                if (token != generation || captureHideCount > 0) return@post
                visibleUntil = maxOf(visibleUntil, startedAtUptimeMs + totalMs + 100L)
            }
            main.removeCallbacks(idleDetachRunnable)
            val targetHost =
                ensureHost(service, displayId)
                    ?: run {
                        synchronized(stateLock) {
                            if (token == generation && activeCount == 0) visibleUntil = 0L
                        }
                        return@post
                    }
            val view = targetHost.view
            view.accentColor = resolveAccentColor(view.context)
            if (view.visibility != View.VISIBLE) {
                view.visibility = View.VISIBLE
            }
            view.enqueue(
                kind = kind,
                path = copy,
                durationMs = durationMs,
                startedAtUptimeMs = startedAtUptimeMs,
            )
        }
    }

    /** 主动收起并立即拆窗（敏感弹窗、权限框、`release_gui`、手动清除）。任意线程可调用。 */
    fun dismiss() {
        synchronized(stateLock) { invalidateLocked() }
        if (Looper.myLooper() == Looper.getMainLooper()) {
            teardownHost()
        } else {
            main.post(::teardownHost)
        }
    }

    /** 截图兜底期间获取隐藏句柄：返回的释放回调幂等，且跨 [release] 调用旧句柄不会误减新一轮抑制计数。任意线程可调用。 */
    fun acquireCaptureHide(): () -> Unit {
        val epoch =
            synchronized(stateLock) {
                captureHideCount++
                invalidateLocked()
                captureEpoch
            }
        main.post(::teardownHost)
        val released = AtomicBoolean(false)
        return {
            if (released.compareAndSet(false, true)) {
                synchronized(stateLock) {
                    if (captureEpoch == epoch && captureHideCount > 0) {
                        captureHideCount--
                    }
                }
            }
        }
    }

    /** 服务断开：立即拆窗并重置抑制计数。在主线程上调用。 */
    fun release() {
        synchronized(stateLock) { invalidateLocked(resetCaptureHide = true) }
        teardownHost()
    }

    private fun invalidateLocked(resetCaptureHide: Boolean = false) {
        generation++
        visibleUntil = 0L
        if (resetCaptureHide) {
            captureHideCount = 0
            captureEpoch++
        }
    }

    private fun ensureHost(service: AccessibilityService, displayId: Int): WindowHost? {
        val current = host
        if (current != null && current.service === service && current.displayId == displayId) {
            return current
        }
        if (current != null) teardownHost()
        val context = OverlayDisplays.context(service, displayId) ?: return null
        val windowManager = context.getSystemService(WindowManager::class.java) ?: return null
        val view =
            GestureCanvasView(context) { onAllAnimationsFinished() }
                .apply {
                    importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS
                }
        val lp = fullScreenParams()
        return runCatching { windowManager.addView(view, lp) }
            .fold(
                onSuccess = {
                    WindowHost(service, displayId, windowManager, view).also { host = it }
                },
                onFailure = {
                    DiagLog.warn(DiagTopic.Phone, "添加手势指示窗口失败：$it")
                    null
                },
            )
    }

    private fun onAllAnimationsFinished() {
        val current = host ?: return
        // 播完即置 View.GONE：立刻释放 Surface、退出 InputDispatcher 与 120Hz ARR
        if (current.view.visibility != View.GONE) {
            current.view.visibility = View.GONE
        }
        synchronized(stateLock) { visibleUntil = 0L }
        main.removeCallbacks(idleDetachRunnable)
        main.postDelayed(idleDetachRunnable, IDLE_DETACH_MS)
    }

    private fun detachHostIfIdle() {
        val current = host ?: return
        if (current.view.activeCount == 0) {
            teardownHost()
        }
    }

    private fun teardownHost() {
        main.removeCallbacks(idleDetachRunnable)
        val current = host ?: return
        host = null
        current.view.clearAll()
        try {
            current.windowManager.removeViewImmediate(current.view)
        } catch (_: RuntimeException) {
            // 窗口已被系统移除或宿主已销毁
        }
    }

    private fun fullScreenParams() =
        WindowManager.LayoutParams(
                WindowManager.LayoutParams.MATCH_PARENT,
                WindowManager.LayoutParams.MATCH_PARENT,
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
                x = 0
                y = 0
                setFitInsetsTypes(0)
                layoutInDisplayCutoutMode =
                    WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS
                title = WINDOW_TITLE
            }

    private class WindowHost(
        val service: AccessibilityService,
        val displayId: Int,
        val windowManager: WindowManager,
        val view: GestureCanvasView,
    )

    internal const val WINDOW_TITLE = "ZetaGestureIndicator"
    internal const val MAX_CONCURRENT = GestureMotionSpec.MAX_CONCURRENT_MARKS
    internal const val IDLE_DETACH_MS = 2_500L
    private const val SWIPE_MIN_DP = 4f
    private const val LONG_PRESS_MIN_MS = 300L
}

/** 零 GC 单窗原生 Canvas 手势画布：预分配 4 槽位与采样缓冲，帧回调全程零对象分配。 */
internal class GestureCanvasView(
    context: Context,
    private val onAllFinished: () -> Unit = {},
) : View(context) {
    private class GestureSlot {
        var active: Boolean = false
        var sequence: Long = 0L
        var kind: GestureKind = GestureKind.TAP
        var startedAtUptimeMs: Long = 0L
        var durationMs: Long = 0L
        var totalDurationMs: Long = 0L
        var x: Float = 0f
        var y: Float = 0f
        val path = Path()
        val measure = PathMeasure()
        var pathLength: Float = 0f
        val startPoint = FloatArray(2)
        val headPoint = FloatArray(2)
        val sampleX = FloatArray(COMET_SEGMENTS + 1)
        val sampleY = FloatArray(COMET_SEGMENTS + 1)
        var lastSampledHead: Float = Float.NaN
        var lastSampledTail: Float = Float.NaN

        fun reset() {
            active = false
            sequence = 0L
            pathLength = 0f
            lastSampledHead = Float.NaN
            lastSampledTail = Float.NaN
            path.reset()
        }
    }

    private val density = resources.displayMetrics.density
    private val paint =
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            strokeCap = Paint.Cap.ROUND
            strokeJoin = Paint.Join.ROUND
        }
    private val slots = Array(GestureIndicator.MAX_CONCURRENT) { GestureSlot() }
    private val pressFrame = GestureMotionSpec.MutablePressFrame()
    private val swipeFrame = GestureMotionSpec.MutableSwipeFrame()
    private val boundsScratch = RectF()
    private var nextSequence = 1L
    private var ticking = false

    internal var accentColor: Int = LightAccentColor
    internal var overrideNowUptimeMs: Long? = null

    internal val activeCount: Int
        get() {
            var count = 0
            for (i in 0 until slots.size) {
                if (slots[i].active) count++
            }
            return count
        }

    private val frameTick = Runnable { onFrameTick() }

    internal fun enqueue(
        kind: GestureKind,
        path: Path,
        durationMs: Long,
        startedAtUptimeMs: Long,
    ) {
        val slot = acquireSlot()
        slot.active = true
        slot.sequence = nextSequence++
        slot.kind = kind
        slot.startedAtUptimeMs = startedAtUptimeMs
        slot.durationMs = durationMs
        slot.totalDurationMs = GestureMotionSpec.totalDurationMs(kind, durationMs)
        slot.lastSampledHead = Float.NaN
        slot.lastSampledTail = Float.NaN
        slot.path.reset()
        slot.path.set(path)
        if (kind == GestureKind.TAP || kind == GestureKind.LONG_PRESS) {
            slot.path.computeBounds(boundsScratch, true)
            slot.x = boundsScratch.centerX()
            slot.y = boundsScratch.centerY()
            slot.pathLength = 0f
        } else {
            slot.measure.setPath(slot.path, false)
            slot.pathLength = slot.measure.length
            slot.measure.getPosTan(0f, slot.startPoint, null)
            slot.x = slot.startPoint[0]
            slot.y = slot.startPoint[1]
        }
        invalidate()
        if (!ticking) {
            ticking = true
            postOnAnimation(frameTick)
        }
    }

    internal fun clearAll() {
        ticking = false
        removeCallbacks(frameTick)
        for (i in 0 until slots.size) {
            slots[i].reset()
        }
    }

    override fun onDetachedFromWindow() {
        clearAll()
        super.onDetachedFromWindow()
    }

    private fun acquireSlot(): GestureSlot {
        var oldestIndex = 0
        var oldestSeq = Long.MAX_VALUE
        for (i in 0 until slots.size) {
            val slot = slots[i]
            if (!slot.active) return slot
            if (slot.sequence < oldestSeq) {
                oldestSeq = slot.sequence
                oldestIndex = i
            }
        }
        return slots[oldestIndex]
    }

    internal fun advanceFrameForTest() = onFrameTick()

    private fun onFrameTick() {
        if (!ticking) return
        val now = overrideNowUptimeMs ?: SystemClock.uptimeMillis()
        var remaining = 0
        for (i in 0 until slots.size) {
            val slot = slots[i]
            if (!slot.active) continue
            if (now - slot.startedAtUptimeMs >= slot.totalDurationMs) {
                slot.reset()
            } else {
                remaining++
            }
        }
        if (remaining > 0) {
            invalidate()
            postOnAnimation(frameTick)
        } else {
            ticking = false
            invalidate()
            onAllFinished()
        }
    }

    override fun onDraw(canvas: Canvas) {
        val now = overrideNowUptimeMs ?: SystemClock.uptimeMillis()
        for (i in 0 until slots.size) {
            val slot = slots[i]
            if (!slot.active) continue
            val elapsed = now - slot.startedAtUptimeMs
            when (slot.kind) {
                GestureKind.TAP -> drawPress(canvas, slot, elapsed, longPress = false)
                GestureKind.LONG_PRESS -> drawPress(canvas, slot, elapsed, longPress = true)
                GestureKind.SWIPE -> drawSwipe(canvas, slot, elapsed, isScrollAction = false)
                GestureKind.SCROLL_ACTION -> drawSwipe(canvas, slot, elapsed, isScrollAction = true)
            }
        }
    }

    private fun drawPress(canvas: Canvas, slot: GestureSlot, elapsedMs: Long, longPress: Boolean) {
        GestureMotionSpec.samplePressInto(elapsedMs, longPress, slot.durationMs, pressFrame)
        if (pressFrame.finished || pressFrame.alpha <= 0.001f) return
        val cx = slot.x
        val cy = slot.y
        val alpha = pressFrame.alpha
        val scale = pressFrame.scale
        val ring = 20f * density * pressFrame.ringRadiusRatio * scale

        // 柔和强调色涟漪底
        paint.style = Paint.Style.FILL
        paint.color = withAlpha(accentColor, alpha * if (longPress) 0.22f else 0.16f)
        canvas.drawCircle(cx, cy, ring, paint)

        // 半透黑色对比外描边 + 主题强调色主环：确保纯白、高饱和蓝底上同样清晰可辨
        drawContrastedRing(
            canvas = canvas,
            cx = cx,
            cy = cy,
            radius = ring,
            outerStroke = (if (longPress) 4.4f else 3.8f) * density,
            outerAlpha = alpha * 0.46f,
            innerStroke = (if (longPress) 2.6f else 2.1f) * density,
            innerAlpha = alpha * 0.98f,
            accentColor = accentColor,
            paint = paint,
        )

        // 白色内高光细环
        paint.style = Paint.Style.STROKE
        paint.strokeWidth = 0.9f * density
        paint.color = withAlpha(Color.WHITE, alpha * 0.62f)
        canvas.drawCircle(
            cx,
            cy,
            (ring - (if (longPress) 1.2f else 1.0f) * density).coerceAtLeast(0f),
            paint,
        )

        // 中心点：黑底对比圈 + 强调色环体 + 白色高光内核
        drawContrastedDot(
            canvas = canvas,
            cx = cx,
            cy = cy,
            outerRadius = (if (longPress) 5.2f else 4.2f) * density * scale,
            outerAlpha = alpha * 0.42f,
            midRadius = (if (longPress) 4.1f else 3.1f) * density * scale,
            midAlpha = alpha * 0.96f,
            coreRadius = (if (longPress) 2.0f else 1.5f) * density * scale,
            coreAlpha = alpha * 0.96f,
            accentColor = accentColor,
            paint = paint,
        )

        // 长按外层扩散回声环
        if (longPress && pressFrame.echoAlpha > 0.001f) {
            drawContrastedRing(
                canvas = canvas,
                cx = cx,
                cy = cy,
                radius = 25f * density * pressFrame.ringRadiusRatio * scale,
                outerStroke = 2.4f * density,
                outerAlpha = pressFrame.echoAlpha * 0.47f,
                innerStroke = 1.2f * density,
                innerAlpha = pressFrame.echoAlpha,
                accentColor = accentColor,
                paint = paint,
            )
        }
    }

    private fun drawSwipe(
        canvas: Canvas,
        slot: GestureSlot,
        elapsedMs: Long,
        isScrollAction: Boolean,
    ) {
        GestureMotionSpec.sampleSwipeInto(elapsedMs, slot.durationMs, isScrollAction, swipeFrame)
        if (swipeFrame.finished || swipeFrame.fade <= 0.001f) return
        val length = slot.pathLength
        val progress = swipeFrame.progress
        val fade = swipeFrame.fade
        val headDistance = length * progress
        val tailStart =
            min(
                headDistance,
                (length * swipeFrame.tailStartFraction).coerceAtLeast(
                    (headDistance -
                            maxOf(length * GestureMotionSpec.TAIL_MAX_FRACTION, 44f * density))
                        .coerceAtLeast(0f),
                ),
            )
        val tailLength = (headDistance - tailStart).coerceAtLeast(0f)

        // 全程极淡导向线（黑底衬托，兼顾浅色与深色画面）
        paint.style = Paint.Style.STROKE
        paint.strokeWidth = 3.2f * density
        paint.color = withAlpha(Color.BLACK, fade * 0.14f)
        canvas.drawPath(slot.path, paint)
        paint.strokeWidth = 1.6f * density
        paint.color = withAlpha(accentColor, fade * 0.18f)
        canvas.drawPath(slot.path, paint)

        // 锥形渐隐滑动彗尾：预分配采样缓冲，淡出期复用采样零重采样
        if (tailLength > 0.5f) {
            if (headDistance != slot.lastSampledHead || tailStart != slot.lastSampledTail) {
                for (i in 0..COMET_SEGMENTS) {
                    val d = tailStart + tailLength * (i / COMET_SEGMENTS.toFloat())
                    slot.measure.getPosTan(d, slot.headPoint, null)
                    slot.sampleX[i] = slot.headPoint[0]
                    slot.sampleY[i] = slot.headPoint[1]
                }
                slot.lastSampledHead = headDistance
                slot.lastSampledTail = tailStart
            }
            drawCometLayer(canvas, slot, Color.BLACK, fade, 0.42f, 1.5f, 8.6f, quadratic = true)
            drawCometLayer(canvas, slot, accentColor, fade, 0.90f, 0.9f, 5.6f, quadratic = true)
            drawCometLayer(
                canvas,
                slot,
                Color.WHITE,
                fade,
                0.78f,
                0.5f,
                2.2f,
                quadratic = false,
                minT = 0.35f,
            )
            slot.headPoint[0] = slot.sampleX[COMET_SEGMENTS]
            slot.headPoint[1] = slot.sampleY[COMET_SEGMENTS]
        } else {
            slot.measure.getPosTan(headDistance, slot.headPoint, null)
        }

        // 起点弱化锚点
        val startRadius = min(4.2f * density, 4.2f * density * (1f - progress) + 1.2f * density)
        drawContrastedDot(
            canvas = canvas,
            cx = slot.startPoint[0],
            cy = slot.startPoint[1],
            outerRadius = startRadius + 0.9f * density,
            outerAlpha = fade * 0.30f,
            midRadius = startRadius,
            midAlpha = fade * 0.56f,
            coreRadius = startRadius * 0.45f,
            coreAlpha = fade * 0.72f,
            accentColor = accentColor,
            paint = paint,
        )

        // 彗头：外光晕 + 黑边外环 + 强调色环 + 黑边圆点 + 强调色核 + 白色高光内核
        paint.style = Paint.Style.FILL
        paint.color = withAlpha(accentColor, fade * 0.18f)
        canvas.drawCircle(slot.headPoint[0], slot.headPoint[1], 14f * density, paint)

        drawContrastedRing(
            canvas = canvas,
            cx = slot.headPoint[0],
            cy = slot.headPoint[1],
            radius = 13f * density,
            outerStroke = 3.0f * density,
            outerAlpha = fade * 0.42f,
            innerStroke = 1.8f * density,
            innerAlpha = fade * 0.90f,
            accentColor = accentColor,
            paint = paint,
        )

        drawContrastedDot(
            canvas = canvas,
            cx = slot.headPoint[0],
            cy = slot.headPoint[1],
            outerRadius = 7.4f * density,
            outerAlpha = fade * 0.40f,
            midRadius = 6.2f * density,
            midAlpha = fade * 0.96f,
            coreRadius = 2.8f * density,
            coreAlpha = fade * 0.96f,
            accentColor = accentColor,
            paint = paint,
        )
    }

    private fun drawCometLayer(
        canvas: Canvas,
        slot: GestureSlot,
        color: Int,
        fade: Float,
        baseAlpha: Float,
        startWidth: Float,
        endWidth: Float,
        quadratic: Boolean,
        minT: Float = 0f,
    ) {
        val span = 1f - minT
        for (i in 0 until COMET_SEGMENTS) {
            val t = (i + 0.5f) / COMET_SEGMENTS
            if (t <= minT) continue
            val factor = if (quadratic) t * t else (t - minT) / span
            paint.strokeWidth = (startWidth + (endWidth - startWidth) * factor) * density
            paint.color = withAlpha(color, fade * baseAlpha * factor)
            canvas.drawLine(
                slot.sampleX[i],
                slot.sampleY[i],
                slot.sampleX[i + 1],
                slot.sampleY[i + 1],
                paint,
            )
        }
    }

    private companion object {
        const val COMET_SEGMENTS = 18
    }
}

private val LightAccentColor: Int by lazy { lightColorScheme().primary.toArgb() }
private val DarkAccentColor: Int by lazy { darkColorScheme().primary.toArgb() }

private fun drawContrastedRing(
    canvas: Canvas,
    cx: Float,
    cy: Float,
    radius: Float,
    outerStroke: Float,
    outerAlpha: Float,
    innerStroke: Float,
    innerAlpha: Float,
    accentColor: Int,
    paint: Paint,
) {
    paint.style = Paint.Style.STROKE
    paint.strokeWidth = outerStroke
    paint.color = withAlpha(Color.BLACK, outerAlpha)
    canvas.drawCircle(cx, cy, radius, paint)
    paint.strokeWidth = innerStroke
    paint.color = withAlpha(accentColor, innerAlpha)
    canvas.drawCircle(cx, cy, radius, paint)
}

private fun drawContrastedDot(
    canvas: Canvas,
    cx: Float,
    cy: Float,
    outerRadius: Float,
    outerAlpha: Float,
    midRadius: Float,
    midAlpha: Float,
    coreRadius: Float,
    coreAlpha: Float,
    accentColor: Int,
    paint: Paint,
) {
    paint.style = Paint.Style.FILL
    paint.color = withAlpha(Color.BLACK, outerAlpha)
    canvas.drawCircle(cx, cy, outerRadius, paint)
    paint.color = withAlpha(accentColor, midAlpha)
    canvas.drawCircle(cx, cy, midRadius, paint)
    paint.color = withAlpha(Color.WHITE, coreAlpha)
    canvas.drawCircle(cx, cy, coreRadius, paint)
}

private fun withAlpha(color: Int, alpha: Float): Int =
    Color.argb(
        (alpha.coerceIn(0f, 1f) * 255f).toInt(),
        Color.red(color),
        Color.green(color),
        Color.blue(color),
    )
