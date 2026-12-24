package com.dzshzx.zeta.phone

import android.accessibilityservice.AccessibilityService
import android.accessibilityservice.GestureDescription
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Path
import android.graphics.PathMeasure
import android.graphics.Point
import android.graphics.Rect
import android.graphics.RectF
import android.hardware.display.DisplayManager
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Log
import android.view.Display
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityNodeInfo
import android.view.accessibility.AccessibilityWindowInfo
import com.dzshzx.zeta.core.Notifier
import com.dzshzx.zeta.core.ScreenLock
import com.dzshzx.zeta.core.SwipedAway
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.ui.overlay.OverlayCaptureRegistry
import com.dzshzx.zeta.ui.overlay.OverlayDisplays
import com.dzshzx.zeta.ui.overlay.OverlayHost
import com.dzshzx.zeta.ui.overlay.OverlayWindow
import com.dzshzx.zeta.ui.overlay.ResultCardHost
import com.dzshzx.zeta.ui.overlay.SnapshotNotifier
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import kotlin.math.abs
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow

/**
 * Zeta 的无障碍服务：给 [PhoneTools] 读屏幕上的控件、做手势、截图。 它自己不监听什么，也不主动做任何事，只在代理调用手机工具时被用到。
 *
 * Zeta 自己的悬浮层（后台屏胶囊、结果卡片）也挂在这里，但代理看到的控件列表和截图都不含它们；代理在主屏上的手势经过胶囊时，先请胶囊让开再注入。
 */
class ZetaAccessibilityService : AccessibilityService() {
    internal enum class GestureOutcome {
        COMPLETED,
        REJECTED_NOT_DISPATCHED,
        CANCELLED,
    }

    private val main = Handler(Looper.getMainLooper())
    private val executor = Executors.newSingleThreadExecutor()
    private val promptCheckExecutor = Executors.newSingleThreadExecutor { runnable ->
        Thread(runnable, "zeta-prompt-check").apply { isDaemon = true }
    }
    private val promptCheckSeq = AtomicLong(0L)
    private val keyboardCheckSeq = AtomicLong(0L)
    private val syncMaskTask = Runnable { applyEventMask(active = UiSettleTracker.isMaskExpanded) }

    override fun onServiceConnected() {
        instance = this
        UiSettleTracker.onConnected(
            packageName = packageName,
            applyMask = { _ ->
                main.removeCallbacks(syncMaskTask)
                main.post(syncMaskTask)
            },
            scheduleIdle = { delayMs, task -> main.postDelayed(task, delayMs) },
            cancelIdle = { task -> main.removeCallbacks(task) },
        )
        // 悬浮层的 snapshotFlow 靠它收到状态变化：这个服务可能比任何界面都先起来
        SnapshotNotifier.ensureStarted()
        ScreenLock.attach(this, ScreenLock.OWNER_ACCESSIBILITY)
        if (ZetaRuntime.ifCreated() == null && SwipedAway.lastExit(this)) {
            DiagLog.info(DiagTopic.App, "上次是从最近任务划掉的：先不启动中枢，等打开界面或有任务时再启动")
            Notifier.clearProgress(this)
            ZetaRuntime.whenCreated(attachWhenRuntimeCreated)
        } else {
            attachOverlays()
        }
    }

    private fun attachOverlays() {
        ZetaRuntime.ifCreated()?.platform?.setSystemPromptOnMain(systemPromptState.value)
        OverlayHost.attach(this)
        ResultCardHost.attach(this)
    }

    override fun onUnbind(intent: Intent?): Boolean {
        detachOverlays()
        return super.onUnbind(intent)
    }

    override fun onDestroy() {
        detachOverlays()
        executor.shutdown()
        promptCheckExecutor.shutdown()
        super.onDestroy()
    }

    private fun detachOverlays() {
        if (instance !== this) return
        instance = null
        promptCheckSeq.incrementAndGet()
        keyboardCheckSeq.incrementAndGet()
        setSystemPromptOnMain(false)
        secureCache.clear()
        main.removeCallbacks(syncMaskTask)
        UiSettleTracker.onDisconnected()
        OverlayHost.detach()
        ResultCardHost.detach()
        OverlayDisplays.release()
        ScreenLock.detach(ScreenLock.OWNER_ACCESSIBILITY)
        synchronized(yieldLock) {
            yieldHolds = 0
            main.removeCallbacks(restoreCapsule)
            ZetaRuntime.ifCreated()?.platform?.setGestureYielded(false)
        }
        ZetaRuntime.ifCreated()?.platform?.phoneHost?.releaseOrphanedOverlayPauses()
    }

    private fun setSystemPromptOnMain(active: Boolean) {
        if (systemPromptState.value != active) {
            systemPromptState.value = active
        }
        ZetaRuntime.ifCreated()?.platform?.setSystemPromptOnMain(active)
    }

    /** 活跃期扩增事件掩码（50ms），空闲 10s 回落轻量掩码（200ms）；始终在主线程且无任何业务锁时执行。 */
    private fun applyEventMask(active: Boolean) {
        if (instance !== this) return
        try {
            val info = serviceInfo ?: return
            val targetTypes =
                if (active) UiSettleTracker.ACTIVE_EVENT_TYPES
                else UiSettleTracker.LIGHTWEIGHT_EVENT_TYPES
            val targetTimeout =
                if (active) UiSettleTracker.ACTIVE_TIMEOUT_MS
                else UiSettleTracker.LIGHTWEIGHT_TIMEOUT_MS
            if (info.eventTypes == targetTypes && info.notificationTimeout == targetTimeout) return
            info.eventTypes = targetTypes
            info.notificationTimeout = targetTimeout
            serviceInfo = info
        } catch (_: Throwable) {
            // 服务尚未就绪或已解绑，忽略
        }
    }

    private fun safeMainDisplay(): Int = runCatching {
        OverlayWindow.mainDisplay(this)
    }
        .getOrDefault(Display.DEFAULT_DISPLAY)

    override fun onAccessibilityEvent(event: AccessibilityEvent?) {
        if (event == null) return
        val type = event.eventType
        val rawDisplayId = event.displayId
        val displayId =
            if (rawDisplayId == Display.INVALID_DISPLAY) Display.DEFAULT_DISPLAY else rawDisplayId
        val pkg = event.packageName?.toString()

        // 严禁常态拉取 event.source：仅在 ScreenControls.scroll() 显式开启瞬态滚动追踪时读边界
        if (
            type == AccessibilityEvent.TYPE_VIEW_SCROLLED &&
                UiSettleTracker.isScrollTrackingActive(displayId)
        ) {
            val bounds = runCatching {
                event.source?.let { src ->
                    val rect = Rect()
                    src.getBoundsInScreen(rect)
                    if (rect.width() > 0 && rect.height() > 0) ScreenControls.box(rect) else null
                }
            }
                .getOrNull()
            UiSettleTracker.onScrollEvent(
                displayId = displayId,
                packageName = pkg,
                bounds = bounds,
                deltaX = ScrollCheck.normalizeDelta(event.scrollDeltaX),
                deltaY = ScrollCheck.normalizeDelta(event.scrollDeltaY),
            )
        }

        val prevForeground = UiSettleTracker.foregroundPackage(displayId)
        val updatesForeground =
            if (
                shouldQueryWindowsForForeground(
                    eventType = type,
                    windowId = event.windowId,
                    packageName = pkg,
                    className = event.className?.toString(),
                    currentForegroundPackage = prevForeground,
                )
            ) {
                isForegroundWindowEvent(event, windowsOn(displayId))
            } else {
                false
            }
        UiSettleTracker.onEvent(
            displayId = displayId,
            eventType = type,
            packageName = pkg,
            updatesForeground = updatesForeground,
        )
        val nextForeground = UiSettleTracker.foregroundPackage(displayId)
        if (nextForeground != null && nextForeground != prevForeground) {
            A11yReadExecutor.shared.onPackageChanged(displayId)
        }

        if (type == AccessibilityEvent.TYPE_WINDOWS_CHANGED) {
            secureCache.remove(displayId)
            val mainDisplayId = safeMainDisplay()
            val overlay = ZetaRuntime.ifCreated()?.platform?.overlayState?.value
            val capsuleVisible = overlay?.capsuleBounds != null
            val needPromptCheck =
                systemPromptState.value ||
                    capsuleVisible ||
                    overlay?.resultCardVisible == true ||
                    OverlayCaptureRegistry.hasMountedMainOverlays()
            if (
                shouldHandleMainWindowsChanged(
                    eventDisplayId = displayId,
                    rawDisplayId = rawDisplayId,
                    mainDisplayId = mainDisplayId,
                    needsMainWindows = needPromptCheck,
                )
            ) {
                scheduleMainWindowsRefresh(
                    mainDisplayId = mainDisplayId,
                    checkPrompt = needPromptCheck,
                    trackKeyboard = capsuleVisible,
                )
            }
            return
        }
        if (type != AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED) return
        secureCache.remove(displayId)
        ScreenLock.onWindowChanged()
        val mainDisplayId = safeMainDisplay()
        if (displayId == mainDisplayId || rawDisplayId == Display.INVALID_DISPLAY) {
            val eventClass = event.className?.toString()
            updateSystemPromptOnMain(
                mainDisplayId,
                eventPkg = pkg,
                eventClass = eventClass,
            )
        }
        AudioFocusGuard.current?.onWindowShown(pkg, rawDisplayId) { mainDisplayId }
    }

    private fun scheduleMainWindowsRefresh(
        mainDisplayId: Int,
        checkPrompt: Boolean,
        trackKeyboard: Boolean,
    ) {
        val pSeq = if (checkPrompt) promptCheckSeq.incrementAndGet() else -1L
        val kSeq = if (trackKeyboard) keyboardCheckSeq.incrementAndGet() else -1L
        try {
            promptCheckExecutor.execute {
                if (instance !== this) return@execute
                val promptCurrent = checkPrompt && promptCheckSeq.get() == pSeq
                val keyboardCurrent = trackKeyboard && keyboardCheckSeq.get() == kSeq
                if (!promptCurrent && !keyboardCurrent) return@execute
                val windows = windowsOn(mainDisplayId)
                if (promptCurrent && instance === this && promptCheckSeq.get() == pSeq) {
                    hasSystemPromptWindow(mainDisplayId, windows)?.let(::setSystemPromptOnMain)
                }
                if (keyboardCurrent && instance === this && keyboardCheckSeq.get() == kSeq) {
                    trackKeyboard(mainDisplayId, windows)
                }
            }
        } catch (_: Throwable) {
            // 服务销毁中 executor 已关闭，忽略
        }
    }

    private fun updateSystemPromptOnMain(
        mainDisplayId: Int,
        eventPkg: String?,
        eventClass: String?,
    ) {
        val fromEvent =
            (eventPkg != null && eventPkg in SYSTEM_PROMPTS) ||
                (eventClass != null && "grantpermissions" in eventClass.lowercase())
        val seq = promptCheckSeq.incrementAndGet()
        if (fromEvent) {
            setSystemPromptOnMain(true)
            return
        }
        // 空闲且主屏无任何无障碍浮层时，绝不在回调链触发跨进程 window.root IPC
        val hasMainOverlay =
            ZetaRuntime.ifCreated()?.platform?.overlayState?.value?.anyMainOverlayVisible == true ||
                OverlayCaptureRegistry.hasMountedMainOverlays()
        if (!systemPromptState.value && !hasMainOverlay) return
        runCatching {
            promptCheckExecutor.execute {
                if (instance !== this || promptCheckSeq.get() != seq) return@execute
                val active = hasSystemPromptWindow(mainDisplayId) ?: return@execute
                if (instance === this && promptCheckSeq.get() == seq) {
                    setSystemPromptOnMain(active)
                }
            }
        }
    }

    private fun hasSystemPromptWindow(
        displayId: Int,
        windows: List<AccessibilityWindowInfo>? = null,
    ): Boolean? =
        A11yReadExecutor.shared
            .execute(displayId) {
                (windows ?: windowsOn(displayId)).any { window ->
                    window.type == AccessibilityWindowInfo.TYPE_APPLICATION &&
                        runCatching { window.root?.packageName?.toString() }.getOrNull() in
                            SYSTEM_PROMPTS
                }
            }
            .valueOrNull()

    override fun onInterrupt() = Unit

    internal data class SnapshotInputs(
        val appRoots: List<AccessibilityNodeInfo>,
        val topApp: String?,
        val imeShown: Boolean,
    )

    /**
     * 仅调一次 `windowsOn(displayId)` 同时产出 `appRoots`、`topApp` 与 `imeShown`。 由
     * [AndroidScreenObserver.snapshotResult] 在 [A11yReadExecutor] 回调内调用，严禁内部再嵌套调用
     * `A11yReadExecutor.execute(displayId)` 以防单飞自锁。
     */
    internal fun readSnapshotInputs(displayId: Int, screen: Box): SnapshotInputs {
        var windows = windowsOn(displayId)
        var roots = readRootsFromWindows(windows, withOwnOverlays = false)
        if (roots.isEmpty() && runCatching { clearCache() }.getOrDefault(false)) {
            windows = windowsOn(displayId)
            roots = readRootsFromWindows(windows, withOwnOverlays = false)
            if (roots.isNotEmpty()) {
                Log.i("ZetaPhone", "display $displayId: stale window cache cleared")
            }
        }
        val skipped = HashSet<Int>()
        var imeShown = false
        var topWindow: AccessibilityWindowInfo? = null
        for (window in windows) {
            when (window.type) {
                AccessibilityWindowInfo.TYPE_INPUT_METHOD -> {
                    imeShown = true
                    skipped.add(window.id)
                }
                AccessibilityWindowInfo.TYPE_SYSTEM -> {
                    if (boundsOf(window).height() * 10 <= screen.height) {
                        skipped.add(window.id)
                    }
                }
                AccessibilityWindowInfo.TYPE_APPLICATION -> {
                    if (topWindow == null || window.layer > topWindow.layer) {
                        topWindow = window
                    }
                }
            }
        }
        val topApp = topWindow?.let { top ->
            roots.firstOrNull { it.windowId == top.id }?.packageName?.toString()
        }
        return SnapshotInputs(
            appRoots = roots.filterNot { it.windowId in skipped },
            topApp = topApp,
            imeShown = imeShown,
        )
    }

    /**
     * 某块屏幕上各个窗口的根节点，最上层的在前。Zeta 自己的悬浮层不算在内，[withOwnOverlays] 时也算（测试版给设备脚本读控件用， 见
     * core/diag/UiNodes）。
     */
    fun roots(displayId: Int, withOwnOverlays: Boolean = false): List<AccessibilityNodeInfo> =
        A11yReadExecutor.shared
            .execute(displayId) { rootsUnbounded(displayId, withOwnOverlays) }
            .valueOrNull()
            .orEmpty()

    private fun rootsUnbounded(
        displayId: Int,
        withOwnOverlays: Boolean,
    ): List<AccessibilityNodeInfo> {
        readRoots(displayId, withOwnOverlays)
            .takeIf { it.isNotEmpty() }
            ?.let {
                return it
            }
        // 应用在几块屏之间挪过以后，本地的窗口缓存可能还是旧的，读出来一个根节点都没有（系统那边窗口其实在）：
        // 清掉缓存再读一次
        if (!runCatching { clearCache() }.getOrDefault(false)) return emptyList()
        return readRoots(displayId, withOwnOverlays).also {
            if (it.isNotEmpty())
                Log.i("ZetaPhone", "display $displayId: stale window cache cleared")
        }
    }

    /** 丢掉本地的控件缓存，下次读的都是应用那边的最新状态。页面切换、返回的动画只挪窗口，不发内容变化的事件， 缓存里的位置会一直停在动画半路上（实测返回后整列控件偏出屏幕）。 */
    fun dropCache() {
        runCatching { clearCache() }
    }

    /**
     * 轻量检查目标屏聚焦输入框是否为密码框：不依赖软键盘可见态（覆盖后台虚拟屏 `IME_POLICY_HIDE` 与外接键盘）。 先查系统级输入焦点（命中当前屏时零
     * `window.root` IPC）；若全局焦点落在其他屏幕（如后台 `FLAG_OWN_FOCUS` 虚拟屏）或为空，
     * 无论主屏还是后台屏均回退查该屏顶层应用窗的输入焦点，杜绝跨屏焦点盲区。
     */
    internal fun focusedInputIsPassword(
        displayId: Int,
        windows: List<AccessibilityWindowInfo>? = null,
    ): Boolean =
        A11yReadExecutor.shared
            .execute(displayId) {
                focusedInputIsPasswordUnbounded(displayId, windows ?: windowsOn(displayId))
            }
            .valueOrNull() ?: false

    private fun focusedInputIsPasswordUnbounded(
        displayId: Int,
        windows: List<AccessibilityWindowInfo>,
    ): Boolean = runCatching {
        val focused = findFocus(AccessibilityNodeInfo.FOCUS_INPUT)
        if (focused != null && windows.any { it.id == focused.windowId }) {
            return@runCatching focused.isPassword
        }
        val top =
            windows
                .filter { it.type == AccessibilityWindowInfo.TYPE_APPLICATION }
                .maxByOrNull { it.layer }
        val localFocus = top?.root?.findFocus(AccessibilityNodeInfo.FOCUS_INPUT)
        if (localFocus != null) return@runCatching localFocus.isPassword
        false
    }
        .getOrDefault(false)

    /** 复用单次 `windowsOn(displayId)` 同时获取输入法弹出态与密码框焦点态，供 `observeFastVision` 热路径减少 Binder IPC。 */
    internal fun imeAndPasswordState(displayId: Int): Pair<Boolean, Boolean> =
        A11yReadExecutor.shared
            .execute(displayId) {
                val windows = windowsOn(displayId)
                val ime = windows.any { it.type == AccessibilityWindowInfo.TYPE_INPUT_METHOD }
                ime to focusedInputIsPasswordUnbounded(displayId, windows)
            }
            .valueOrNull() ?: (false to false)

    /** 仅允许真正的前台应用窗口更新 `foregroundPackage`，排除输入法、Toast、无障碍浮层及非全屏系统栏/横幅/音量条。 */
    private fun isForegroundWindowEvent(
        event: AccessibilityEvent,
        windows: List<AccessibilityWindowInfo>?,
    ): Boolean {
        if (isNonForegroundWindowClass(event.className?.toString())) return false
        val winId = event.windowId
        if (winId >= 0 && windows != null) {
            val win = windows.firstOrNull { it.id == winId }
            if (win != null) return win.type == AccessibilityWindowInfo.TYPE_APPLICATION
            // 窗口不在本屏窗口栈内（如瞬态 Toast / 系统浮层）时不覆盖前台应用包名
            return false
        }
        // windowId < 0 通常为 Toast 或无窗口通知横幅，不更新前台包名
        return false
    }

    /** 若某块屏上的单点/路径落在主屏后台胶囊区域或正有系统授权弹窗，临时撤除/让开浮层再执行外部输入注入（如 [PrivilegedDaemonClient]）。 */
    internal inline fun <T> clearCapsuleForRegion(
        displayId: Int,
        x1: Int,
        y1: Int,
        x2: Int = x1,
        y2: Int = y1,
        block: () -> T,
    ): T {
        val path =
            Path().apply {
                moveTo(x1.toFloat(), y1.toFloat())
                if (x2 != x1 || y2 != y1) lineTo(x2.toFloat(), y2.toFloat())
            }
        return clearOfCapsule(displayId, path, block)
    }

    /** 某块屏幕最上层的应用窗口属于哪个包（状态栏、输入法这些系统窗口不算）。读不到返回 null。 */
    fun topApp(displayId: Int): String? =
        A11yReadExecutor.shared
            .execute(displayId) {
                val top =
                    windowsOn(displayId)
                        .filter { it.type == AccessibilityWindowInfo.TYPE_APPLICATION }
                        .maxByOrNull { it.layer } ?: return@execute null
                runCatching { top.root?.packageName?.toString() }.getOrNull()
            }
            .valueOrNull()

    /** 重新看一次主屏上的键盘占到哪（写入 `PlatformCoordinator.overlayState.imeTopPx`）。悬浮键盘不贴着屏幕底，不算占地方。 */
    fun trackKeyboard(
        display: Int = OverlayWindow.mainDisplay(this),
        windows: List<AccessibilityWindowInfo>? = null,
    ) {
        if (windows == null) keyboardCheckSeq.incrementAndGet()
        val height = runCatching { displaySize(display)?.y }.getOrNull() ?: return
        val top =
            (windows ?: windowsOn(display))
                .filter { it.type == AccessibilityWindowInfo.TYPE_INPUT_METHOD }
                .map(::boundsOf)
                .firstOrNull { !it.isEmpty && it.bottom >= height - 2 && it.top > height / 5 }
                ?.top
        ZetaRuntime.ifCreated()?.platform?.updateMainImeTop(top)
    }

    /** 某块屏幕上输入法键盘开着没有。 */
    fun imeShown(displayId: Int): Boolean =
        windowsOn(displayId).any { it.type == AccessibilityWindowInfo.TYPE_INPUT_METHOD }

    /** 列控件时要读的窗口的根节点，最上层的在前：输入法键盘（一键一个控件，会挤掉应用的）和贴着屏幕上下边的系统条（状态栏、导航条）不算。 拉下来的通知栏盖住大半个屏，照样读。 */
    internal fun appRoots(displayId: Int, screen: Box): List<AccessibilityNodeInfo> =
        A11yReadExecutor.shared
            .execute(displayId) { readSnapshotInputs(displayId, screen).appRoots }
            .valueOrNull()
            .orEmpty()

    /** ([x], [y]) 这一点上，比窗口 [windowId] 更靠上、会接走触摸的是输入法键盘还是别的应用窗口；Zeta 自己的悬浮层会让开，不算。 */
    internal fun coverOf(displayId: Int, windowId: Int, x: Int, y: Int): Cover? {
        val windows = windowsOn(displayId)
        val own = windows.firstOrNull { it.id == windowId } ?: return null
        val over =
            windows.filter { it.layer > own.layer && boundsOf(it).contains(x, y) }.map { it.type }
        return when {
            AccessibilityWindowInfo.TYPE_APPLICATION in over -> Cover.Window
            AccessibilityWindowInfo.TYPE_INPUT_METHOD in over -> Cover.Keyboard
            else -> null
        }
    }

    private fun windowsOn(displayId: Int): List<AccessibilityWindowInfo> = runCatching {
        windowsOnAllDisplays.get(displayId)
    }
        .getOrNull()
        .orEmpty()

    private fun boundsOf(window: AccessibilityWindowInfo) = Rect().also(window::getBoundsInScreen)

    private fun readRoots(displayId: Int, withOwnOverlays: Boolean): List<AccessibilityNodeInfo> =
        readRootsFromWindows(windowsOn(displayId), withOwnOverlays)

    private fun readRootsFromWindows(
        windows: List<AccessibilityWindowInfo>,
        withOwnOverlays: Boolean,
    ): List<AccessibilityNodeInfo> {
        return windows
            // 键盘排在最后：按文字找控件时先在应用里找，别找到键盘的键上
            .sortedWith(
                compareBy<AccessibilityWindowInfo> {
                        it.type == AccessibilityWindowInfo.TYPE_INPUT_METHOD
                    }
                    .thenByDescending { it.layer },
            )
            .mapNotNull { window ->
                val root = runCatching { window.root }.getOrNull() ?: return@mapNotNull null
                root.takeUnless {
                    !withOwnOverlays &&
                        window.type == AccessibilityWindowInfo.TYPE_ACCESSIBILITY_OVERLAY &&
                        root.packageName?.toString() == packageName
                }
            }
    }

    /**
     * 沿 [path] 做一次手势，等它做完。返回是否完成。[pressMs] 大于 0 时先在起点按住不动这么久再走（拖动：按住拿起，再挪过去）。 [holdMs] 大于 0
     * 时，走到终点后按住不动这么久再抬起：列表就不会按抬手时的速度甩出惯性，滚动的距离和手指走的一样。 几段接成不抬手的一笔（continueStroke），一段一段派发。
     */
    fun gesture(
        displayId: Int,
        path: Path,
        durationMs: Long,
        holdMs: Long = 0,
        pressMs: Long = 0,
    ): Boolean =
        gestureOutcome(displayId, path, durationMs, holdMs, pressMs) == GestureOutcome.COMPLETED

    /** 执行无障碍手势并区分“未受理/构图失败（可安全回退）”与“已派发后取消/超时（禁盲重发）”。 */
    internal fun gestureOutcome(
        displayId: Int,
        path: Path,
        durationMs: Long,
        holdMs: Long = 0,
        pressMs: Long = 0,
    ): GestureOutcome {
        val duration = durationMs.coerceAtLeast(1)
        val parts = buildList {
            if (pressMs > 0) add(still(path, atEnd = false) to pressMs)
            add(path to duration)
            if (holdMs > 0) add(still(path, atEnd = true) to holdMs)
        }
        // 路径越界、时长超限时系统直接抛异常：尚未派发，调用方可安全改用 input 命令
        val descriptions = runCatching {
            chained(displayId, parts)
        }
            .getOrElse {
                return GestureOutcome.REJECTED_NOT_DISPATCHED
            }
        return clearOfCapsule(displayId, path) {
            for (i in descriptions.indices) {
                val seg = dispatchAndWaitOutcome(descriptions[i], parts[i].second)
                if (seg != GestureOutcome.COMPLETED) {
                    Log.w(
                        "ZetaPhone",
                        "display $displayId: gesture part ${i + 1}/${parts.size} $seg",
                    )
                    // 仅首段未受理才属于未派发；后续分段取消说明前面已触摸过屏幕，禁止盲重发
                    return@clearOfCapsule if (
                        i == 0 && seg == GestureOutcome.REJECTED_NOT_DISPATCHED
                    )
                        GestureOutcome.REJECTED_NOT_DISPATCHED
                    else GestureOutcome.CANCELLED
                }
            }
            GestureOutcome.COMPLETED
        }
    }

    /**
     * 在 ([x], [y]) 连点几下（双击）：[starts] 是每一下从手势开始算起什么时候按下，每下按 [tapMs]。几下放在同一个手势里，
     * 节奏由系统按时间表注入，不受派发快慢的影响。返回是否完成。
     */
    fun taps(displayId: Int, x: Int, y: Int, starts: List<Long>, tapMs: Long): Boolean {
        val point = Path().apply { moveTo(x.toFloat(), y.toFloat()) }
        val total = (starts.maxOrNull() ?: 0L) + tapMs
        val description = runCatching {
            GestureDescription.Builder()
                .setDisplayId(displayId)
                .apply {
                    for (start in starts) addStroke(
                        GestureDescription.StrokeDescription(point, start, tapMs),
                    )
                }
                .build()
        }
            .getOrElse {
                return false
            }
        return clearOfCapsule(displayId, point) { dispatchAndWait(description, total) }
    }

    /** 主屏存在系统授权/安装弹窗时强制撤除无障碍浮层并短暂等待生效，避免 Android 防遮挡吞掉触摸。 */
    internal fun ensureSystemPromptCleared(displayId: Int) {
        if (displayId != safeMainDisplay() || Looper.myLooper() == Looper.getMainLooper()) return
        val promptBlocking = systemPromptState.value || hasSystemPromptWindow(displayId) == true
        if (promptBlocking) {
            val hadOverlays =
                ZetaRuntime.ifCreated()?.platform?.overlayState?.value?.anyMainOverlayVisible ==
                    true || OverlayCaptureRegistry.hasMountedMainOverlays()
            setSystemPromptOnMain(true)
            if (hadOverlays) Thread.sleep(100)
        }
    }

    private inline fun <T> clearOfCapsule(
        displayId: Int,
        path: Path,
        block: () -> T,
    ): T {
        ensureSystemPromptCleared(displayId)
        val onMain = displayId == safeMainDisplay()
        val clear = onMain && Looper.myLooper() != Looper.getMainLooper() && crossesCapsule(path)
        val wait = if (clear) holdCapsule() else 0L
        try {
            if (wait > 0) Thread.sleep(wait)
            return block()
        } finally {
            if (clear) releaseCapsule(RESTORE_AFTER_GESTURE_MS)
        }
    }

    /**
     * 在 [path] 的起点（或 [atEnd] 时终点）按住不动的一段。只有一个点的笔画系统按下后马上就报做完了，按不住（实测拖动时 按住 1500 毫秒，220
     * 毫秒后就开始挪）：所以来回挪 1 像素再回原处，远小于触摸的容差，应用看来是按着没动，整段时长都按着。
     */
    private fun still(path: Path, atEnd: Boolean): Path {
        val point = FloatArray(2)
        PathMeasure(path, false).run { getPosTan(if (atEnd) length else 0f, point, null) }
        val (x, y) = point
        val nudge = if (x >= 1f) -1f else 1f
        return Path().apply {
            moveTo(x, y)
            lineTo(x + nudge, y)
            lineTo(x, y)
        }
    }

    private fun chained(displayId: Int, parts: List<Pair<Path, Long>>): List<GestureDescription> {
        var stroke: GestureDescription.StrokeDescription? = null
        return parts.mapIndexed { i, (part, ms) ->
            val more = i < parts.lastIndex
            val next =
                stroke?.continueStroke(part, 0, ms, more)
                    ?: GestureDescription.StrokeDescription(part, 0, ms, more)
            stroke = next
            GestureDescription.Builder().setDisplayId(displayId).addStroke(next).build()
        }
    }

    private fun dispatchAndWait(description: GestureDescription, durationMs: Long): Boolean =
        dispatchAndWaitOutcome(description, durationMs) == GestureOutcome.COMPLETED

    private fun dispatchAndWaitOutcome(
        description: GestureDescription,
        durationMs: Long,
    ): GestureOutcome {
        val done = CountDownLatch(1)
        var completed = false
        val accepted = runCatching {
            dispatchGesture(
                description,
                object : GestureResultCallback() {
                    override fun onCompleted(gestureDescription: GestureDescription?) {
                        completed = true
                        done.countDown()
                    }

                    override fun onCancelled(gestureDescription: GestureDescription?) =
                        done.countDown()
                },
                main,
            )
        }
            .getOrDefault(false)
        if (!accepted) return GestureOutcome.REJECTED_NOT_DISPATCHED
        done.await(durationMs + 3000, TimeUnit.MILLISECONDS)
        return if (completed) GestureOutcome.COMPLETED else GestureOutcome.CANCELLED
    }

    private fun crossesCapsule(path: Path): Boolean {
        val capsule =
            ZetaRuntime.ifCreated()?.platform?.overlayState?.value?.capsuleBounds ?: return false
        val margin = CLEARANCE_MARGIN_DP * resources.displayMetrics.density
        val area = RectF(capsule).apply { inset(-margin, -margin) }
        val measure = PathMeasure(path, false)
        val step = 8f * resources.displayMetrics.density
        val point = FloatArray(2)
        var sampled = false
        do {
            val length = measure.length
            var distance = 0f
            while (true) {
                if (measure.getPosTan(distance.coerceAtMost(length), point, null)) {
                    sampled = true
                    if (area.contains(point[0], point[1])) return true
                }
                if (distance >= length) break
                distance += step
            }
        } while (measure.nextContour())
        if (sampled) return false
        // 点按只有一个 moveTo，量不出长度：按路径的外框算
        val bounds = RectF().also { path.computeBounds(it, true) }
        return bounds.left <= area.right &&
            area.left <= bounds.right &&
            bounds.top <= area.bottom &&
            area.top <= bounds.bottom
    }

    private val yieldLock = Any()
    private var yieldHolds = 0
    private var yieldedAt = 0L
    private val restoreCapsule = Runnable {
        synchronized(yieldLock) {
            if (yieldHolds == 0) ZetaRuntime.ifCreated()?.platform?.setGestureYielded(false)
        }
    }

    private fun holdCapsule(): Long =
        synchronized(yieldLock) {
            main.removeCallbacks(restoreCapsule)
            yieldHolds++
            val now = SystemClock.uptimeMillis()
            val platform = ZetaRuntime.ifCreated()?.platform
            if (platform != null && !platform.overlayState.value.gestureYielded) {
                platform.setGestureYielded(true)
                yieldedAt = now
            }
            (yieldedAt + YIELD_ANIMATION_MS - now).coerceAtLeast(0L)
        }

    private fun releaseCapsule(delayMs: Long) =
        synchronized(yieldLock) {
            yieldHolds = (yieldHolds - 1).coerceAtLeast(0)
            if (yieldHolds == 0) {
                main.removeCallbacks(restoreCapsule)
                main.postDelayed(restoreCapsule, delayMs)
            }
        }

    /** 截屏的结果：图，或者因为最上面是安全窗口（应用不许截屏）而没有图。 */
    internal class Capture(val bitmap: Bitmap?, val secure: Boolean = false)

    fun screenshot(displayId: Int): Bitmap? = capture(displayId).bitmap

    /**
     * 截一张屏，不含 Zeta 自己的悬浮层（胶囊、边缘光、触摸指示），代理看到的只有屏幕上的应用本身。最上面是安全窗口时不截，告诉调用方。
     *
     * 屏上有我们的悬浮层时，逐个窗口截（takeScreenshotOfWindow，Android 14 起），跳过自己的浮层再按层级拼起来；
     * 没有时直接整屏截。逐窗口拼不出来时，先请悬浮层都让开再整屏截。 系统限制两次截图的间隔，太快会失败一次，所以失败后稍等再试。
     */
    internal fun capture(displayId: Int): Capture {
        var overlaid = false
        for (attempt in 0 until 3) {
            if (attempt > 0) Thread.sleep(250)
            val windows = windowsOn(displayId)
            if (!overlaysShown(displayId, windows)) {
                if (secureOnTopCached(displayId, windows)) return Capture(null, secure = true)
                when (val shot = displayShot(displayId)) {
                    is DisplayShotAttempt.Ok -> return Capture(shot.value)
                    is DisplayShotAttempt.Failed -> {
                        Log.w(
                            "ZetaPhone",
                            "display $displayId: takeScreenshot failed errorCode=${shot.errorCode} timedOut=${shot.timedOut}",
                        )
                        if (!shouldRetryDisplayShot(shot)) return Capture(null)
                    }
                }
                continue
            }
            overlaid = true
            val shot = compositeShot(displayId, windows)
            if (shot.bitmap != null || shot.secure) return Capture(shot.bitmap, shot.secure)
            if (!shot.retry) break
        }
        if (!overlaid) return Capture(null)
        // 兜底：浮层置 alpha=0f 并等待 2 个 VSYNC 后整屏直截，finally 必还原 alpha=1f
        return withOverlaysHidden(displayId) {
            Capture(
                displayShotWithRetry(
                    maxAttempts = 2,
                    retryDelayMs = DISPLAY_SHOT_RETRY_MS,
                    sleep = { ms -> Thread.sleep(ms) },
                    attemptShot = { displayShot(displayId) },
                ),
            )
        }
    }

    private data class SecureCacheKey(
        val displayId: Int,
        val windowId: Int,
        val layer: Int,
        val pkg: String?,
    )

    private data class SecureCacheEntry(
        val key: SecureCacheKey,
        val secure: Boolean,
        val atMs: Long,
    )

    private val secureCache = java.util.concurrent.ConcurrentHashMap<Int, SecureCacheEntry>()

    /** 短 TTL 顶层窗口安全检查：仅防 400ms 内连续重复探针，窗口事件实时失效，并限制缓存大小避免虚拟屏递增泄漏。 */
    internal fun secureOnTopCached(
        displayId: Int,
        windows: List<AccessibilityWindowInfo> = windowsOn(displayId),
    ): Boolean {
        val top =
            windows
                .filter { it.type == AccessibilityWindowInfo.TYPE_APPLICATION }
                .maxByOrNull { it.layer } ?: return false
        val pkg = UiSettleTracker.foregroundPackage(displayId)
        val key = SecureCacheKey(displayId, top.id, top.layer, pkg)
        val now = SystemClock.uptimeMillis()
        val cached = secureCache[displayId]
        if (cached != null && cached.key == key && now - cached.atMs < SECURE_CACHE_TTL_MS) {
            return cached.secure
        }
        val probed = probeWindowSecure(top.id)
        if (probed != null) {
            if (
                secureCache.size >= SECURE_CACHE_MAX_ENTRIES && !secureCache.containsKey(displayId)
            ) {
                secureCache.clear()
            }
            secureCache[displayId] = SecureCacheEntry(key, probed, now)
            return probed
        }
        // 限流或超时未拿到确凿结果时不写入负缓存，若同窗曾确认为安全窗口则保守延续 true
        return cached?.takeIf { it.key == key }?.secure ?: false
    }

    /** 某块屏最上层的应用窗口不许截屏（FLAG_SECURE）。窗口的标记读不到，截一次看系统给的错误；问不出来当作不是。 */
    internal fun secureOnTop(
        displayId: Int,
        windows: List<AccessibilityWindowInfo> = windowsOn(displayId),
    ): Boolean {
        val top =
            windows
                .filter { it.type == AccessibilityWindowInfo.TYPE_APPLICATION }
                .maxByOrNull { it.layer } ?: return false
        return probeWindowSecure(top.id) == true
    }

    /** 探测单窗是否带 FLAG_SECURE；明确成功/安全错误分别返回 false/true，遇限流短等重试一次，仍超时返回 null。 */
    private fun probeWindowSecure(windowId: Int): Boolean? {
        for (attempt in 0 until 2) {
            val done = CountDownLatch(1)
            val result = AtomicReference<Boolean?>(null)
            val errCode = AtomicInteger(0)
            runCatching {
                takeScreenshotOfWindow(
                    windowId,
                    executor,
                    object : TakeScreenshotCallback {
                        override fun onSuccess(resultShot: ScreenshotResult) {
                            resultShot.hardwareBuffer.close()
                            result.set(false)
                            done.countDown()
                        }

                        override fun onFailure(errorCode: Int) {
                            errCode.set(errorCode)
                            if (errorCode == ERROR_TAKE_SCREENSHOT_SECURE_WINDOW) {
                                result.set(true)
                            }
                            done.countDown()
                        }
                    },
                )
            }
                .onFailure { done.countDown() }
            done.await(1, TimeUnit.SECONDS)
            result.get()?.let {
                return it
            }
            if (attempt == 0 && errCode.get() == ERROR_TAKE_SCREENSHOT_INTERVAL_TIME_SHORT) {
                Thread.sleep(150)
                continue
            }
            return null
        }
        return null
    }

    /** 整屏截图之前：若目标屏有已挂载浮层，置 `alpha = 0f` 并等待 2 个 VSYNC；[block] 结束后必还原 `alpha = 1f`。在后台线程上调用。 */
    fun <T> withOverlaysHidden(block: () -> T): T = withOverlaysHidden(safeMainDisplay(), block)

    internal fun <T> withOverlaysHidden(displayId: Int, block: () -> T): T =
        OverlayCaptureRegistry.withOverlaysHiddenForCapture(displayId = displayId, block = block)

    private fun overlaysShown(displayId: Int, windows: List<AccessibilityWindowInfo>): Boolean {
        if (OverlayCaptureRegistry.hasMountedOverlays(displayId)) return true
        if (
            displayId == OverlayWindow.mainDisplay(this) &&
                ZetaRuntime.ifCreated()?.platform?.overlayState?.value?.capsuleBounds != null
        )
            return true
        val overlayWindows = windows.filter {
            it.type == AccessibilityWindowInfo.TYPE_ACCESSIBILITY_OVERLAY
        }
        if (overlayWindows.isEmpty()) return false
        return A11yReadExecutor.shared
            .execute(displayId) {
                overlayWindows.any { isOwnOverlay(it, runCatching { it.root }.getOrNull()) }
            }
            .valueOrNull() ?: false
    }

    /** Zeta 自己的无障碍浮层。别的无障碍服务的浮层照样截进去：它们真的挡在屏幕上、会接住触摸，代理得看到。读不到内容的无障碍浮层也当作自己的（它在控件列表里同样是空的）。 */
    private fun isOwnOverlay(
        window: AccessibilityWindowInfo,
        root: AccessibilityNodeInfo?,
    ): Boolean {
        if (window.type != AccessibilityWindowInfo.TYPE_ACCESSIBILITY_OVERLAY) return false
        val owner = root?.packageName?.toString()
        return owner == null || owner == packageName
    }

    private class Shot(val bitmap: Bitmap?, val retry: Boolean, val secure: Boolean = false)

    /** 要截的一个窗口。[frame] 是窗口内容在屏上的位置（根节点的范围），[bounds] 是无障碍报的（触摸）范围。 */
    private class Target(val id: Int, val frame: Rect, val bounds: Rect, val critical: Boolean)

    private fun compositeShot(displayId: Int, windows: List<AccessibilityWindowInfo>): Shot {
        // 别的进程建的虚拟屏应用自己查不到尺寸：按各窗口的范围估
        val size =
            displaySize(displayId)
                ?: windows
                    .fold(Rect()) { all, window ->
                        all.apply { union(Rect().also(window::getBoundsInScreen)) }
                    }
                    .takeUnless { it.isEmpty || it.right > 8192 || it.bottom > 8192 }
                    ?.let { Point(it.right, it.bottom) }
                ?: return Shot(null, retry = false)
        val screen = Rect(0, 0, size.x, size.y)
        val kept =
            A11yReadExecutor.shared
                .execute(displayId) {
                    windows
                        .mapNotNull { window ->
                            val root = runCatching { window.root }.getOrNull()
                            if (isOwnOverlay(window, root)) return@mapNotNull null
                            val bounds = Rect().also(window::getBoundsInScreen)
                            if (bounds.isEmpty || !Rect.intersects(bounds, screen)) {
                                return@mapNotNull null
                            }
                            window to Pair(root, bounds)
                        }
                        .sortedBy { (window, _) -> window.layer }
                }
                .valueOrNull() ?: return Shot(null, retry = false)
        if (kept.isEmpty()) return Shot(null, retry = true)
        // 最上层的应用窗口和焦点 / 活动窗口是画面的主体，截不到就不拼，免得给代理一张缺了主体的图
        val topApp =
            kept
                .lastOrNull { (window, _) ->
                    window.type == AccessibilityWindowInfo.TYPE_APPLICATION
                }
                ?.first ?: kept.last().first
        val targets = kept.map { (window, info) ->
            val (root, bounds) = info
            val frame =
                root?.let { Rect().also(it::getBoundsInScreen) }?.takeUnless { it.isEmpty }
                    ?: bounds
            Target(
                window.id,
                frame,
                bounds,
                critical = window === topApp || window.isActive || window.isFocused,
            )
        }

        val bitmapLock = Any()
        var open = true
        val bitmaps = HashMap<Int, Bitmap>()
        val failures = ConcurrentHashMap<Int, Int>()
        val criticalCount = targets.count { it.critical }
        val criticalDone = CountDownLatch(criticalCount)
        val done = CountDownLatch(targets.size)
        fun markDone(target: Target) {
            if (target.critical) criticalDone.countDown()
            done.countDown()
        }
        try {
            for (target in targets) {
                runCatching {
                    takeScreenshotOfWindow(
                        target.id,
                        executor,
                        object : TakeScreenshotCallback {
                            override fun onSuccess(result: ScreenshotResult) {
                                val bitmap = runCatching { softwareCopy(result) }.getOrNull()
                                if (bitmap == null) {
                                    failures[target.id] = ERROR_TAKE_SCREENSHOT_INTERNAL_ERROR
                                } else {
                                    val accepted =
                                        synchronized(bitmapLock) {
                                            if (open) {
                                                bitmaps[target.id] = bitmap
                                                true
                                            } else {
                                                false
                                            }
                                        }
                                    if (!accepted) bitmap.recycle()
                                }
                                markDone(target)
                            }

                            override fun onFailure(errorCode: Int) {
                                failures[target.id] = errorCode
                                markDone(target)
                            }
                        },
                    )
                }
                    .onFailure {
                        failures[target.id] = ERROR_TAKE_SCREENSHOT_INTERNAL_ERROR
                        markDone(target)
                    }
            }
            // 主应用等关键窗口就绪后仅给非关键系统栏（状态栏/导航栏）150ms 宽限，避免单个系统窗口无回调拖满 3 秒
            val criticalOk =
                if (criticalCount > 0) criticalDone.await(1500, TimeUnit.MILLISECONDS) else true
            val finished = if (criticalOk) done.await(150, TimeUnit.MILLISECONDS) else false
            val captured =
                synchronized(bitmapLock) {
                    open = false
                    HashMap(bitmaps)
                }
            // 画面的主体不许截屏：不截。别的安全窗口（FLAG_SECURE）在整屏截图里也是黑的，涂黑即可，不算缺
            if (failures[topApp.id] == ERROR_TAKE_SCREENSHOT_SECURE_WINDOW)
                return Shot(null, retry = false, secure = true)
            val missing = targets.filter {
                !captured.containsKey(it.id) &&
                    failures[it.id] != ERROR_TAKE_SCREENSHOT_SECURE_WINDOW
            }
            if (missing.any { it.critical }) {
                val retry =
                    !criticalOk ||
                        !finished ||
                        failures.values.any { it == ERROR_TAKE_SCREENSHOT_INTERVAL_TIME_SHORT }
                return Shot(null, retry)
            }
            return Shot(merge(size, targets, captured), retry = true)
        } finally {
            val toRecycle =
                synchronized(bitmapLock) {
                    open = false
                    bitmaps.values.toList().also { bitmaps.clear() }
                }
            toRecycle.forEach { it.recycle() }
        }
    }

    private fun merge(size: Point, targets: List<Target>, bitmaps: Map<Int, Bitmap>): Bitmap? =
        runCatching {
            val output = Bitmap.createBitmap(size.x, size.y, Bitmap.Config.ARGB_8888)
            val canvas = Canvas(output)
            canvas.drawColor(Color.BLACK)
            val paint = Paint(Paint.FILTER_BITMAP_FLAG)
            val black = Paint().apply { color = Color.BLACK }
            for (target in targets) {
                val bitmap = bitmaps[target.id]
                if (bitmap == null) {
                    // 截不到的窗口涂黑，不能把被它挡住的下层露给代理
                    canvas.drawRect(target.bounds, black)
                    continue
                }
                canvas.drawBitmap(bitmap, null, placement(bitmap, target.frame), paint)
            }
            output
        }
        .getOrNull()

    /**
     * 窗口截图在屏上的位置。截到的是窗口整个图层，可能比无障碍报的触摸范围大（输入法、带阴影的对话框）， 所以按窗口内容的位置摆：一样大就原样放；四周大出一圈相同的边（阴影留的 surface
     * inset）就居中放； 都不是（应用在兼容缩放下运行）才缩放进窗口范围。
     */
    private fun placement(bitmap: Bitmap, frame: Rect): Rect {
        val extraX = bitmap.width - frame.width()
        val extraY = bitmap.height - frame.height()
        return when {
            abs(extraX) <= 2 && abs(extraY) <= 2 ->
                Rect(frame.left, frame.top, frame.left + bitmap.width, frame.top + bitmap.height)
            extraX > 0 && extraY > 0 && abs(extraX - extraY) <= 2 -> {
                val left = frame.left - extraX / 2
                val top = frame.top - extraY / 2
                Rect(left, top, left + bitmap.width, top + bitmap.height)
            }
            else -> frame
        }
    }

    private fun displaySize(displayId: Int): Point? {
        val display =
            getSystemService(DisplayManager::class.java)?.getDisplay(displayId) ?: return null
        val size = Point()
        @Suppress("DEPRECATION") display.getRealSize(size)
        return size.takeIf { it.x > 0 && it.y > 0 }
    }

    private fun displayShot(displayId: Int): DisplayShotAttempt<Bitmap> {
        val done = CountDownLatch(1)
        val bitmapLock = Any()
        var open = true
        var bitmap: Bitmap? = null
        val failureRef = AtomicReference<DisplayShotAttempt.Failed?>(null)
        fun takeAndClose(): Bitmap? =
            synchronized(bitmapLock) {
                open = false
                bitmap.also { bitmap = null }
            }
        runCatching {
            takeScreenshot(
                displayId,
                executor,
                object : TakeScreenshotCallback {
                    override fun onSuccess(result: ScreenshotResult) {
                        val bmp = runCatching { softwareCopy(result) }.getOrNull()
                        if (bmp != null) {
                            val accepted =
                                synchronized(bitmapLock) {
                                    if (open) {
                                        bitmap = bmp
                                        true
                                    } else {
                                        false
                                    }
                                }
                            if (!accepted) bmp.recycle()
                        } else {
                            failureRef.compareAndSet(
                                null,
                                DisplayShotAttempt.Failed(ERROR_TAKE_SCREENSHOT_INTERNAL_ERROR),
                            )
                        }
                        done.countDown()
                    }

                    override fun onFailure(errorCode: Int) {
                        failureRef.compareAndSet(null, DisplayShotAttempt.Failed(errorCode))
                        done.countDown()
                    }
                },
            )
        }
            .onFailure {
                failureRef.compareAndSet(
                    null,
                    DisplayShotAttempt.Failed(ERROR_TAKE_SCREENSHOT_INTERNAL_ERROR),
                )
                done.countDown()
            }
        val completed =
            try {
                done.await(5, TimeUnit.SECONDS)
            } catch (e: InterruptedException) {
                takeAndClose()?.recycle()
                throw e
            }
        val bmp = takeAndClose()
        if (bmp != null) return DisplayShotAttempt.Ok(bmp)
        return failureRef.get()
            ?: DisplayShotAttempt.Failed(
                errorCode = null,
                timedOut = !completed,
            )
    }

    /** 系统给的是硬件缓冲区：拷成普通位图（才能缩放、编码、往画布上画），缓冲区随即关掉。 */
    private fun softwareCopy(result: ScreenshotResult): Bitmap? =
        result.hardwareBuffer.use { buffer ->
            val wrapped = Bitmap.wrapHardwareBuffer(buffer, result.colorSpace) ?: return@use null
            try {
                wrapped.copy(Bitmap.Config.ARGB_8888, false)
            } finally {
                wrapped.recycle()
            }
        }

    companion object {
        /** 服务连上时就是它自己；没开或被系统断开时是 null。 */
        @Volatile
        var instance: ZetaAccessibilityService? = null
            private set

        private val systemPromptState = MutableStateFlow(false)

        /** 主屏最上层正展示系统授权/安装弹窗（如 GrantPermissionsActivity）：无障碍浮层须立刻撤窗，避免触发 Android 防遮挡吞点击。 */
        internal val systemPromptOnMain: StateFlow<Boolean>
            get() = systemPromptState

        private val attachWhenRuntimeCreated: (ZetaRuntime) -> Unit = {
            instance?.attachOverlays()
        }

        private const val CLEARANCE_MARGIN_DP = 12f

        private const val YIELD_ANIMATION_MS = 180L

        private const val RESTORE_AFTER_GESTURE_MS = 900L

        private const val SECURE_CACHE_TTL_MS = 400L

        private const val SECURE_CACHE_MAX_ENTRIES = 8
    }
}

internal const val DISPLAY_SHOT_RETRY_MS = 450L

/** 整屏无障碍截屏单次结果：保留系统 `TakeScreenshotCallback.onFailure(errorCode)` 精确错误码。 */
internal sealed interface DisplayShotAttempt<out T> {
    data class Ok<T>(val value: T) : DisplayShotAttempt<T>

    data class Failed(val errorCode: Int?, val timedOut: Boolean = false) :
        DisplayShotAttempt<Nothing>
}

/** 仅当系统报间隔过短限流错误时才短等重试；其余错误码/超时一律立即中止盲睡重试。 */
internal fun shouldRetryDisplayShot(result: DisplayShotAttempt<*>): Boolean =
    result is DisplayShotAttempt.Failed &&
        result.errorCode == AccessibilityService.ERROR_TAKE_SCREENSHOT_INTERVAL_TIME_SHORT

internal inline fun <T> displayShotWithRetry(
    maxAttempts: Int = 2,
    retryDelayMs: Long = DISPLAY_SHOT_RETRY_MS,
    sleep: (Long) -> Unit,
    attemptShot: () -> DisplayShotAttempt<T>,
): T? {
    for (attempt in 0 until maxAttempts) {
        when (val result = attemptShot()) {
            is DisplayShotAttempt.Ok -> return result.value
            is DisplayShotAttempt.Failed -> {
                if (attempt + 1 >= maxAttempts || !shouldRetryDisplayShot(result)) {
                    return null
                }
                sleep(retryDelayMs)
            }
        }
    }
    return null
}

private fun isNonForegroundWindowClass(className: String?): Boolean {
    val cls = className.orEmpty()
    return "InputMethod" in cls ||
        "SoftInputWindow" in cls ||
        "Toast" in cls ||
        "VolumeDialog" in cls
}

/** 主线程 `TYPE_WINDOW_STATE_CHANGED` 减频判定：同包切窗、无窗口 ID 或已知非应用窗口跳过 `windowsOn()` 同步 IPC。 */
internal fun shouldQueryWindowsForForeground(
    eventType: Int,
    windowId: Int,
    packageName: String?,
    className: String?,
    currentForegroundPackage: String?,
): Boolean {
    if (eventType != AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED) return false
    if (windowId < 0 || packageName.isNullOrEmpty()) return false
    if (packageName == currentForegroundPackage) return false
    return !isNonForegroundWindowClass(className)
}

/** 仅当主屏确有浮层/弹窗需求且事件落在主屏（或未知屏）时才触发主屏窗口刷新。 */
internal fun shouldHandleMainWindowsChanged(
    eventDisplayId: Int,
    rawDisplayId: Int,
    mainDisplayId: Int,
    needsMainWindows: Boolean,
): Boolean =
    needsMainWindows && (eventDisplayId == mainDisplayId || rawDisplayId == Display.INVALID_DISPLAY)
