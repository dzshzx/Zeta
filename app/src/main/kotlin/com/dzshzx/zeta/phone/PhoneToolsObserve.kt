package com.dzshzx.zeta.phone

import android.app.KeyguardManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.hardware.display.DisplayManager
import android.os.PowerManager
import android.util.Base64
import android.util.DisplayMetrics
import android.view.Display
import android.view.accessibility.AccessibilityNodeInfo
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.PhoneTools.Companion.clip
import com.dzshzx.zeta.phone.PhoneTools.Screen
import com.dzshzx.zeta.phone.tools.ClipboardTools
import com.dzshzx.zeta.phone.tools.toolFailure
import com.dzshzx.zeta.phone.tools.toolText
import java.io.ByteArrayOutputStream
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

internal class ScreenSnapshot(
    val found: List<PhoneTools.Seen>,
    val lines: List<String>,
    val truncated: Boolean = false,
    val packageName: String? = null,
    val topApp: String? = null,
    val imeShown: Boolean = false,
) {
    /** 读不出有用的东西：一行都没有，或者只有一两个没有字的壳（游戏、视频、自绘的界面）。 */
    val blank: Boolean
        get() = lines.isEmpty() || (found.size <= 2 && lines.none { '"' in it })
}

/** 某个位置上盖着控件的东西。 */
internal enum class Cover {
    Keyboard,
    Window,
}

internal interface ScreenObserver {
    /** 读某块屏的物理尺寸；查不到（例如他进程虚拟屏）返回 null，调用方再问 `wm size`。 */
    fun displaySize(displayId: Int): Screen?

    /** 读某块屏当前的无障碍控件快照；无障碍服务没开返回 null。 */
    fun snapshot(displayId: Int, screen: Screen, maxNodes: Int): ScreenSnapshot?

    /** 读某块屏当前的无障碍控件快照（三态：就绪 / 服务未开启 / 超时降级）。 */
    fun snapshotResult(displayId: Int, screen: Screen, maxNodes: Int): SnapshotResult =
        snapshot(displayId, screen, maxNodes)?.let(SnapshotResult::Ready)
            ?: SnapshotResult.ServiceOff

    /** 用已采好的最新窗口根节点直接构建快照，避免滚动后重复 `dropCache()` 与全树遍历。 */
    fun snapshotFromRoots(
        displayId: Int,
        screen: Screen,
        maxNodes: Int,
        roots: List<AccessibilityNodeInfo>,
    ): ScreenSnapshot? = null

    /** 读某块屏当前的无障碍窗口根节点；无障碍服务没开返回 null。 */
    fun roots(
        displayId: Int,
        dropCache: Boolean = true,
        enableIfOff: Boolean = false,
    ): List<AccessibilityNodeInfo>?

    /** [displayId] 上 ([x], [y]) 这一点，比窗口 [windowId] 更靠上的是什么；没被盖住为 null。 */
    fun cover(displayId: Int, windowId: Int, x: Int, y: Int): Cover? = null

    /** 主屏现在锁着。 */
    fun locked(displayId: Int): Boolean = false

    /** 设备处于凭证锁屏状态（`KeyguardManager.isDeviceLocked`，此时系统禁止所有屏幕读取剪贴板）。 */
    fun deviceLocked(): Boolean = false

    /** 该屏幕上软键盘（输入法）当前是否已弹出。 */
    fun imeShown(displayId: Int): Boolean = false

    /**
     * 写入剪贴板文字（供 `type_text` 无法直接 `ACTION_SET_TEXT` 的中文/非 ASCII 退路使用；`sensitive` 为 true 时附带
     * `EXTRA_IS_SENSITIVE`）。
     */
    fun writeClipboard(text: String, sensitive: Boolean = false): Boolean = false

    /** 查某块屏最前面的应用（返回 null 时由调用方回退 `am stack list`）。 */
    fun foregroundApp(displayId: Int): String? = null

    /** 按应用名或包名匹配可启动的桌面应用。 */
    fun matchApps(query: String): List<InstalledApps.Launcher> = emptyList()

    /** 系统默认桌面的包名，问不到为 null。 */
    fun homePackage(): String? = null

    /** 包名换应用名。 */
    fun appLabel(packageName: String): String = packageName

    /** 测试可覆写的截屏直出（base64 JPEG）；默认 null 走真实截屏链路。 */
    fun captureBase64(displayId: Int, screen: Screen): String? = null

    /** 测试可覆写的 8×16 视觉亮度网格（配合 [captureBase64] 验证画面变化检测）。 */
    fun captureVisionGrid(displayId: Int, screen: Screen): ByteArray? = null

    /** 该屏幕上当前焦点的输入框是否为密码框（供 `type_text` 盲输退路打上 `SECRET_TYPED_MARK` 与敏感剪贴板清理）。 */
    fun typingPassword(displayId: Int): Boolean = false
}

internal class AndroidScreenObserver(private val context: Context) : ScreenObserver {
    private fun service(enableIfOff: Boolean): ZetaAccessibilityService? {
        ZetaAccessibilityService.instance?.let {
            return it
        }
        if (!enableIfOff || !AccessibilityGuard.enable(context)) return null
        return ZetaAccessibilityService.instance
    }

    override fun displaySize(displayId: Int): Screen? {
        val manager = context.getSystemService(DisplayManager::class.java) ?: return null
        val display = manager.getDisplay(displayId) ?: return null
        val metrics = DisplayMetrics()
        @Suppress("DEPRECATION") display.getRealMetrics(metrics)
        return if (metrics.widthPixels > 0) Screen(metrics.widthPixels, metrics.heightPixels)
        else null
    }

    override fun snapshot(displayId: Int, screen: Screen, maxNodes: Int): ScreenSnapshot? =
        (snapshotResult(displayId, screen, maxNodes) as? SnapshotResult.Ready)?.snapshot

    override fun snapshotResult(displayId: Int, screen: Screen, maxNodes: Int): SnapshotResult {
        val service = service(enableIfOff = true) ?: return SnapshotResult.ServiceOff
        val result =
            A11yReadExecutor.shared.readSnapshot(
                displayId = displayId,
                serviceAvailable = true,
                imeShownOnTimeout = {
                    displayId == Display.DEFAULT_DISPLAY &&
                        ZetaRuntime.ifCreated()?.platform?.overlayState?.value?.imeTopPx != null
                },
                topPkgOnTimeout = { UiSettleTracker.foregroundPackage(displayId) },
            ) {
                readSnapshotWith(service, displayId, screen, maxNodes)
            }
        if (Thread.currentThread().isInterrupted) {
            throw PhoneTools.RequestCancelledException(
                PhoneBridge.currentCancelReason() ?: "请求已中断",
            )
        }
        return result
    }

    override fun snapshotFromRoots(
        displayId: Int,
        screen: Screen,
        maxNodes: Int,
        roots: List<AccessibilityNodeInfo>,
    ): ScreenSnapshot? {
        val service = service(enableIfOff = false) ?: return null
        val whole = Box(0, 0, screen.width, screen.height)
        return buildSnapshotFromRoots(
            appRoots = roots,
            topApp = service.topApp(displayId),
            imeShown = service.imeShown(displayId),
            whole = whole,
            maxNodes = maxNodes,
        )
    }

    private fun readSnapshotWith(
        service: ZetaAccessibilityService,
        displayId: Int,
        screen: Screen,
        maxNodes: Int,
    ): ScreenSnapshot {
        // 读最新的：缓存里的位置可能停在页面切换动画的半路上
        service.dropCache()
        val whole = Box(0, 0, screen.width, screen.height)
        val inputs = service.readSnapshotInputs(displayId, whole)
        return buildSnapshotFromRoots(
            appRoots = inputs.appRoots,
            topApp = inputs.topApp,
            imeShown = inputs.imeShown,
            whole = whole,
            maxNodes = maxNodes,
        )
    }

    private fun buildSnapshotFromRoots(
        appRoots: List<AccessibilityNodeInfo>,
        topApp: String?,
        imeShown: Boolean,
        whole: Box,
        maxNodes: Int,
    ): ScreenSnapshot {
        val reader = ControlReader()
        val roots = appRoots.mapNotNull { reader.read(it) }
        val digest = ControlDigest.of(roots, whole, maxNodes)
        return ScreenSnapshot(
            found = digest.entries.map { seen(it, whole) },
            lines = digest.entries.mapIndexed { i, entry -> controlLine(i, entry) },
            truncated = digest.truncated || reader.cut,
            packageName =
                digest.entries.firstNotNullOfOrNull { it.control.node?.packageName }?.toString(),
            topApp = topApp,
            imeShown = imeShown,
        )
    }

    private fun seen(entry: DigestEntry, whole: Box): PhoneTools.Seen {
        val control = entry.control
        val bounds = control.bounds
        return PhoneTools.Seen(
            node = control.node,
            centerX = (bounds.left + bounds.right) / 2,
            centerY = (bounds.top + bounds.bottom) / 2,
            label = entry.label.takeIf { it.isNotBlank() }?.clipLine(12),
            password = control.password,
            identity = control.node?.let { ControlIdentity.of(control, it.windowId, whole) },
        )
    }

    override fun cover(displayId: Int, windowId: Int, x: Int, y: Int): Cover? =
        ZetaAccessibilityService.instance?.coverOf(displayId, windowId, x, y)

    override fun locked(displayId: Int): Boolean =
        displayId == Display.DEFAULT_DISPLAY &&
            context.getSystemService(KeyguardManager::class.java)?.isKeyguardLocked == true

    override fun deviceLocked(): Boolean =
        context.getSystemService(KeyguardManager::class.java)?.isDeviceLocked == true

    override fun imeShown(displayId: Int): Boolean =
        ZetaAccessibilityService.instance?.imeShown(displayId) == true

    override fun writeClipboard(text: String, sensitive: Boolean): Boolean =
        ClipboardTools.writeText(context, text, sensitive)

    override fun foregroundApp(displayId: Int): String? =
        UiSettleTracker.foregroundPackage(displayId)
            ?: ZetaAccessibilityService.instance?.topApp(displayId)

    override fun roots(
        displayId: Int,
        dropCache: Boolean,
        enableIfOff: Boolean,
    ): List<AccessibilityNodeInfo>? {
        val service = service(enableIfOff) ?: return null
        if (dropCache) service.dropCache()
        return service.roots(displayId)
    }

    override fun matchApps(query: String): List<InstalledApps.Launcher> =
        InstalledApps.match(context, query)

    override fun homePackage(): String? = runCatching {
        val home = Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME)
        context.packageManager
            .resolveActivity(
                home,
                PackageManager.ResolveInfoFlags.of(PackageManager.MATCH_DEFAULT_ONLY.toLong()),
            )
            ?.activityInfo
            ?.packageName
    }
        .getOrNull()

    override fun appLabel(packageName: String): String =
        InstalledApps.launchable(context).firstOrNull { it.packageName == packageName }?.label
            ?: InstalledApps.label(context, packageName)

    override fun typingPassword(displayId: Int): Boolean =
        ZetaAccessibilityService.instance?.focusedInputIsPassword(displayId) == true
}

internal fun PhoneTools.screen(): Screen? {
    if (onAgentDisplay) return screenRef?.takeIf { it.alive }?.let { Screen(it.width, it.height) }
    val targetDisplay = display
    observer.displaySize(targetDisplay)?.let {
        return it
    }
    if (!isRpcPermDenied(PhoneTools.OP_DISPLAY_SIZE)) {
        when (val res = privileged.displaySizeResult(targetDisplay)) {
            is RpcResult.Ok -> {
                val sp = res.payload.indexOf(' ')
                val w = if (sp > 0) res.payload.substring(0, sp).toIntOrNull() else null
                val h = if (sp > 0) res.payload.substring(sp + 1).trim().toIntOrNull() else null
                if (w != null && h != null && w > 0 && h > 0) return Screen(w, h)
            }
            is RpcResult.Err -> {
                if (res.code == PrivilegedActions.ERR_PERM) {
                    markRpcPermDenied(PhoneTools.OP_DISPLAY_SIZE)
                }
            }
            RpcResult.Unavailable,
            RpcResult.Uncertain -> Unit
        }
    }
    // 别的进程建的虚拟屏应用自己看不到，守护不可用时再问系统
    val out = root("wm size -d $targetDisplay").stdout
    val size = Regex("(\\d+)x(\\d+)").findAll(out).lastOrNull() ?: return null
    return Screen(size.groupValues[1].toInt(), size.groupValues[2].toInt())
}

internal fun PhoneTools.service(): ZetaAccessibilityService? {
    ZetaAccessibilityService.instance?.let {
        return it
    }
    if (!AccessibilityGuard.enable(context, sleep = sleep)) return null
    return ZetaAccessibilityService.instance
}

private fun PhoneTools.stateLine(screen: Screen): String {
    val notes = if (onAgentDisplay) emptyList() else mainScreenNotes()
    val where = if (onAgentDisplay) "后台屏幕（display $display，用户看不到，除非在 Zeta 里打开查看）" else "主屏"
    val landscape = if (screen.width > screen.height) "，横屏" else ""
    val contract =
        "coordinate_contract: prefer node/match/id on control tree; " +
            "coordinates default to image_px (matching latest image_size=WxH), or specify coordinate_space=normalized (0..1000)"
    return "$where ${screen.width}×${screen.height}（物理像素）$landscape" +
        notes.joinToString("") { "；$it" } +
        "\n$contract"
}

private fun PhoneTools.mainScreenNotes(): List<String> {
    val power = context.getSystemService(PowerManager::class.java)
    val guard = context.getSystemService(KeyguardManager::class.java)
    val other = screenRef?.takeIf { it.alive }
    return buildList {
        if (display == 0 && power?.isInteractive == false)
            add("屏幕是关着的（可以用 shell 执行 input keyevent WAKEUP）")
        if (display == 0 && guard?.isKeyguardLocked == true) add("手机锁着屏，要用户自己解锁（后台屏幕照常能用）")
        if (other != null) {
            add(
                "后台屏幕上还开着" +
                    (agentDisplayApp?.let { " $it" } ?: "应用") +
                    (if (other.asleep.value) "，在休眠" else "") +
                    "（screen 传 display: background 切过去）",
            )
        }
    }
}

private fun PhoneTools.topActivity(): String? {
    val tasks = rootTasks().filter { it.displayId == display }
    return (tasks.firstOrNull { it.visible } ?: tasks.firstOrNull())
        ?.topActivity
        ?.let(SystemOutput::shortComponent)
}

/** 读一次屏：给代理的文字，加上要不要补截图的几样标志。 */
private class Described(
    val text: String,
    val lines: List<String>,
    val blank: Boolean,
    /** 读得到控件。 */
    val readable: Boolean,
    /** 无障碍读树超时/单飞/冷却：在 `auto` 模式下强制降级视觉截图。 */
    val timedOut: Boolean = false,
    val topPkg: String? = null,
)

private fun PhoneTools.describe(
    screen: Screen,
    maxNodes: Int,
    detail: Boolean,
    retryBlank: Boolean,
    obsEpoch: Long,
    retryBudgetMs: Long = BLANK_RETRY_MS,
    singleRetry: Boolean = true,
    reusedRoots: Pair<Int, List<AccessibilityNodeInfo>>? = null,
): Described {
    val targetDisplay = requireLiveDisplayId()
    val validReusedRoots = reusedRoots?.takeIf { it.first == targetDisplay }?.second
    var result =
        validReusedRoots
            ?.let { observer.snapshotFromRoots(targetDisplay, screen, maxNodes, it) }
            ?.let(SnapshotResult::Ready) ?: observer.snapshotResult(targetDisplay, screen, maxNodes)
    checkNotCancelled()
    if (retryBlank && result is SnapshotResult.Ready && result.snapshot.blank) {
        if (singleRetry) {
            sleep(retryBudgetMs)
            result = observer.snapshotResult(requireLiveDisplayId(), screen, maxNodes)
            checkNotCancelled()
        } else {
            // 切页过渡期窗口先切换、控件树滞后几十到几百毫秒到达；按短片轮询等待首份有效控件，避免返回空壳迫使模型白花一整轮 screen()
            var waited = 0L
            while (
                result is SnapshotResult.Ready && result.snapshot.blank && waited < retryBudgetMs
            ) {
                val step = minOf(75L, retryBudgetMs - waited)
                sleep(step)
                waited += step
                result = observer.snapshotResult(requireLiveDisplayId(), screen, maxNodes)
                checkNotCancelled()
            }
        }
    }
    val snap =
        when (result) {
            is SnapshotResult.Ready -> result.snapshot
            SnapshotResult.ServiceOff -> {
                forget()
                val off = "无障碍服务没有开启，读不到控件列表（只能靠截图和坐标操作）。请用户到 Zeta 的 设置 → 手机操作 里开启。"
                return Described(
                    stateLine(screen) + "\n" + off,
                    emptyList(),
                    false,
                    readable = false,
                )
            }
            is SnapshotResult.TimedOut -> {
                forget()
                val text = buildString {
                    append(stateLine(screen))
                    result.topPkg?.let { append("；前台应用 ").append(it) }
                    if (result.imeShown) append("；输入法键盘开着（键盘的键没有列出来，收起用 press_key back）")
                    append('\n')
                    append("（无障碍读取超时，已跳过控件树并改用视觉降级）")
                }
                return Described(
                    text = text,
                    lines = emptyList(),
                    blank = true,
                    readable = false,
                    timedOut = true,
                    topPkg = result.topPkg?.substringBefore('/'),
                )
            }
        }
    // 复核虚拟屏未在读屏期间断连，再按观察世代写入 latest，杜绝旧观察污染下一条回复
    requireLiveDisplayId()
    recordLatestObservation(snap.found, obsEpoch)
    // 最上层的应用窗口比第一个控件准：主屏上排在最前的是状态栏
    val front =
        (if (detail) topActivity() else null)
            ?: snap.topApp
            ?: observer.foregroundApp(targetDisplay)
            ?: snap.packageName
    if (onAgentDisplay) onObservedForeground(front?.substringBefore('/'))
    val text = buildString {
        append(stateLine(screen))
        front?.let { append("；前台应用 ").append(it) }
        if (snap.imeShown) append("；输入法键盘开着（键盘的键没有列出来，收起用 press_key back）")
        if (front?.substringBefore('/') in SYSTEM_PROMPTS)
            append("；当前为系统权限或安装确认窗口：请核对是否属于当前任务，切勿误触弹窗外区域取消")
        append('\n')
        if (snap.lines.isEmpty()) append("（没有读到控件，多半是游戏、视频这类自绘的界面，只能看截图用坐标操作。）")
        else append(snap.lines.joinToString("\n"))
        if (snap.truncated)
            append("\n…控件太多，只列了前 ").append(snap.lines.size).append(" 个（可以调大 max_nodes，或滚动后再看）")
    }
    return Described(
        text = text,
        lines = snap.lines,
        blank = snap.blank,
        readable = true,
        topPkg = front?.substringBefore('/'),
    )
}

/** 弹出来要用户拿主意的系统应用：授权、安装、安全中心。 */
internal val SYSTEM_PROMPTS =
    setOf(
        "com.android.permissioncontroller",
        "com.google.android.permissioncontroller",
        "com.lbe.security.miui",
        "com.android.packageinstaller",
        "com.google.android.packageinstaller",
        "com.miui.packageinstaller",
    )

private fun controlLine(index: Int, entry: DigestEntry): String = buildString {
    val control = entry.control
    append('[').append(index).append("] ").append(control.kind)
    if (entry.label.isNotEmpty()) append(" \"").append(clip(entry.label)).append('"')
    if (control.description.isNotEmpty() && control.description != entry.label)
        append(" 描述=\"").append(clip(control.description)).append('"')
    if (control.editable && control.hint.isNotEmpty() && control.hint != entry.label)
        append(" 提示=\"").append(clip(control.hint)).append('"')
    control.viewId?.substringAfterLast('/')?.let { append(" id=").append(it) }
    val flags = flags(control, entry.checked)
    if (flags.isNotEmpty()) append(' ').append(flags.joinToString("·"))
}

private fun flags(control: RawControl, checked: Boolean?): List<String> = buildList {
    if (control.clickable) add("可点")
    if (control.longClickable) add("可长按")
    if (control.editable) add("可输入")
    if (control.scrollable) add("可滚动")
    if (checked != null) add(if (checked) "已勾选" else "未勾选")
    if (control.selected) add("已选中")
    if (control.focused) add("有焦点")
    if (!control.enabled) add("不可用")
    if (control.password) add("密码")
}

/** 观测返回模式：支持跳过无障碍全树扫描的 `fast_vision` 小图模式与零观测 `none` 模式。 */
internal enum class ObserveMode(val wire: String) {
    AUTO("auto"),
    TREE("tree"),
    FAST_VISION("fast_vision"),
    HYBRID("hybrid"),
    NONE("none");

    companion object {
        fun parse(raw: String?): ObserveMode =
            when (raw?.trim()?.lowercase()) {
                "fast_vision",
                "vision" -> FAST_VISION
                "tree" -> TREE
                "hybrid" -> HYBRID
                "none" -> NONE
                else -> AUTO
            }
    }
}

internal fun parseObserveMode(a: JsonObject): ObserveMode = ObserveMode.parse(a.str("observe_mode"))

internal fun parseOptionalImageMaxEdge(a: JsonObject): Int? =
    (a["image_max_edge"] as? kotlinx.serialization.json.JsonPrimitive)?.content?.toIntOrNull()

/**
 * 交回当前画面。[screenshot] 为 false 时，仅当 [allowAutoScreenshotFallback] 为 true（主动 `screen`
 * 调用）且控件树为空壳时自动补一张截图，并附带 `auto_fallback` 提示与 `_meta` 标记。 [before] 是动手之前那一份列表，动完还一模一样就提醒一句。
 */
internal fun PhoneTools.observe(
    screenshot: Boolean,
    maxNodes: Int,
    notes: List<String> = emptyList(),
    detail: Boolean = false,
    before: List<String>? = null,
    allowAutoScreenshotFallback: Boolean = false,
    observeMode: ObserveMode = ObserveMode.AUTO,
    imageMaxEdge: Int? = null,
    retryBlankTransition: Boolean = false,
    checkVisionUnchanged: Boolean = false,
    reusedRoots: Pair<Int, List<AccessibilityNodeInfo>>? = null,
): JsonObject {
    val woke = slot.takeWokeNote()
    lostAgentDisplayUnavailable(woke + notes)?.let {
        return it
    }
    if (observeMode == ObserveMode.NONE) {
        lastVisionGrid = null
        clearStickyFastVision()
        val summary = (woke + notes).ifEmpty { listOf("OK") }.joinToString("\n")
        return toolText(summary)
    }
    val obsEpoch = observationEpoch.get()
    val screen =
        screen()
            ?: return lostAgentDisplayUnavailable(woke + notes)
                ?: toolFailure("找不到编号为 $display 的屏幕")
    val targetDisplay = display
    if (observeMode == ObserveMode.FAST_VISION) {
        return observeFastVision(
            screen = screen,
            notes = woke + notes,
            maxEdge = (imageMaxEdge ?: FAST_VISION_MAX_EDGE).coerceIn(320, 1568),
            checkUnchanged = checkVisionUnchanged,
        )
    }
    var front: String? = null
    var frontFetched = false
    fun fetchFront(): String? {
        if (!frontFetched) {
            front = observer.foregroundApp(targetDisplay)
            frontFetched = true
        }
        return front
    }
    if (observeMode == ObserveMode.TREE) {
        slowAppMemory.invalidate(targetDisplay, fetchFront()?.substringBefore('/'))
    } else if (observeMode == ObserveMode.AUTO && !screenshot) {
        val preFront = fetchFront()
        if (slowAppMemory.shouldUseFastVision(targetDisplay, preFront?.substringBefore('/'))) {
            return observeFastVision(
                screen = screen,
                notes = woke + notes,
                maxEdge = (imageMaxEdge ?: FAST_VISION_MAX_EDGE).coerceIn(320, 1568),
                checkUnchanged = checkVisionUnchanged,
                prefetchedFront = preFront,
                hasPrefetchedFront = true,
            )
        }
    }
    // 非纯视觉观测路径清空旧视觉网格基线与粘性视觉状态，防止跨模式误报画面未变化或误粘连
    lastVisionGrid = null
    clearStickyFastVision()
    val effectiveScreenshot =
        when (observeMode) {
            ObserveMode.TREE -> false
            ObserveMode.HYBRID -> true
            else -> screenshot
        }
    val seen =
        try {
            describe(
                screen,
                maxNodes,
                detail,
                retryBlank = allowAutoScreenshotFallback || retryBlankTransition,
                obsEpoch = obsEpoch,
                retryBudgetMs =
                    if (allowAutoScreenshotFallback) BLANK_RETRY_MS else TRANSITION_BLANK_RETRY_MS,
                singleRetry = allowAutoScreenshotFallback,
                reusedRoots = reusedRoots,
            )
        } catch (unavailable: DisplayUnavailableException) {
            return CanvasRouter.displayUnavailableFailure(
                unavailable.reason,
                unavailable.lostDisplayId,
                (woke + notes + unavailable.message).joinToString("\n"),
            )
        }
    lostAgentDisplayUnavailable(woke + notes)?.let {
        return it
    }
    val memPkg = seen.topPkg ?: fetchFront()?.substringBefore('/')
    if (seen.timedOut || (seen.readable && seen.blank)) {
        slowAppMemory.recordFailure(targetDisplay, memPkg)
    } else if (seen.readable && !seen.blank) {
        slowAppMemory.recordHealthy(targetDisplay, memPkg)
    }
    val same = !before.isNullOrEmpty() && before == seen.lines
    recordLastLines(seen.lines, obsEpoch)
    val head = woke + notes + listOfNotNull(UNCHANGED_NOTE.takeIf { same })
    val tree = (head + seen.text).joinToString("\n")
    val autoFallback =
        observeMode == ObserveMode.AUTO &&
            !effectiveScreenshot &&
            (seen.timedOut ||
                ((allowAutoScreenshotFallback || retryBlankTransition) &&
                    seen.blank &&
                    seen.readable))
    if (!effectiveScreenshot && !autoFallback) return toolText(tree)
    val clampedEdge = imageMaxEdge?.coerceIn(320, 1568)
    val shot =
        capture(
            screen = screen,
            maxEdge = clampedEdge,
            quality =
                if (clampedEdge != null && clampedEdge <= FAST_VISION_MAX_EDGE) FAST_JPEG_QUALITY
                else LEGACY_JPEG_QUALITY,
        )
    lostAgentDisplayUnavailable(woke + notes)?.let {
        return it
    }
    val image = shot.image ?: return toolText(tree + "\n" + shot.problem)
    checkNotCancelled()
    if (shot.width > 0 && shot.height > 0) {
        recordImageBounds(
            PhoneTools.ImageBounds(
                imgWidth = shot.width,
                imgHeight = shot.height,
                screenWidth = screen.width,
                screenHeight = screen.height,
            ),
            obsEpoch,
        )
    }
    val imgNote =
        if (shot.width > 0 && shot.height > 0)
            "image_size=${shot.width}x${shot.height} [coord: image_px 0..${shot.width - 1}x0..${shot.height - 1}]"
        else ""
    val text = buildString {
        append(tree)
        if (!effectiveScreenshot) {
            append(
                if (seen.timedOut) "\n（auto_fallback：无障碍读取超时，已自动附上截图）"
                else "\n（auto_fallback：未读到有效控件，已自动附上截图）",
            )
        }
        if (imgNote.isNotEmpty()) append('\n').append(imgNote)
    }
    return buildJsonObject {
        putJsonArray("content") {
            add(
                buildJsonObject {
                    put("type", "text")
                    put("text", text)
                },
            )
            add(
                buildJsonObject {
                    put("type", "image")
                    put("data", image)
                    put("mimeType", "image/jpeg")
                },
            )
        }
        if (autoFallback) {
            putJsonObject("_meta") {
                put("auto_fallback", true)
            }
        }
    }
}

/**
 * 极速纯视觉观测：完全跳过无障碍全树扫描与同步 `window.root` IPC（防目标 App ANR 时 5s×N 级联阻塞）， 仅读 O(1) 事件流缓存包名与 IME 窗口态，输出
 * `image_size=W×H` 紧凑图与一等 `image_px` 坐标契约， 并作废旧控件树编号同时保留 `lastVisionGrid` 以维持画面无变化与纯黑面判定。
 */
private fun PhoneTools.observeFastVision(
    screen: Screen,
    notes: List<String>,
    maxEdge: Int,
    checkUnchanged: Boolean,
    prefetchedFront: String? = null,
    hasPrefetchedFront: Boolean = false,
): JsonObject {
    val targetDisplay = requireLiveDisplayId()
    val startReleaseSeq = expectedReleaseSeqForCurrentCall()
    invalidateTreeObservations()
    val obsEpoch = observationEpoch.get()
    val front = if (hasPrefetchedFront) prefetchedFront else observer.foregroundApp(targetDisplay)
    val frontPkg = front?.substringBefore('/')
    if (onAgentDisplay && frontPkg != "com.android.systemui") onObservedForeground(frontPkg)
    val ime = observer.imeShown(targetDisplay)
    val shot =
        capture(
            screen = screen,
            maxEdge = maxEdge,
            quality = FAST_JPEG_QUALITY,
            computeGrid = true,
        )
    lostAgentDisplayUnavailable(notes)?.let {
        return it
    }
    val where = if (onAgentDisplay) "bg($targetDisplay)" else "main"
    val blankSurface = shot.grid != null && isVisionBlank(shot.grid)
    val image = shot.image
    if (image == null || shot.width <= 0 || shot.height <= 0) {
        clearStickyFastVision()
        lastImageBounds = null
        val header = buildString {
            append(where)
            front?.let { append(" app=").append(it) }
            if (ime) append(" ime=on")
        }
        val text = (notes + header).joinToString("\n")
        return toolText(text + "\n" + shot.problem)
    }
    val prevGrid = lastVisionGrid
    val unchanged =
        checkUnchanged &&
            shot.grid != null &&
            prevGrid != null &&
            isVisionUnchanged(prevGrid, shot.grid)
    checkNotCancelled()
    recordFastVisionObservation(
        grid = shot.grid,
        bounds =
            PhoneTools.ImageBounds(
                imgWidth = shot.width,
                imgHeight = shot.height,
                screenWidth = screen.width,
                screenHeight = screen.height,
            ),
        sticky = PhoneTools.StickyVision(targetDisplay, frontPkg),
        epoch = obsEpoch,
        expectedReleaseSeq = startReleaseSeq,
    )
    val header = buildString {
        append(where).append(" image_size=").append(shot.width).append('x').append(shot.height)
        front?.let { append(" app=").append(it) }
        if (ime) append(" ime=on")
        if (blankSurface) append(" [blank_surface]")
        if (unchanged) append(" [画面未变化：可能已滑到底或未点中目标]")
        append(" [coord: image_px 0..")
            .append((shot.width - 1).coerceAtLeast(0))
            .append("x0..")
            .append((shot.height - 1).coerceAtLeast(0))
            .append(']')
    }
    val text = (notes + header).joinToString("\n")
    return buildJsonObject {
        putJsonArray("content") {
            add(
                buildJsonObject {
                    put("type", "text")
                    put("text", text)
                },
            )
            add(
                buildJsonObject {
                    put("type", "image")
                    put("data", image)
                    put("mimeType", "image/jpeg")
                },
            )
        }
    }
}

/** 截下来的图（base64）及其实际宽高，可选附带 8×16 亮度网格用于零开销画面变化与纯黑判定。 */
private class Captured(
    val image: String?,
    val problem: String = "（截图失败）",
    val grid: ByteArray? = null,
    val width: Int = 0,
    val height: Int = 0,
)

private fun PhoneTools.capture(
    screen: Screen,
    maxEdge: Int? = null,
    quality: Int = LEGACY_JPEG_QUALITY,
    computeGrid: Boolean = false,
): Captured {
    val targetEdge = maxEdge ?: LEGACY_MAX_EDGE
    val (estW, estH) = computeScaledSize(screen.width, screen.height, targetEdge)
    observer.captureBase64(display, screen)?.let {
        val grid = if (computeGrid) observer.captureVisionGrid(display, screen) else null
        return Captured(it, grid = grid, width = estW, height = estH)
    }
    val service = ZetaAccessibilityService.instance
    val raw: Bitmap =
        if (onAgentDisplay) {
            (screenRef as? VirtualScreen)?.capture(targetEdge) ?: return Captured(null)
        } else {
            val targetDisplay = display
            if (!isRpcPermDenied(PhoneTools.OP_CAPTURE_DISPLAY)) {
                val skipOverlayHide = privileged.isWmsCaptureExcludeActive(context)
                val doShot = {
                    privileged.captureDisplay(
                        displayId = targetDisplay,
                        maxEdge = targetEdge,
                        quality = quality,
                        rejectSecure = false,
                        computeGrid = computeGrid,
                    )
                }
                val outcome =
                    if (skipOverlayHide) doShot() else hideOverlaysForCapture(targetDisplay, doShot)
                when (outcome) {
                    is CaptureDisplayOutcome.Success -> {
                        val res = outcome.result
                        return Captured(
                            image = res.jpegBase64,
                            grid = res.lumaGrid,
                            width = res.width,
                            height = res.height,
                        )
                    }
                    CaptureDisplayOutcome.PermDenied ->
                        markRpcPermDenied(PhoneTools.OP_CAPTURE_DISPLAY)
                    CaptureDisplayOutcome.Secure,
                    CaptureDisplayOutcome.Unavailable -> Unit
                }
            }
            // 守护不可用或报 ERR_PERM 时回落无障碍截屏
            if (service == null) return Captured(null, "（无障碍服务没有开启，截不了图）")
            service.capture(targetDisplay).bitmap ?: return Captured(null)
        }
    val (scaledW, scaledH) = computeScaledSize(raw.width, raw.height, targetEdge)
    val scaled =
        if (scaledW < raw.width || scaledH < raw.height) {
            Bitmap.createScaledBitmap(raw, scaledW, scaledH, true).also {
                if (it !== raw) raw.recycle()
            }
        } else raw
    val grid = if (computeGrid) VisionLuma.sampleLumaGrid(scaled) else null
    val finalW = scaled.width
    val finalH = scaled.height
    val out = ByteArrayOutputStream()
    try {
        scaled.compress(Bitmap.CompressFormat.JPEG, quality, out)
    } finally {
        scaled.recycle()
    }
    return Captured(
        Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP),
        grid = grid,
        width = finalW,
        height = finalH,
    )
}

internal fun isVisionUnchanged(prev: ByteArray, curr: ByteArray): Boolean {
    if (prev.size != curr.size || prev.isEmpty()) return false
    var diffSum = 0
    var changedCells = 0
    for (i in prev.indices) {
        val d = kotlin.math.abs((prev[i].toInt() and 0xFF) - (curr[i].toInt() and 0xFF))
        diffSum += d
        if (d > 6) changedCells++
    }
    return diffSum < prev.size * 2 && changedCells <= 2
}

internal fun isVisionBlank(grid: ByteArray): Boolean {
    if (grid.isEmpty()) return false
    // VisionLuma.sampleLumaGrid 为 8×16（128 字节）：跳过顶行（r=0 状态栏）与底行（r=15 白色手势导航条），
    // 避免防截屏黑帧被顶栏/底条白像素干扰而漏判。
    val start = if (grid.size == 128) 8 else 0
    val end = if (grid.size == 128) 120 else grid.size
    val count = end - start
    if (count <= 0) return false
    var sum = 0
    var minV = 255
    var maxV = 0
    for (i in start until end) {
        val v = grid[i].toInt() and 0xFF
        sum += v
        if (v < minV) minV = v
        if (v > maxV) maxV = v
    }
    val mean = sum.toDouble() / count
    return mean < 12.0 && (maxV - minV) <= 4
}

private const val BLANK_RETRY_MS = 400L
private const val TRANSITION_BLANK_RETRY_MS = 450L
private const val FAST_VISION_MAX_EDGE = 1056
private const val LEGACY_MAX_EDGE = 1056
private const val FAST_JPEG_QUALITY = 68
private const val LEGACY_JPEG_QUALITY = 80
private const val UNCHANGED_NOTE = "动作做了，但界面看上去没有变化：可能未命中目标、已在列表边界，或目标窗口无响应"
