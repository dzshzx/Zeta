package com.dzshzx.zeta.phone

import android.app.ActivityOptions
import android.app.AppOpsManager
import android.content.ClipData
import android.content.ComponentName
import android.content.ContextWrapper
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ResolveInfo
import android.graphics.Bitmap
import android.graphics.ColorSpace
import android.hardware.HardwareBuffer
import android.net.Uri
import android.os.Binder
import android.os.Build
import android.os.Bundle
import android.os.IBinder
import android.os.IInterface
import android.os.Parcel
import android.os.PersistableBundle
import android.os.Process
import android.os.SystemClock
import android.view.InputDevice
import android.view.InputEvent
import android.view.KeyCharacterMap
import android.view.KeyEvent
import android.view.MotionEvent
import com.dzshzx.zeta.core.ReflectMatcher
import java.io.ByteArrayOutputStream
import java.lang.reflect.InvocationTargetException
import java.util.Base64
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import java.util.function.ObjIntConsumer
import kotlin.math.max

/**
 * 特权辅助进程（[PrivilegedDaemon] 与 [VdHelper]）共用的 Android 隐藏系统服务反射与输入注入层。
 *
 * 覆盖能力：
 * - `InputManagerGlobal`：原生 `SOURCE_TOUCHSCREEN` 点击、连点、拖动/滑动、按键与 ASCII 文本注入，统一维护 [ActiveDown]
 *   并在异常/退出时补发 `ACTION_CANCEL`；
 * - `IActivityTaskManager`：12 参 `startActivityAsUser`（按自身 UID 动态填 `"android"` /
 *   `"com.android.shell"`）、`listTasks`、 `moveRootTaskToDisplay`；
 * - `IPackageManager`：`resolveIntent`、`getPackageUid`；
 * - `IAppOpsService`：`getOpsForPackage` / `getUidOps` / `setMode`（显式区分 `NO_UID` 与未记录操作回填
 *   `opToDefaultMode`）；
 * - `IClipboard`：后台读与带 `SUPPRESS_CLIPBOARD_OVERLAY` 静默写；
 * - `IStatusBarService`：收起/展开通知栏与控制中心；
 * - `IWindowManager`：API 35–37 双代自适应 `captureDisplay`（`rejectSecure=false` 时允许捕获 `FLAG_SECURE`
 *   安全层，DRM 硬件保护层恒 `REDACT`；`rejectSecure=true` 命中安全层时守护内即刻关缓冲区返回 `ERR_SECURE`）；
 * - `DisplayManagerGlobal`：按 `displayId` 读逻辑分辨率。
 */
internal class PrivilegedActions(
    private val uidProvider: () -> Int = Process::myUid,
    private val sleepMs: (Long) -> Unit = Thread::sleep,
    private val uptimeMs: () -> Long = SystemClock::uptimeMillis,
    private val windowManagerProvider: (() -> Any)? = null,
    private val displaySizeProvider: ((Int) -> Pair<Int, Int>?)? = null,
    private val captureHardwareRenderer: CaptureHardwareRenderer = defaultCaptureHardwareRenderer,
) {
    /** 将已校验安全策略的硬件缓冲区转换为软件位图并完成兜底缩放、8×16 亮度采样与 JPEG Base64 编码。 */
    internal fun interface CaptureHardwareRenderer {
        fun renderAndEncode(
            hardwareBuffer: Any,
            colorSpace: Any?,
            maxEdge: Int,
            quality: Int,
            computeGrid: Boolean,
        ): CaptureDisplayResult
    }

    /** 带明确分类的动作异常：供 [PrivilegedDaemon] 精确输出可区分的错误码（`PERM`、`NO_UID`、`PRE_DISPATCH` 等）。 */
    class ActionException(val code: String, message: String, cause: Throwable? = null) :
        RuntimeException(message, cause)

    data class AppOpsModesResult(
        val packageMode: String?,
        val uidMode: String?,
        val defaultMode: String?,
    )

    sealed interface ClipboardReadResult {
        data object Empty : ClipboardReadResult

        data class Text(val text: String) : ClipboardReadResult

        data class Other(val description: String) : ClipboardReadResult
    }

    internal interface ReplyParcelHandle {
        fun dataSize(): Int

        fun setDataPosition(pos: Int)

        fun readException()

        fun recycle()
    }

    private class RealReplyParcelHandle(val parcel: Parcel) : ReplyParcelHandle {
        override fun dataSize(): Int = parcel.dataSize()

        override fun setDataPosition(pos: Int) = parcel.setDataPosition(pos)

        override fun readException() = parcel.readException()

        override fun recycle() = parcel.recycle()
    }

    /**
     * 继承 `android.os.Binder` 的同步事务转发包装器（绝不用 `java.lang.reflect.Proxy` 实现 `IBinder`， 以满足 Android 13+
     * `Parcel.obtain(asBinder())` 在 JNI `ibinderForJavaObject` 中的 `Binder`/`BinderProxy` 类型硬校验）。经
     * `IWindowManager$Stub.asInterface(SyncFlagBinder(remote))` 套壳后，交易号与 `Parcel` 序列化 100% 沿用系统原生
     * `Stub$Proxy`，仅在 `onTransact` 清除 `FLAG_ONEWAY` 使内核填写 真实 `callingPid`。
     */
    internal class SyncFlagBinder(internal val delegate: IBinder) : Binder() {
        override fun queryLocalInterface(descriptor: String): IInterface? = null

        override fun getInterfaceDescriptor(): String? = runCatching {
            delegate.interfaceDescriptor
        }
            .getOrNull()

        override fun pingBinder(): Boolean = delegate.pingBinder()

        override fun isBinderAlive(): Boolean = delegate.isBinderAlive()

        override fun linkToDeath(recipient: IBinder.DeathRecipient, flags: Int) =
            delegate.linkToDeath(recipient, flags)

        override fun unlinkToDeath(recipient: IBinder.DeathRecipient, flags: Int): Boolean =
            delegate.unlinkToDeath(recipient, flags)

        override fun onTransact(code: Int, data: Parcel, reply: Parcel?, flags: Int): Boolean {
            if (data.dataPosition() != data.dataSize()) {
                data.setDataPosition(data.dataSize())
            }
            return transactStrippingOneway(
                code = code,
                data = data,
                reply = reply,
                flags = flags,
                obtainReply = {
                    runCatching { Parcel.obtain() }.getOrNull()?.let(::RealReplyParcelHandle)
                },
                forward = { c, d, r, f ->
                    val targetReply = (r as? RealReplyParcelHandle)?.parcel ?: (r as? Parcel)
                    delegate.transact(c, d, targetReply, f)
                },
            )
        }
    }

    private data class ActiveDown(
        val displayId: Int,
        val downTime: Long,
        val x: Float,
        val y: Float,
    )

    private val activeDownLock = Any()
    private var activeDown: ActiveDown? = null

    private val inputManager: Pair<Any, java.lang.reflect.Method> by lazy {
        val cls =
            ReflectMatcher.loadClassOrNull(
                if (Build.VERSION.SDK_INT >= 34) "android.hardware.input.InputManagerGlobal"
                else "android.hardware.input.InputManager",
            ) ?: throw ActionException(ERR_NO_SERVICE, "InputManager class unavailable")
        val getInstance =
            ReflectMatcher.findMethod(
                cls,
                ReflectMatcher.MethodQuery(name = "getInstance", exactParamTypes = emptyList()),
            ) ?: throw ActionException(ERR_NO_SERVICE, "InputManager.getInstance unavailable")
        val inst =
            invokeReflect(getInstance, null)
                ?: throw ActionException(ERR_NO_SERVICE, "InputManager instance null")
        val inject =
            ReflectMatcher.findMethod(
                inst.javaClass,
                ReflectMatcher.MethodQuery(
                    name = "injectInputEvent",
                    exactParamTypes = listOf(InputEvent::class.java, Int::class.javaPrimitiveType),
                ),
            ) ?: throw ActionException(ERR_NO_SERVICE, "injectInputEvent unavailable")
        inst to inject
    }

    private val setDisplayIdMethod: java.lang.reflect.Method? by lazy {
        ReflectMatcher.findMethod(
            InputEvent::class.java,
            ReflectMatcher.MethodQuery(
                name = "setDisplayId",
                exactParamTypes = listOf(Int::class.javaPrimitiveType),
            ),
        )
    }

    private val activityTaskManager: Any by lazy {
        val fromAtm = runCatching {
            val cls =
                ReflectMatcher.loadClassOrNull("android.app.ActivityTaskManager")
                    ?: return@runCatching null
            val getService =
                ReflectMatcher.findMethod(
                    cls,
                    ReflectMatcher.MethodQuery(name = "getService", exactParamTypes = emptyList()),
                ) ?: return@runCatching null
            invokeReflect(getService, null)
        }
            .getOrNull()
        fromAtm
            ?: systemService("activity_task", "android.app.IActivityTaskManager\$Stub")
            ?: throw ActionException(ERR_NO_SERVICE, "IActivityTaskManager unavailable")
    }

    private val packageManager: Any by lazy {
        systemService("package", "android.content.pm.IPackageManager\$Stub")
            ?: throw ActionException(ERR_NO_SERVICE, "IPackageManager unavailable")
    }

    private val appOpsService: Any by lazy {
        systemService("appops", "com.android.internal.app.IAppOpsService\$Stub")
            ?: throw ActionException(ERR_NO_SERVICE, "IAppOpsService unavailable")
    }

    private val clipboardService: Any by lazy {
        systemService("clipboard", "android.content.IClipboard\$Stub")
            ?: throw ActionException(ERR_NO_SERVICE, "IClipboard unavailable")
    }

    private val statusBarService: Any by lazy {
        systemService("statusbar", "com.android.internal.statusbar.IStatusBarService\$Stub")
            ?: throw ActionException(ERR_NO_SERVICE, "IStatusBarService unavailable")
    }

    private val windowManager: Any by lazy {
        windowManagerProvider?.invoke()
            ?: systemService("window", "android.view.IWindowManager\$Stub")
            ?: throw ActionException(ERR_NO_SERVICE, "IWindowManager unavailable")
    }

    /**
     * 经 [SyncFlagBinder] 剥离 `FLAG_ONEWAY` 的 `IWindowManager` 同步截屏代理（守护进程生命周期内仅创建一次）。
     * `IWindowManager.captureDisplay` 在 AIDL 中声明为 `oneway`，内核 Binder 驱动会把 `callingPid` 清零；
     * 改为同步事务后内核填写真实守护 PID，使 `WmsCaptureExcludeHook` 精确识别本守护且绝不误伤外部截屏方。
     */
    private val syncCaptureWindowManager: Any by lazy {
        wrapWindowManagerForSyncCapture(windowManager)
    }

    private val displayManagerGlobal: Any by lazy {
        val cls =
            ReflectMatcher.loadClassOrNull("android.hardware.display.DisplayManagerGlobal")
                ?: throw ActionException(ERR_NO_SERVICE, "DisplayManagerGlobal unavailable")
        val getInstance =
            ReflectMatcher.findMethod(
                cls,
                ReflectMatcher.MethodQuery(name = "getInstance", exactParamTypes = emptyList()),
            )
                ?: throw ActionException(
                    ERR_NO_SERVICE,
                    "DisplayManagerGlobal.getInstance unavailable",
                )
        invokeReflect(getInstance, null)
            ?: throw ActionException(ERR_NO_SERVICE, "DisplayManagerGlobal instance null")
    }

    private val keyCharacterMap: KeyCharacterMap by lazy {
        KeyCharacterMap.load(KeyCharacterMap.VIRTUAL_KEYBOARD)
    }

    fun currentUid(): Int = uidProvider()

    fun currentCallingPackage(): String = callingPackageForUid(currentUid())

    fun injectEvent(displayId: Int, event: InputEvent): Boolean {
        setDisplayIdMethod?.let { invokeReflect(it, event, displayId) }
        val (inst, method) = inputManager
        // mode = 0 (INJECT_INPUT_EVENT_MODE_ASYNC)：防目标 App ANR 时同步阻塞 5s 触发超时误判
        return invokeReflect(method, inst, event, 0) == true
    }

    fun injectTap(displayId: Int, x: Float, y: Float, durationMs: Long) {
        val downTime = uptimeMs()
        val down =
            MotionEvent.obtain(downTime, downTime, MotionEvent.ACTION_DOWN, x, y, 0).apply {
                source = InputDevice.SOURCE_TOUCHSCREEN
            }
        try {
            if (!injectEvent(displayId, down)) {
                throw ActionException(ERR_PRE_DISPATCH, "inject down failed")
            }
            setActiveDown(ActiveDown(displayId, downTime, x, y))
        } finally {
            down.recycle()
        }
        try {
            if (durationMs > 0L) sleepMs(durationMs)
            val upTime = uptimeMs()
            val up =
                MotionEvent.obtain(downTime, upTime, MotionEvent.ACTION_UP, x, y, 0).apply {
                    source = InputDevice.SOURCE_TOUCHSCREEN
                }
            try {
                if (!injectEvent(displayId, up)) {
                    throw ActionException(ERR_RUNTIME, "inject up failed")
                }
                setActiveDown(null)
            } finally {
                up.recycle()
            }
        } finally {
            if (hasActiveDown()) cancelActiveDown()
        }
    }

    fun injectMultiTap(
        displayId: Int,
        x: Float,
        y: Float,
        count: Int,
        gapMs: Long = MultiTap.GAP_MS,
        tapMs: Long = MultiTap.TAP_MS,
    ) {
        val clampedCount = count.coerceIn(1, 10)
        val clampedTap = tapMs.coerceIn(5L, 500L)
        val clampedGap = gapMs.coerceIn(10L, 500L)
        for (i in 0 until clampedCount) {
            if (i > 0) sleepMs(clampedGap)
            try {
                injectTap(displayId, x, y, clampedTap)
            } catch (e: ActionException) {
                if (i > 0 && e.code == ERR_PRE_DISPATCH) {
                    // 首击已送达后后续点击失败属于非幂等中断，升级为 RUNTIME 防上层重发
                    throw ActionException(ERR_RUNTIME, e.message ?: "multi_tap interrupted", e)
                }
                throw e
            }
        }
    }

    fun injectSwipe(
        displayId: Int,
        x1: Float,
        y1: Float,
        x2: Float,
        y2: Float,
        durationMs: Long,
        pressMs: Long = 0L,
        holdMs: Long = 0L,
    ) {
        val downTime = uptimeMs()
        val down =
            MotionEvent.obtain(downTime, downTime, MotionEvent.ACTION_DOWN, x1, y1, 0).apply {
                source = InputDevice.SOURCE_TOUCHSCREEN
            }
        try {
            if (!injectEvent(displayId, down)) {
                throw ActionException(ERR_PRE_DISPATCH, "inject swipe down failed")
            }
            setActiveDown(ActiveDown(displayId, downTime, x1, y1))
        } finally {
            down.recycle()
        }
        try {
            if (pressMs > 0L) sleepMs(pressMs)
            val moveStart = uptimeMs()
            val steps = (durationMs / 16L).toInt().coerceIn(3, 60)
            for (i in 1..steps) {
                val targetTime = moveStart + durationMs * i / steps
                val wait = targetTime - uptimeMs()
                if (wait > 0L) sleepMs(wait)
                val frac = i.toFloat() / steps.toFloat()
                val cx = x1 + (x2 - x1) * frac
                val cy = y1 + (y2 - y1) * frac
                val now = uptimeMs()
                val move =
                    MotionEvent.obtain(downTime, now, MotionEvent.ACTION_MOVE, cx, cy, 0).apply {
                        source = InputDevice.SOURCE_TOUCHSCREEN
                    }
                try {
                    injectEvent(displayId, move)
                    setActiveDown(ActiveDown(displayId, downTime, cx, cy))
                } finally {
                    move.recycle()
                }
            }
            if (holdMs > 0L) sleepMs(holdMs)
            val upTime = uptimeMs()
            val up =
                MotionEvent.obtain(downTime, upTime, MotionEvent.ACTION_UP, x2, y2, 0).apply {
                    source = InputDevice.SOURCE_TOUCHSCREEN
                }
            try {
                if (!injectEvent(displayId, up)) {
                    throw ActionException(ERR_RUNTIME, "inject swipe up failed")
                }
                setActiveDown(null)
            } finally {
                up.recycle()
            }
        } finally {
            if (hasActiveDown()) cancelActiveDown()
        }
    }

    fun injectKey(displayId: Int, keyCode: Int) {
        val now = uptimeMs()
        val down =
            KeyEvent(
                now,
                now,
                KeyEvent.ACTION_DOWN,
                keyCode,
                0,
                0,
                KeyCharacterMap.VIRTUAL_KEYBOARD,
                0,
                0,
                InputDevice.SOURCE_KEYBOARD,
            )
        val up = KeyEvent.changeAction(down, KeyEvent.ACTION_UP)
        if (!injectEvent(displayId, down)) {
            throw ActionException(ERR_PRE_DISPATCH, "inject key $keyCode down failed")
        }
        if (!injectEvent(displayId, up)) {
            throw ActionException(ERR_RUNTIME, "inject key $keyCode up failed")
        }
    }

    fun injectTextAscii(displayId: Int, text: String) {
        if (text.isEmpty() || text.any { it.code < 32 || it.code > 126 }) {
            throw ActionException(ERR_BAD_ARGS, "text_ascii requires printable ASCII")
        }
        val events =
            keyCharacterMap.getEvents(text.toCharArray())
                ?: throw ActionException(ERR_PRE_DISPATCH, "KeyCharacterMap cannot map text")
        var sentAny = false
        var lastDownTime = uptimeMs()
        for (ev in events) {
            val now = uptimeMs()
            val downTime =
                if (ev.action == KeyEvent.ACTION_DOWN) {
                    lastDownTime = now
                    now
                } else {
                    lastDownTime
                }
            val stamped =
                KeyEvent(
                    downTime,
                    now,
                    ev.action,
                    ev.keyCode,
                    ev.repeatCount,
                    ev.metaState,
                    KeyCharacterMap.VIRTUAL_KEYBOARD,
                    ev.scanCode,
                    ev.flags,
                    InputDevice.SOURCE_KEYBOARD,
                )
            if (!injectEvent(displayId, stamped)) {
                val code = if (sentAny) ERR_RUNTIME else ERR_PRE_DISPATCH
                throw ActionException(code, "inject text_ascii failed at keyCode=${ev.keyCode}")
            }
            sentAny = true
            if (ev.action == KeyEvent.ACTION_UP) {
                sleepMs(TEXT_KEY_GAP_MS)
            }
        }
    }

    fun cancelActiveDown() {
        val held =
            synchronized(activeDownLock) {
                val cur = activeDown ?: return
                activeDown = null
                cur
            }
        val now = uptimeMs()
        val cancel =
            MotionEvent.obtain(held.downTime, now, MotionEvent.ACTION_CANCEL, held.x, held.y, 0)
                .apply { source = InputDevice.SOURCE_TOUCHSCREEN }
        try {
            try {
                injectEvent(held.displayId, cancel)
            } catch (_: Throwable) {
                // ignore cancel failure during teardown
            }
        } finally {
            cancel.recycle()
        }
    }

    fun listTasks(): List<RootTask> = listTasksViaAtm(activityTaskManager)

    fun moveTask(taskId: Int, targetDisplayId: Int) {
        moveTaskViaAtm(activityTaskManager, taskId, targetDisplayId)
    }

    fun removeTasksOnDisplay(displayId: Int): Int {
        if (displayId <= 0) {
            throw ActionException(ERR_BAD_ARGS, "refusing to remove tasks on display $displayId")
        }
        val tasks = listTasks()
        return removeTasksOnDisplayFiltered(
            displayId = displayId,
            tasks = tasks,
            removeTask = { taskId -> removeTaskViaAtm(activityTaskManager, taskId) },
        )
    }

    fun startActivity(
        displayId: Int,
        userId: Int,
        flags: Int,
        noAnim: Boolean,
        action: String?,
        category: String?,
        uri: String?,
        pkg: String?,
        component: String?,
    ): Int {
        val intent = buildIntent(action, category, uri, pkg, component, flags, noAnim)
        return startActivityViaAtm(
            atm = activityTaskManager,
            uid = currentUid(),
            intent = intent,
            displayId = displayId,
            userId = userId,
            noAnim = noAnim,
        )
    }

    fun resolveActivity(userId: Int, action: String?, uri: String?, pkg: String?): String? {
        val intent =
            Intent(action?.takeIf { it.isNotEmpty() } ?: Intent.ACTION_VIEW).apply {
                if (!uri.isNullOrEmpty()) data = Uri.parse(uri)
                if (!pkg.isNullOrEmpty()) setPackage(pkg)
            }
        return resolveActivityViaPm(packageManager, intent, userId)
    }

    fun appOpsGet(userId: Int, packageName: String, opCode: Int): AppOpsModesResult =
        getAppOpsViaService(packageManager, appOpsService, packageName, userId, opCode)

    fun appOpsSet(userId: Int, packageName: String, opCode: Int, modeName: String) {
        setAppOpsViaService(packageManager, appOpsService, packageName, userId, opCode, modeName)
    }

    fun clipboardGet(): ClipboardReadResult =
        readClipboardViaService(clipboardService, currentUid())

    fun clipboardSet(text: String?, sensitive: Boolean = false) {
        writeClipboardViaService(clipboardService, currentUid(), text, sensitive)
    }

    fun statusBar(action: String) {
        statusBarViaService(statusBarService, action)
    }

    fun displaySize(displayId: Int): Pair<Int, Int>? =
        displaySizeProvider?.invoke(displayId)
            ?: displaySizeViaGlobal(displayManagerGlobal, displayId)

    fun captureDisplay(
        displayId: Int,
        maxEdge: Int,
        quality: Int,
        rejectSecure: Boolean,
        computeGrid: Boolean,
    ): CaptureDisplayResult {
        val size = runCatching { displaySize(displayId) }.getOrNull()
        return captureDisplayViaWms(
            wms = syncCaptureWindowManager,
            displayId = displayId,
            maxEdge = maxEdge,
            quality = quality,
            rejectSecure = rejectSecure,
            computeGrid = computeGrid,
            displaySize = size,
            hardwareRenderer = captureHardwareRenderer,
        )
    }

    private fun setActiveDown(value: ActiveDown?) {
        synchronized(activeDownLock) { activeDown = value }
    }

    private fun hasActiveDown(): Boolean = synchronized(activeDownLock) { activeDown != null }

    companion object {
        const val SYSTEM_UID = 1000
        const val SHELL_UID = 2000
        const val SYSTEM_PACKAGE = "android"
        const val SHELL_PACKAGE = "com.android.shell"
        const val OP_TAKE_AUDIO_FOCUS = 32

        const val ERR_PERM = "PERM"
        const val ERR_BAD_ARGS = "BAD_ARGS"
        const val ERR_NO_DISPLAY = "NO_DISPLAY"
        const val ERR_NO_SERVICE = "NO_SERVICE"
        const val ERR_NO_UID = "NO_UID"
        const val ERR_SECURE = "SECURE"
        const val ERR_PRE_DISPATCH = "PRE_DISPATCH"
        const val ERR_RUNTIME = "RUNTIME"
        const val ERR_UNSUPPORTED = "UNSUPPORTED"

        private const val SUPPRESS_CLIPBOARD_OVERLAY =
            "com.android.systemui.SUPPRESS_CLIPBOARD_OVERLAY"
        const val EXTRA_IS_SENSITIVE = "android.content.extra.IS_SENSITIVE"
        private const val TEXT_KEY_GAP_MS = 2L
        private const val CAPTURE_TIMEOUT_MS = 3_000L
        private const val MIN_JPEG_QUALITY = 30
        private const val MAX_JPEG_QUALITY = 95
        private val CAPTURE_STATE_PENDING = Any()
        private val CAPTURE_STATE_CANCELLED = Any()

        private class CaptureCallbackDelivery(val screenshotBuffer: Any?, val status: Int)

        /** 默认硬件缓冲渲染编码器：外层 `finally` 负责关闭 `HardwareBuffer`，此处仅回收中间位图。 */
        val defaultCaptureHardwareRenderer =
            CaptureHardwareRenderer { rawHw, rawCs, maxEdge, quality, computeGrid ->
                val buffer =
                    rawHw as? HardwareBuffer
                        ?: throw ActionException(
                            ERR_RUNTIME,
                            "unexpected HardwareBuffer type: ${rawHw.javaClass.name}",
                        )
                val colorSpace = rawCs as? ColorSpace
                val wrapped =
                    Bitmap.wrapHardwareBuffer(buffer, colorSpace)
                        ?: throw ActionException(
                            ERR_RUNTIME,
                            "Bitmap.wrapHardwareBuffer returned null",
                        )
                val software =
                    try {
                        wrapped.copy(Bitmap.Config.ARGB_8888, false)
                            ?: throw ActionException(ERR_RUNTIME, "Bitmap.copy returned null")
                    } finally {
                        wrapped.recycle()
                    }
                val finalBitmap =
                    if (maxEdge > 0 && max(software.width, software.height) > maxEdge) {
                        val (scaledW, scaledH) =
                            computeScaledSize(software.width, software.height, maxEdge)
                        if (scaledW < software.width || scaledH < software.height) {
                            try {
                                Bitmap.createScaledBitmap(software, scaledW, scaledH, true).also {
                                    if (it !== software) software.recycle()
                                }
                            } catch (t: Throwable) {
                                software.recycle()
                                throw t
                            }
                        } else {
                            software
                        }
                    } else {
                        software
                    }
                try {
                    val grid = if (computeGrid) VisionLuma.sampleLumaGrid(finalBitmap) else null
                    val out = ByteArrayOutputStream()
                    if (!finalBitmap.compress(Bitmap.CompressFormat.JPEG, quality, out)) {
                        throw ActionException(ERR_RUNTIME, "Bitmap.compress JPEG failed")
                    }
                    CaptureDisplayResult(
                        width = finalBitmap.width,
                        height = finalBitmap.height,
                        lumaGrid = grid,
                        jpegBase64 = Base64.getEncoder().encodeToString(out.toByteArray()),
                    )
                } finally {
                    finalBitmap.recycle()
                }
            }

        /**
         * 按自身 UID 动态确定隐藏系统接口（`IActivityTaskManager`、`IClipboard` 等）的 `callingPackage`：
         * - `uid=2000 (SHELL_UID)` -> `"com.android.shell"`
         * - `uid=1000 (SYSTEM_UID)` 或 root -> `"android"`
         */
        fun callingPackageForUid(uid: Int): String =
            if (uid == SHELL_UID) SHELL_PACKAGE else SYSTEM_PACKAGE

        fun systemService(serviceName: String, stubClassName: String): Any? {
            val sm = ReflectMatcher.loadClassOrNull("android.os.ServiceManager") ?: return null
            val getService =
                ReflectMatcher.findMethod(
                    sm,
                    ReflectMatcher.MethodQuery(
                        name = "getService",
                        exactParamTypes = listOf(String::class.java),
                    ),
                ) ?: return null
            val binder = invokeReflect(getService, null, serviceName) as? IBinder ?: return null
            val stub = ReflectMatcher.loadClassOrNull(stubClassName) ?: return null
            val asInterface =
                ReflectMatcher.findMethod(
                    stub,
                    ReflectMatcher.MethodQuery(
                        name = "asInterface",
                        exactParamTypes = listOf(IBinder::class.java),
                    ),
                ) ?: return null
            return invokeReflect(asInterface, null, binder)
        }

        fun buildIntent(
            action: String?,
            category: String?,
            uri: String?,
            pkg: String?,
            component: String?,
            flags: Int,
            noAnim: Boolean,
        ): Intent =
            Intent().apply {
                if (!action.isNullOrEmpty()) this.action = action
                if (!category.isNullOrEmpty()) addCategory(category)
                if (!uri.isNullOrEmpty()) data = Uri.parse(uri)
                if (!pkg.isNullOrEmpty()) setPackage(pkg)
                if (!component.isNullOrEmpty()) {
                    this.component =
                        ComponentName.unflattenFromString(component)
                            ?: throw ActionException(ERR_BAD_ARGS, "invalid component: $component")
                }
                var effectiveFlags = flags
                if (noAnim) effectiveFlags = effectiveFlags or Intent.FLAG_ACTIVITY_NO_ANIMATION
                this.flags = effectiveFlags
            }

        fun buildLaunchOptions(displayId: Int, noAnim: Boolean, callingPackage: String): Bundle {
            val opts =
                if (noAnim) {
                    runCatching {
                        val pkgCtx =
                            object : ContextWrapper(null) {
                                override fun getPackageName(): String = callingPackage
                            }
                        ActivityOptions.makeCustomAnimation(pkgCtx, 0, 0)
                    }
                        .getOrElse { ActivityOptions.makeBasic() }
                } else {
                    ActivityOptions.makeBasic()
                }
            opts.setLaunchDisplayId(displayId)
            return opts.toBundle() ?: Bundle()
        }

        /**
         * 调用 AOSP 12 参 `IActivityTaskManager.startActivityAsUser`： `(caller, callingPackage,
         * callingFeatureId, intent, resolvedType, resultTo, resultWho, requestCode, startFlags,
         * profilerInfo, options, userId)`。
         */
        fun startActivityViaAtm(
            atm: Any,
            uid: Int,
            intent: Intent,
            displayId: Int,
            userId: Int,
            noAnim: Boolean,
            optionsBuilder: (Int, Boolean, String) -> Bundle? = ::buildLaunchOptions,
        ): Int {
            val method =
                ReflectMatcher.findMethod(
                    atm.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "startActivityAsUser",
                        paramTypePrefix =
                            listOf(
                                null, // IApplicationThread
                                String::class.java, // callingPackage
                                String::class.java, // callingFeatureId
                                Intent::class.java, // intent
                                String::class.java, // resolvedType
                                IBinder::class.java, // resultTo
                                String::class.java, // resultWho
                                Int::class.javaPrimitiveType, // requestCode
                                Int::class.javaPrimitiveType, // startFlags
                                null, // ProfilerInfo
                                Bundle::class.java, // bOptions
                                Int::class.javaPrimitiveType, // userId
                            ),
                        minParams = 12,
                    ),
                )
                    ?: throw ActionException(
                        ERR_NO_SERVICE,
                        "IActivityTaskManager.startActivityAsUser(12+) not found",
                    )
            val callingPkg = callingPackageForUid(uid)
            val options = optionsBuilder(displayId, noAnim, callingPkg)
            val args = arrayOfNulls<Any?>(method.parameterCount)
            args[0] = null
            args[1] = callingPkg
            args[2] = null
            args[3] = intent
            args[4] = intent.type
            args[5] = null
            args[6] = null
            args[7] = 0
            args[8] = 0
            args[9] = null
            args[10] = options
            args[11] = userId
            // 兼容尾部扩展基础类型参数，防止 null 拆箱异常
            for (i in 12 until args.size) {
                args[i] = defaultPrimitive(method.parameterTypes[i])
            }
            val result =
                (invokeReflect(method, atm, *args) as? Int)
                    ?: throw ActionException(ERR_RUNTIME, "startActivityAsUser returned non-int")
            if (result < 0) {
                throw ActionException(ERR_RUNTIME, "startActivityAsUser failed code=$result")
            }
            return result
        }

        fun listTasksViaAtm(atm: Any): List<RootTask> {
            val method =
                ReflectMatcher.findMethod(
                    atm.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "getAllRootTaskInfos",
                        exactParamTypes = emptyList(),
                    ),
                )
                    ?: throw ActionException(
                        ERR_NO_SERVICE,
                        "IActivityTaskManager.getAllRootTaskInfos not found",
                    )
            val raw = invokeReflect(method, atm) as? List<*> ?: return emptyList()
            val out = ArrayList<RootTask>(raw.size)
            for (item in raw) {
                if (item == null) continue
                val cls = item.javaClass
                val taskId =
                    ReflectMatcher.findField(
                            cls,
                            ReflectMatcher.FieldQuery(
                                listOf("taskId", "id"),
                                Int::class.javaPrimitiveType,
                            ),
                        )
                        ?.getInt(item) ?: continue
                val displayId =
                    ReflectMatcher.findField(
                            cls,
                            ReflectMatcher.FieldQuery(
                                listOf("displayId"),
                                Int::class.javaPrimitiveType,
                            ),
                        )
                        ?.getInt(item) ?: -1
                val visible =
                    ReflectMatcher.findField(
                            cls,
                            ReflectMatcher.FieldQuery(
                                listOf("visible", "isVisible"),
                                Boolean::class.javaPrimitiveType,
                            ),
                        )
                        ?.getBoolean(item) ?: false
                val topComp =
                    ReflectMatcher.findField(cls, ReflectMatcher.FieldQuery(listOf("topActivity")))
                        ?.get(item)
                val baseComp =
                    ReflectMatcher.findField(cls, ReflectMatcher.FieldQuery(listOf("baseActivity")))
                        ?.get(item)
                val childNames =
                    ReflectMatcher.findField(
                            cls,
                            ReflectMatcher.FieldQuery(listOf("childTaskNames")),
                        )
                        ?.get(item) as? Array<*>
                val topChild =
                    childNames
                        ?.lastOrNull { entry ->
                            val s = entry?.toString()?.trim()
                            !s.isNullOrEmpty() &&
                                s != "unknown" &&
                                '/' in s &&
                                s.substringBefore('/').isNotBlank()
                        }
                        ?.toString()
                        ?.trim()
                val topStr = componentToString(topComp) ?: topChild
                val pkg =
                    componentPackage(topComp)
                        ?: topChild?.substringBefore('/')?.takeIf { it.isNotBlank() }
                        ?: componentPackage(baseComp)
                out +=
                    RootTask(
                        id = taskId,
                        displayId = displayId,
                        packageName = pkg,
                        visible = visible && pkg != null,
                        topActivity = topStr,
                    )
            }
            return out
        }

        fun moveTaskViaAtm(atm: Any, taskId: Int, targetDisplayId: Int) {
            val method =
                ReflectMatcher.findMethod(
                    atm.javaClass,
                    ReflectMatcher.MethodQuery(
                        names = setOf("moveRootTaskToDisplay", "moveStackToDisplay"),
                        exactParamTypes =
                            listOf(Int::class.javaPrimitiveType, Int::class.javaPrimitiveType),
                    ),
                )
                    ?: throw ActionException(
                        ERR_NO_SERVICE,
                        "moveRootTaskToDisplay/moveStackToDisplay not found",
                    )
            invokeReflect(method, atm, taskId, targetDisplayId)
        }

        fun removeTaskViaAtm(atm: Any, taskId: Int): Boolean {
            val method =
                ReflectMatcher.findMethod(
                    atm.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "removeTask",
                        exactParamTypes = listOf(Int::class.javaPrimitiveType),
                    ),
                )
                    ?: throw ActionException(
                        ERR_NO_SERVICE,
                        "IActivityTaskManager.removeTask not found",
                    )
            return invokeReflect(method, atm, taskId) == true
        }

        internal fun removeTasksOnDisplayFiltered(
            displayId: Int,
            tasks: List<RootTask>,
            removeTask: (Int) -> Boolean,
        ): Int {
            if (displayId <= 0) {
                throw ActionException(
                    ERR_BAD_ARGS,
                    "refusing to remove tasks on display $displayId",
                )
            }
            var removed = 0
            for (task in tasks) {
                if (task.displayId == displayId && task.id >= 0) {
                    if (removeTask(task.id)) removed++
                }
            }
            return removed
        }

        fun getPackageUidViaPm(pm: Any, packageName: String, userId: Int): Int {
            val longMethod =
                ReflectMatcher.findMethod(
                    pm.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "getPackageUid",
                        exactParamTypes =
                            listOf(
                                String::class.java,
                                Long::class.javaPrimitiveType,
                                Int::class.javaPrimitiveType,
                            ),
                    ),
                )
            if (longMethod != null) {
                return (invokeReflect(longMethod, pm, packageName, 0L, userId) as? Int) ?: -1
            }
            val intMethod =
                ReflectMatcher.findMethod(
                    pm.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "getPackageUid",
                        exactParamTypes =
                            listOf(
                                String::class.java,
                                Int::class.javaPrimitiveType,
                                Int::class.javaPrimitiveType,
                            ),
                    ),
                )
                    ?: throw ActionException(
                        ERR_NO_SERVICE,
                        "IPackageManager.getPackageUid not found",
                    )
            return (invokeReflect(intMethod, pm, packageName, 0, userId) as? Int) ?: -1
        }

        fun resolveActivityViaPm(pm: Any, intent: Intent, userId: Int): String? {
            val longMethod =
                ReflectMatcher.findMethod(
                    pm.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "resolveIntent",
                        exactParamTypes =
                            listOf(
                                Intent::class.java,
                                String::class.java,
                                Long::class.javaPrimitiveType,
                                Int::class.javaPrimitiveType,
                            ),
                    ),
                )
            val resolved =
                if (longMethod != null) {
                    invokeReflect(
                        longMethod,
                        pm,
                        intent,
                        intent.type,
                        PackageManager.MATCH_DEFAULT_ONLY.toLong(),
                        userId,
                    )
                } else {
                    val intMethod =
                        ReflectMatcher.findMethod(
                            pm.javaClass,
                            ReflectMatcher.MethodQuery(
                                name = "resolveIntent",
                                exactParamTypes =
                                    listOf(
                                        Intent::class.java,
                                        String::class.java,
                                        Int::class.javaPrimitiveType,
                                        Int::class.javaPrimitiveType,
                                    ),
                            ),
                        )
                            ?: throw ActionException(
                                ERR_NO_SERVICE,
                                "IPackageManager.resolveIntent not found",
                            )
                    invokeReflect(
                        intMethod,
                        pm,
                        intent,
                        intent.type,
                        PackageManager.MATCH_DEFAULT_ONLY,
                        userId,
                    )
                } ?: return null
            if (resolved is ResolveInfo) {
                val ai = resolved.activityInfo ?: return null
                val pkg = ai.packageName?.takeIf { it.isNotEmpty() } ?: return null
                val cls = ai.name?.takeIf { it.isNotEmpty() } ?: return null
                return "$pkg/$cls"
            }
            val ai =
                ReflectMatcher.findField(
                        resolved.javaClass,
                        ReflectMatcher.FieldQuery(listOf("activityInfo")),
                    )
                    ?.get(resolved) ?: return null
            val pkg =
                ReflectMatcher.findField(
                        ai.javaClass,
                        ReflectMatcher.FieldQuery(listOf("packageName")),
                    )
                    ?.get(ai) as? String ?: return null
            val cls =
                ReflectMatcher.findField(ai.javaClass, ReflectMatcher.FieldQuery(listOf("name")))
                    ?.get(ai) as? String ?: return null
            return "$pkg/$cls"
        }

        /**
         * 读取 `IAppOpsService` 的包级、UID 级与默认模式：
         * - 先校验 `getPackageUid < 0` 立即抛 `ERR_NO_UID`（区分未安装应用）；
         * - 对新装应用未记录操作返回 `null` 的场景，显式通过
         *   [defaultModeResolver]（`AppOpsManager.opToDefaultMode(op)`）补齐 `defaultMode`。
         */
        fun getAppOpsViaService(
            pm: Any,
            appOps: Any,
            packageName: String,
            userId: Int,
            opCode: Int,
            defaultModeResolver: (Int) -> Int = ::opToDefaultMode,
        ): AppOpsModesResult {
            val uid = getPackageUidViaPm(pm, packageName, userId)
            if (uid < 0) {
                throw ActionException(ERR_NO_UID, "No UID for $packageName in user $userId")
            }
            val getUidOps =
                ReflectMatcher.findMethod(
                    appOps.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "getUidOps",
                        exactParamTypes =
                            listOf(Int::class.javaPrimitiveType, IntArray::class.java),
                    ),
                )
            val uidOpsList =
                if (getUidOps != null) {
                    invokeReflect(getUidOps, appOps, uid, intArrayOf(opCode)) as? List<*>
                } else null
            val uidMode = extractOpMode(uidOpsList, opCode)?.let(::modeToName)

            val getPkgOps =
                ReflectMatcher.findMethod(
                    appOps.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "getOpsForPackage",
                        exactParamTypes =
                            listOf(
                                Int::class.javaPrimitiveType,
                                String::class.java,
                                IntArray::class.java,
                            ),
                    ),
                )
                    ?: throw ActionException(
                        ERR_NO_SERVICE,
                        "IAppOpsService.getOpsForPackage not found",
                    )
            val pkgOpsList =
                invokeReflect(getPkgOps, appOps, uid, packageName, intArrayOf(opCode)) as? List<*>
            val pkgMode = extractOpMode(pkgOpsList, opCode)?.let(::modeToName)

            val defaultMode = modeToName(defaultModeResolver(opCode))
            return AppOpsModesResult(
                packageMode = pkgMode,
                uidMode = uidMode,
                defaultMode = defaultMode,
            )
        }

        fun setAppOpsViaService(
            pm: Any,
            appOps: Any,
            packageName: String,
            userId: Int,
            opCode: Int,
            modeName: String,
        ) {
            val mode =
                modeFromName(modeName)
                    ?: throw ActionException(ERR_BAD_ARGS, "unknown appops mode: $modeName")
            val uid = getPackageUidViaPm(pm, packageName, userId)
            if (uid < 0) {
                throw ActionException(ERR_NO_UID, "No UID for $packageName in user $userId")
            }
            val setMode =
                ReflectMatcher.findMethod(
                    appOps.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "setMode",
                        exactParamTypes =
                            listOf(
                                Int::class.javaPrimitiveType,
                                Int::class.javaPrimitiveType,
                                String::class.java,
                                Int::class.javaPrimitiveType,
                            ),
                    ),
                ) ?: throw ActionException(ERR_NO_SERVICE, "IAppOpsService.setMode not found")
            invokeReflect(setMode, appOps, opCode, uid, packageName, mode)
        }

        fun readClipboardViaService(clipboard: Any, uid: Int): ClipboardReadResult {
            val clip =
                invokeClipboard(clipboard, "getPrimaryClip", callingPackageForUid(uid), null)
                    as? ClipData ?: return ClipboardReadResult.Empty
            val texts =
                (0 until clip.itemCount).mapNotNull { index ->
                    val item = clip.getItemAt(index)
                    item.text?.toString() ?: item.htmlText
                }
            if (texts.isNotEmpty()) {
                return ClipboardReadResult.Text(texts.joinToString("\n"))
            }
            if (clip.itemCount == 0) return ClipboardReadResult.Empty
            val item = clip.getItemAt(0)
            val what =
                item.uri?.let { "uri ${it.scheme}:…" } ?: item.intent?.let { "intent" } ?: "unknown"
            val mimes =
                (0 until clip.description.mimeTypeCount).joinToString(",") {
                    clip.description.getMimeType(it)
                }
            return ClipboardReadResult.Other("$what ($mimes)")
        }

        fun writeClipboardViaService(
            clipboard: Any,
            uid: Int,
            text: String?,
            sensitive: Boolean = false,
        ) {
            val callingPkg = callingPackageForUid(uid)
            if (text.isNullOrEmpty()) {
                invokeClipboard(clipboard, "clearPrimaryClip", callingPkg, null)
                return
            }
            val clip = ClipData.newPlainText("Zeta", text)
            clip.description.extras =
                PersistableBundle().apply {
                    putBoolean(SUPPRESS_CLIPBOARD_OVERLAY, true)
                    if (sensitive) putBoolean(EXTRA_IS_SENSITIVE, true)
                }
            invokeClipboard(clipboard, "setPrimaryClip", callingPkg, clip)
        }

        fun statusBarViaService(statusBar: Any, action: String) {
            when (action) {
                "collapse" -> {
                    val m =
                        ReflectMatcher.findMethod(
                            statusBar.javaClass,
                            ReflectMatcher.MethodQuery(
                                name = "collapsePanels",
                                exactParamTypes = emptyList(),
                            ),
                        )
                            ?: throw ActionException(
                                ERR_NO_SERVICE,
                                "IStatusBarService.collapsePanels not found",
                            )
                    invokeReflect(m, statusBar)
                }
                "expand_notifications" -> {
                    val m =
                        ReflectMatcher.findMethod(
                            statusBar.javaClass,
                            ReflectMatcher.MethodQuery(
                                name = "expandNotificationsPanel",
                                exactParamTypes = emptyList(),
                            ),
                        )
                            ?: throw ActionException(
                                ERR_NO_SERVICE,
                                "IStatusBarService.expandNotificationsPanel not found",
                            )
                    invokeReflect(m, statusBar)
                }
                "expand_settings" -> {
                    val oneArg =
                        ReflectMatcher.findMethod(
                            statusBar.javaClass,
                            ReflectMatcher.MethodQuery(
                                name = "expandSettingsPanel",
                                exactParamTypes = listOf(String::class.java),
                            ),
                        )
                    if (oneArg != null) {
                        invokeReflect(oneArg, statusBar, null)
                    } else {
                        val zeroArg =
                            ReflectMatcher.findMethod(
                                statusBar.javaClass,
                                ReflectMatcher.MethodQuery(
                                    name = "expandSettingsPanel",
                                    exactParamTypes = emptyList(),
                                ),
                            )
                                ?: throw ActionException(
                                    ERR_NO_SERVICE,
                                    "IStatusBarService.expandSettingsPanel not found",
                                )
                        invokeReflect(zeroArg, statusBar)
                    }
                }
                else -> throw ActionException(ERR_BAD_ARGS, "unknown statusbar action: $action")
            }
        }

        /**
         * 剥离 `IBinder.FLAG_ONEWAY` 标志并以同步事务转发到真实远端 `IBinder`：
         * - 调用方已提供非空 `reply` 时直接复用并清除 `FLAG_ONEWAY`；
         * - 调用方为 `oneway` 代理传 `reply == null` 时分配临时 `syncReply`；若服务端通过
         *   `Binder.execTransactInternal` 写回异常（或同步 ROM 写 `writeNoException()`，即 `dataSize >=
         *   4`），重定位至 0 并调 `readException()` 立刻透传异常，最后无条件 `recycle()`。
         */
        internal fun <P> transactStrippingOneway(
            code: Int,
            data: P,
            reply: P?,
            flags: Int,
            obtainReply: () -> ReplyParcelHandle?,
            forward: (code: Int, data: P, reply: Any?, syncFlags: Int) -> Boolean,
        ): Boolean {
            val syncFlags = flags and IBinder.FLAG_ONEWAY.inv()
            if (reply != null) {
                return forward(code, data, reply, syncFlags)
            }
            val syncReply = obtainReply() ?: return forward(code, data, null, syncFlags)
            return try {
                val ok = forward(code, data, syncReply, syncFlags)
                if (ok && syncReply.dataSize() >= Int.SIZE_BYTES) {
                    syncReply.setDataPosition(0)
                    syncReply.readException()
                }
                ok
            } finally {
                syncReply.recycle()
            }
        }

        /**
         * 将真实 `IWindowManager` 代理幂等包装为经 [SyncFlagBinder] 发同步事务的代理；非 `IInterface` 假对象、 `asBinder()
         * == null` 或包装后反射不可用时无感回落原对象。
         */
        internal fun wrapWindowManagerForSyncCapture(wms: Any): Any {
            if (wms !is IInterface) return wms
            val remote = runCatching { wms.asBinder() }.getOrNull() ?: return wms
            if (remote is SyncFlagBinder) return wms
            val stubCandidates =
                listOfNotNull(
                    wms.javaClass.enclosingClass,
                    ReflectMatcher.loadClassOrNull(
                        "android.view.IWindowManager\$Stub",
                        wms.javaClass.classLoader,
                    ),
                )
            val asInterface =
                stubCandidates.firstNotNullOfOrNull { cls ->
                    ReflectMatcher.findMethod(
                        cls,
                        ReflectMatcher.MethodQuery(
                            name = "asInterface",
                            exactParamTypes = listOf(IBinder::class.java),
                        ),
                    )
                } ?: return wms
            val wrapped =
                runCatching { asInterface.invoke(null, SyncFlagBinder(remote)) }.getOrNull()
                    ?: return wms
            val hasCapture =
                ReflectMatcher.findMethod(
                    wrapped.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "captureDisplay",
                        exactParamTypes = listOf(Int::class.javaPrimitiveType, null, null),
                    ),
                ) != null
            return if (hasCapture) wrapped else wms
        }

        /**
         * 双代自适应调用 `IWindowManager.captureDisplay(int, CaptureArgs, ScreenCaptureListener)`：
         * - 真实 `IInterface` 代理自动经 [wrapWindowManagerForSyncCapture] 剥离 `FLAG_ONEWAY` 发同步事务， 使内核填入真实
         *   `callingPid` 供 `WmsCaptureExcludeHook` 精确鉴权；
         * - 动态读取方法 `parameterTypes[1]`（API 35 `ScreenCapture$CaptureArgs` / API 36–37
         *   `ScreenCaptureInternal$CaptureArgs`）与 `parameterTypes[2]`（`ScreenCaptureListener`）；
         * - 回调构造器全版本强制绑定 [ObjIntConsumer]（禁用 `BiConsumer`）；
         * - `rejectSecure=false` 时允许捕获 `FLAG_SECURE` 安全层（`true` / `1=CAPTURE`），DRM 硬件保护层恒取 `false`
         *   / `0 (REDACT)`；若 `containsSecureLayers == true && rejectSecure`，在守护进程内立即关闭
         *   `HardwareBuffer` 并抛 [ERR_SECURE]（0 字节像素出进程）。
         */
        fun captureDisplayViaWms(
            wms: Any,
            displayId: Int,
            maxEdge: Int,
            quality: Int,
            rejectSecure: Boolean,
            computeGrid: Boolean,
            displaySize: Pair<Int, Int>?,
            hardwareRenderer: CaptureHardwareRenderer = defaultCaptureHardwareRenderer,
            timeoutMs: Long = CAPTURE_TIMEOUT_MS,
        ): CaptureDisplayResult {
            val targetWms = wrapWindowManagerForSyncCapture(wms)
            val captureMethod =
                ReflectMatcher.findMethod(
                    targetWms.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "captureDisplay",
                        exactParamTypes = listOf(Int::class.javaPrimitiveType, null, null),
                    ),
                )
                    ?: throw ActionException(
                        ERR_NO_SERVICE,
                        "IWindowManager.captureDisplay(int,*,*) not found",
                    )
            val captureArgsClass = captureMethod.parameterTypes[1]
            val listenerClass = captureMethod.parameterTypes[2]
            val builderClass = findCaptureArgsBuilderClass(captureArgsClass)
            val builder =
                try {
                    builderClass
                        .getDeclaredConstructor()
                        .apply { isAccessible = true }
                        .newInstance()
                } catch (t: Throwable) {
                    throw ActionException(
                        ERR_NO_SERVICE,
                        "CaptureArgs.Builder ctor failed: ${t.javaClass.simpleName}",
                        t,
                    )
                }

            if (
                maxEdge > 0 &&
                    displaySize != null &&
                    displaySize.first > 0 &&
                    displaySize.second > 0
            ) {
                val scale =
                    minOf(1f, maxEdge / max(displaySize.first, displaySize.second).toFloat())
                if (scale < 1f) {
                    ReflectMatcher.findMethod(
                            builder.javaClass,
                            ReflectMatcher.MethodQuery(
                                name = "setFrameScale",
                                exactParamTypes = listOf(Float::class.javaPrimitiveType),
                            ),
                        )
                        ?.let { invokeReflect(it, builder, scale) }
                }
            }

            // rejectSecure=false 时仅开启 FLAG_SECURE 安全层捕获（API 35–36 设 true，API 37 设 1=CAPTURE）；
            // DRM 硬件保护层（Widevine L1 等）恒保持 false / 0 (REDACT)，避免 SurfaceFlinger 返回
            // CPU 不可读的 USAGE_PROTECTED_CONTENT 缓冲导致整屏 Bitmap.copy(ARGB_8888) 失败。
            val captureSecure = !rejectSecure
            val securePolicy = if (rejectSecure) 0 else 1
            ReflectMatcher.findMethod(
                    builder.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "setCaptureSecureLayers",
                        exactParamTypes = listOf(Boolean::class.javaPrimitiveType),
                    ),
                )
                ?.let { invokeReflect(it, builder, captureSecure) }
            ReflectMatcher.findMethod(
                    builder.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "setAllowProtected",
                        exactParamTypes = listOf(Boolean::class.javaPrimitiveType),
                    ),
                )
                ?.let { invokeReflect(it, builder, false) }
            ReflectMatcher.findMethod(
                    builder.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "setSecureContentPolicy",
                        exactParamTypes = listOf(Int::class.javaPrimitiveType),
                    ),
                )
                ?.let { invokeReflect(it, builder, securePolicy) }
            ReflectMatcher.findMethod(
                    builder.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "setProtectedContentPolicy",
                        exactParamTypes = listOf(Int::class.javaPrimitiveType),
                    ),
                )
                ?.let { invokeReflect(it, builder, 0) }

            val buildMethod =
                ReflectMatcher.findMethod(
                    builder.javaClass,
                    ReflectMatcher.MethodQuery(name = "build", exactParamTypes = emptyList()),
                ) ?: throw ActionException(ERR_NO_SERVICE, "CaptureArgs.Builder.build not found")
            val captureArgs =
                invokeReflect(buildMethod, builder)
                    ?: throw ActionException(ERR_RUNTIME, "CaptureArgs.Builder.build returned null")

            // 全版本 ScreenCaptureListener 构造器统一只认 ObjIntConsumer，绝不匹配 BiConsumer
            val listenerCtor =
                listenerClass.declaredConstructors.firstOrNull { ctor ->
                    ctor.parameterCount == 1 && ctor.parameterTypes[0] == ObjIntConsumer::class.java
                }
                    ?: throw ActionException(
                        ERR_NO_SERVICE,
                        "ScreenCaptureListener(ObjIntConsumer) not found on ${listenerClass.name}",
                    )
            listenerCtor.isAccessible = true

            val latch = CountDownLatch(1)
            val stateRef = AtomicReference<Any?>(CAPTURE_STATE_PENDING)
            val consumer =
                ObjIntConsumer<Any?> { screenshotBuffer, status ->
                    val delivery = CaptureCallbackDelivery(screenshotBuffer, status)
                    if (stateRef.compareAndSet(CAPTURE_STATE_PENDING, delivery)) {
                        latch.countDown()
                    } else {
                        closeScreenshotBufferQuietly(screenshotBuffer)
                    }
                }
            val listener =
                try {
                    listenerCtor.newInstance(consumer)
                } catch (t: Throwable) {
                    throw ActionException(
                        ERR_NO_SERVICE,
                        "ScreenCaptureListener instantiation failed: ${t.javaClass.simpleName}",
                        t,
                    )
                }

            try {
                invokeReflect(captureMethod, targetWms, displayId, captureArgs, listener)
            } catch (t: Throwable) {
                val prev = stateRef.getAndSet(CAPTURE_STATE_CANCELLED)
                if (prev is CaptureCallbackDelivery) {
                    closeScreenshotBufferQuietly(prev.screenshotBuffer)
                }
                throw t
            }

            val awaited =
                try {
                    latch.await(timeoutMs.coerceAtLeast(1L), TimeUnit.MILLISECONDS)
                } catch (ie: InterruptedException) {
                    val prev = stateRef.getAndSet(CAPTURE_STATE_CANCELLED)
                    if (prev is CaptureCallbackDelivery) {
                        closeScreenshotBufferQuietly(prev.screenshotBuffer)
                    }
                    Thread.currentThread().interrupt()
                    throw ActionException(ERR_RUNTIME, "captureDisplay interrupted", ie)
                }
            val state = stateRef.getAndSet(CAPTURE_STATE_CANCELLED)
            if (!awaited) {
                if (state is CaptureCallbackDelivery) {
                    closeScreenshotBufferQuietly(state.screenshotBuffer)
                }
                throw ActionException(ERR_RUNTIME, "captureDisplay timed out")
            }
            val delivery =
                state as? CaptureCallbackDelivery
                    ?: throw ActionException(ERR_RUNTIME, "captureDisplay missing callback")
            val status = delivery.status
            val screenshotBuffer =
                delivery.screenshotBuffer
                    ?: run {
                        if (status != 0) {
                            throw ActionException(
                                ERR_RUNTIME,
                                "captureDisplay failed status=$status",
                            )
                        }
                        throw ActionException(ERR_RUNTIME, "captureDisplay returned null buffer")
                    }

            try {
                if (status != 0) {
                    throw ActionException(ERR_RUNTIME, "captureDisplay failed status=$status")
                }
                val hwBuffer = extractHardwareBuffer(screenshotBuffer)
                val containsSecure = checkContainsSecureLayers(screenshotBuffer, rejectSecure)
                if (containsSecure && rejectSecure) {
                    throw ActionException(ERR_SECURE, "secure layer present")
                }
                val colorSpace = extractColorSpace(screenshotBuffer)
                return hardwareRenderer.renderAndEncode(
                    hardwareBuffer = hwBuffer,
                    colorSpace = colorSpace,
                    maxEdge = maxEdge,
                    quality = quality.coerceIn(MIN_JPEG_QUALITY, MAX_JPEG_QUALITY),
                    computeGrid = computeGrid,
                )
            } finally {
                closeScreenshotBufferQuietly(screenshotBuffer)
            }
        }

        private fun findCaptureArgsBuilderClass(captureArgsClass: Class<*>): Class<*> =
            captureArgsClass.declaredClasses.firstOrNull { it.simpleName == "Builder" }
                ?: ReflectMatcher.loadClassOrNull(
                    "${captureArgsClass.name}\$Builder",
                    captureArgsClass.classLoader,
                )
                ?: throw ActionException(
                    ERR_NO_SERVICE,
                    "CaptureArgs.Builder not found for ${captureArgsClass.name}",
                )

        private fun extractHardwareBuffer(screenshotBuffer: Any): Any {
            val getHw =
                ReflectMatcher.findMethod(
                    screenshotBuffer.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "getHardwareBuffer",
                        exactParamTypes = emptyList(),
                    ),
                )
                    ?: throw ActionException(
                        ERR_NO_SERVICE,
                        "ScreenshotHardwareBuffer.getHardwareBuffer not found",
                    )
            return invokeReflect(getHw, screenshotBuffer)
                ?: throw ActionException(
                    ERR_RUNTIME,
                    "ScreenshotHardwareBuffer returned null HardwareBuffer",
                )
        }

        private fun checkContainsSecureLayers(
            screenshotBuffer: Any,
            rejectSecure: Boolean,
        ): Boolean {
            val method =
                ReflectMatcher.findMethod(
                    screenshotBuffer.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "containsSecureLayers",
                        returnType = Boolean::class.javaPrimitiveType,
                        exactParamTypes = emptyList(),
                    ),
                )
            if (method == null) {
                if (rejectSecure) {
                    // 安全红线 fail-closed：无法判定安全层且要求拒截时绝不放行像素
                    throw ActionException(
                        ERR_NO_SERVICE,
                        "ScreenshotHardwareBuffer.containsSecureLayers unavailable",
                    )
                }
                return false
            }
            return invokeReflect(method, screenshotBuffer) == true
        }

        private fun extractColorSpace(screenshotBuffer: Any): Any? {
            val method =
                ReflectMatcher.findMethod(
                    screenshotBuffer.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "getColorSpace",
                        exactParamTypes = emptyList(),
                    ),
                ) ?: return null
            return runCatching { invokeReflect(method, screenshotBuffer) }.getOrNull()
        }

        private fun closeScreenshotBufferQuietly(screenshotBuffer: Any?) {
            if (screenshotBuffer == null) return
            // Android 17 ScreenshotHardwareBuffer 实现 AutoCloseable，单次 close() 同时释放 mHardwareBuffer
            // 与
            // mGainmap
            if (screenshotBuffer is AutoCloseable) {
                try {
                    screenshotBuffer.close()
                } catch (_: Throwable) {}
                return
            }
            // Android 15/16 及 HyperOS 4 非 AutoCloseable：除主缓冲区外，HDR 场景须同步关闭 mGainmap
            val hw =
                try {
                    extractHardwareBuffer(screenshotBuffer)
                } catch (_: Throwable) {
                    null
                }
            if (hw != null) {
                closeHardwareBufferQuietly(hw)
            }
            val gainmap =
                try {
                    ReflectMatcher.findField(
                            screenshotBuffer.javaClass,
                            ReflectMatcher.FieldQuery(listOf("mGainmap")),
                        )
                        ?.get(screenshotBuffer)
                } catch (_: Throwable) {
                    null
                }
            if (gainmap != null && gainmap !== hw) {
                closeHardwareBufferQuietly(gainmap)
            }
        }

        private fun closeHardwareBufferQuietly(hwBuffer: Any) {
            try {
                if (hwBuffer is AutoCloseable) {
                    hwBuffer.close()
                    return
                }
                ReflectMatcher.findMethod(
                        hwBuffer.javaClass,
                        ReflectMatcher.MethodQuery(name = "close", exactParamTypes = emptyList()),
                    )
                    ?.invoke(hwBuffer)
            } catch (_: Throwable) {}
        }

        fun displaySizeViaGlobal(displayManagerGlobal: Any, displayId: Int): Pair<Int, Int>? {
            val getInfo =
                ReflectMatcher.findMethod(
                    displayManagerGlobal.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "getDisplayInfo",
                        exactParamTypes = listOf(Int::class.javaPrimitiveType),
                    ),
                )
                    ?: throw ActionException(
                        ERR_NO_SERVICE,
                        "DisplayManagerGlobal.getDisplayInfo not found",
                    )
            val info = invokeReflect(getInfo, displayManagerGlobal, displayId) ?: return null
            val w =
                ReflectMatcher.findField(
                        info.javaClass,
                        ReflectMatcher.FieldQuery(
                            listOf("logicalWidth"),
                            Int::class.javaPrimitiveType,
                        ),
                    )
                    ?.getInt(info) ?: return null
            val h =
                ReflectMatcher.findField(
                        info.javaClass,
                        ReflectMatcher.FieldQuery(
                            listOf("logicalHeight"),
                            Int::class.javaPrimitiveType,
                        ),
                    )
                    ?.getInt(info) ?: return null
            return if (w > 0 && h > 0) w to h else null
        }

        fun opToDefaultMode(opCode: Int): Int {
            val m =
                ReflectMatcher.findMethod(
                    AppOpsManager::class.java,
                    ReflectMatcher.MethodQuery(
                        name = "opToDefaultMode",
                        returnType = Int::class.javaPrimitiveType,
                        exactParamTypes = listOf(Int::class.javaPrimitiveType),
                    ),
                )
            if (m != null) {
                val v = runCatching { invokeReflect(m, null, opCode) as? Int }.getOrNull()
                if (v != null) return v
            }
            // Android 15–17 TAKE_AUDIO_FOCUS 默认模式回退值（仅反射不可用时兜底）
            return if (opCode == OP_TAKE_AUDIO_FOCUS) AppOpsManager.MODE_FOREGROUND
            else AppOpsManager.MODE_ALLOWED
        }

        fun modeToName(mode: Int): String =
            when (mode) {
                AppOpsManager.MODE_ALLOWED -> "allow"
                AppOpsManager.MODE_IGNORED -> "ignore"
                AppOpsManager.MODE_ERRORED -> "deny"
                AppOpsManager.MODE_DEFAULT -> "default"
                AppOpsManager.MODE_FOREGROUND -> "foreground"
                else -> "mode_$mode"
            }

        fun modeFromName(name: String): Int? =
            when (name.lowercase()) {
                "allow" -> AppOpsManager.MODE_ALLOWED
                "ignore" -> AppOpsManager.MODE_IGNORED
                "deny" -> AppOpsManager.MODE_ERRORED
                "default" -> AppOpsManager.MODE_DEFAULT
                "foreground" -> AppOpsManager.MODE_FOREGROUND
                else -> null
            }

        internal fun encodeTasksTsv(tasks: List<RootTask>): String {
            if (tasks.isEmpty()) return ""
            val sb = StringBuilder()
            for (t in tasks) {
                sb.append(t.id)
                    .append('\t')
                    .append(t.displayId)
                    .append('\t')
                    .append(if (t.visible) '1' else '0')
                    .append('\t')
                    .append(t.packageName.orEmpty().replace('\t', ' ').replace('\n', ' '))
                    .append('\t')
                    .append(t.topActivity.orEmpty().replace('\t', ' ').replace('\n', ' '))
                    .append('\n')
            }
            return Base64.getEncoder().encodeToString(sb.toString().toByteArray(Charsets.UTF_8))
        }

        internal fun decodeTasksTsv(payload: String): List<RootTask> {
            if (payload.isEmpty()) return emptyList()
            val text = String(Base64.getDecoder().decode(payload), Charsets.UTF_8)
            val out = ArrayList<RootTask>()
            for (line in text.lineSequence()) {
                if (line.isEmpty()) continue
                val parts = line.split('\t')
                if (parts.size < 5) continue
                val id = parts[0].toIntOrNull() ?: continue
                val displayId = parts[1].toIntOrNull() ?: continue
                val visible = parts[2] == "1"
                val pkg = parts[3].takeIf { it.isNotEmpty() }
                val top = parts[4].takeIf { it.isNotEmpty() }
                out += RootTask(id, displayId, pkg, visible, top)
            }
            return out
        }

        private fun invokeClipboard(
            service: Any,
            name: String,
            callingPkg: String,
            clip: ClipData?,
        ): Any? {
            val method =
                ReflectMatcher.findMethod(
                    service.javaClass,
                    ReflectMatcher.MethodQuery(name = name),
                ) ?: throw ActionException(ERR_NO_SERVICE, "IClipboard.$name not found")
            var strings = 0
            val arguments =
                method.parameterTypes.map { type ->
                    when (type) {
                        ClipData::class.java -> clip
                        String::class.java -> if (strings++ == 0) callingPkg else null
                        Int::class.javaPrimitiveType -> 0
                        Boolean::class.javaPrimitiveType -> false
                        else -> null
                    }
                }
            return invokeReflect(method, service, *arguments.toTypedArray())
        }

        private fun extractOpMode(pkgOpsList: List<*>?, targetOp: Int): Int? {
            if (pkgOpsList.isNullOrEmpty()) return null
            for (pkgOps in pkgOpsList) {
                if (pkgOps == null) continue
                val getOps =
                    ReflectMatcher.findMethod(
                        pkgOps.javaClass,
                        ReflectMatcher.MethodQuery(name = "getOps", exactParamTypes = emptyList()),
                    ) ?: continue
                val ops = invokeReflect(getOps, pkgOps) as? List<*> ?: continue
                for (entry in ops) {
                    if (entry == null) continue
                    val op = readOpInt(entry) ?: continue
                    if (op != targetOp) continue
                    val getMode =
                        ReflectMatcher.findMethod(
                            entry.javaClass,
                            ReflectMatcher.MethodQuery(
                                name = "getMode",
                                exactParamTypes = emptyList(),
                            ),
                        ) ?: continue
                    return invokeReflect(getMode, entry) as? Int
                }
            }
            return null
        }

        private fun readOpInt(entry: Any): Int? {
            val getOp =
                ReflectMatcher.findMethod(
                    entry.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "getOp",
                        returnType = Int::class.javaPrimitiveType,
                        exactParamTypes = emptyList(),
                    ),
                )
            if (getOp != null) return invokeReflect(getOp, entry) as? Int
            val field =
                ReflectMatcher.findField(
                    entry.javaClass,
                    ReflectMatcher.FieldQuery(listOf("mOp", "op"), Int::class.javaPrimitiveType),
                )
            return field?.getInt(entry)
        }

        private fun componentToString(comp: Any?): String? {
            if (comp == null) return null
            if (comp is ComponentName) {
                return runCatching { comp.flattenToString() }
                    .getOrNull()
                    ?.takeIf { it.isNotEmpty() }
            }
            val m =
                ReflectMatcher.findMethod(
                    comp.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "flattenToString",
                        exactParamTypes = emptyList(),
                    ),
                )
            return (m?.let { invokeReflect(it, comp) } as? String)?.takeIf { it.isNotEmpty() }
                ?: comp.toString().takeIf { '/' in it }
        }

        private fun componentPackage(comp: Any?): String? {
            if (comp == null) return null
            if (comp is ComponentName) {
                return runCatching { comp.packageName }.getOrNull()?.takeIf { it.isNotEmpty() }
            }
            val m =
                ReflectMatcher.findMethod(
                    comp.javaClass,
                    ReflectMatcher.MethodQuery(
                        name = "getPackageName",
                        exactParamTypes = emptyList(),
                    ),
                )
            return (m?.let { invokeReflect(it, comp) } as? String)?.takeIf { it.isNotEmpty() }
                ?: componentToString(comp)?.substringBefore('/')?.takeIf { it.isNotEmpty() }
        }

        private fun defaultPrimitive(type: Class<*>): Any? =
            when (type) {
                Boolean::class.javaPrimitiveType -> false
                Int::class.javaPrimitiveType -> 0
                Long::class.javaPrimitiveType -> 0L
                Float::class.javaPrimitiveType -> 0f
                Double::class.javaPrimitiveType -> 0.0
                Short::class.javaPrimitiveType -> 0.toShort()
                Byte::class.javaPrimitiveType -> 0.toByte()
                Char::class.javaPrimitiveType -> '\u0000'
                else -> null
            }

        private fun invokeReflect(
            method: java.lang.reflect.Method,
            receiver: Any?,
            vararg args: Any?,
        ): Any? {
            try {
                return method.invoke(receiver, *args)
            } catch (ite: InvocationTargetException) {
                val cause = ite.targetException ?: ite
                if (cause is ActionException) throw cause
                if (cause is SecurityException) {
                    throw ActionException(ERR_PERM, cause.message ?: cause.toString(), cause)
                }
                throw ActionException(
                    ERR_RUNTIME,
                    "${cause.javaClass.simpleName}: ${cause.message.orEmpty()}",
                    cause,
                )
            } catch (se: SecurityException) {
                throw ActionException(ERR_PERM, se.message ?: se.toString(), se)
            } catch (ae: ActionException) {
                throw ae
            } catch (t: Throwable) {
                throw ActionException(
                    ERR_RUNTIME,
                    "${t.javaClass.simpleName}: ${t.message.orEmpty()}",
                    t,
                )
            }
        }
    }
}
