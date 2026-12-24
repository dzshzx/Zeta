package com.dzshzx.zeta.phone

import android.content.AttributionSource
import android.content.Context
import android.hardware.display.VirtualDisplay
import android.hardware.display.VirtualDisplayConfig
import android.os.Binder
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.Process
import android.os.SystemClock
import android.system.Os
import android.util.Log
import android.view.InputDevice
import android.view.InputEvent
import android.view.KeyCharacterMap
import android.view.KeyEvent
import android.view.MotionEvent
import android.view.Surface
import java.io.BufferedReader
import java.io.InputStreamReader
import kotlin.concurrent.thread
import kotlin.system.exitProcess

/**
 * 后台屏幕的 root 辅助进程。不在 Zeta 的进程里运行：[VirtualScreen] 经 su 用 app_process 启动它， CLASSPATH 指向 Zeta 自己的 APK：
 *
 * 1. 以 root 身份经 Zeta 的 [VdSurfaceProvider] 取回 Zeta 进程里 ImageReader 的 Surface（凭一次性 token）；
 * 2. 降到 system 身份，建一块受信任的虚拟屏，画面直接进那个 Surface： 有自己的焦点、不抢主屏焦点、锁屏时照常可用、不弹输入法（也不退到主屏弹）；
 * 3. 把它固定成竖屏（见 [lockPortrait]），打出 `VD_READY:<displayId>`，然后一直持有它，直到标准输入关闭或收到 `release`。
 *
 * 其间标准输入可以发 `sleep` / `wake`：摘下 / 装回 Surface。摘下后虚拟屏的状态变成 OFF，窗口管理给它加上
 * “Display-off”睡眠令牌，屏上的应用像熄屏一样停到 STOPPED，不再绘制；任务和页面都留在这块屏上。 装回去就恢复 RESUMED，几十毫秒出第一帧。回 `VD_ASLEEP` /
 * `VD_AWAKE`，失败回 `VD_ERR:<原因>`。
 *
 * Zeta 进程没了，管道随之断开，虚拟屏也就释放了；屏上的应用界面随屏销毁，不会被系统挪到主屏前台去打扰用户。
 *
 * 参数：authority token 宽 高 密度
 */
object VdHelper {
    const val READY = "VD_READY:"
    const val STAGE = "VD_STAGE:"
    const val ERROR = "VD_ERR:"
    const val ASLEEP = "VD_ASLEEP"
    const val AWAKE = "VD_AWAKE"
    const val MOVED = "VD_MOVED"
    const val INJECTED = "VD_OK"
    const val NAME = "zeta-background"
    const val INPUT_ONLY_ARG = "--input-only"
    const val INPUT_READY_TAG = "input"

    // DisplayManager.VIRTUAL_DISPLAY_FLAG_*；其中 DESTROY_CONTENT_ON_REMOVAL 防止释放时屏上的应用被系统挪到主屏最上面
    private const val FLAGS =
        (1 shl 0) or // PUBLIC
            (1 shl 3) or // OWN_CONTENT_ONLY
            (1 shl 6) or // SUPPORTS_TOUCH
            (1 shl 8) or // DESTROY_CONTENT_ON_REMOVAL
            (1 shl 10) or // TRUSTED
            (1 shl 11) or // OWN_DISPLAY_GROUP
            (1 shl 12) or // ALWAYS_UNLOCKED
            (1 shl 13) or // TOUCH_FEEDBACK_DISABLED
            (1 shl 14) or // OWN_FOCUS
            (1 shl 16) // STEAL_TOP_FOCUS_DISABLED

    // Display.FLAG_TRUSTED | FLAG_OWN_FOCUS | FLAG_STEAL_TOP_FOCUS_DISABLED：少一个就不能保证不打扰主屏
    private const val REQUIRED_DISPLAY_FLAGS = (1 shl 7) or (1 shl 11) or (1 shl 12)

    private const val IME_POLICY_HIDE = 2
    private const val FIXED_TO_USER_ROTATION_ENABLED = 2

    // 静态强引用：防止等待期间被回收而提前销毁虚拟屏；Surface 休眠时也留着，唤醒时装回去
    @Volatile private var display: VirtualDisplay? = null
    @Volatile private var surface: Surface? = null

    private data class ActiveDown(
        val displayId: Int,
        val downTime: Long,
        val x: Float,
        val y: Float,
    )

    // 记录未抬起的触摸，异常中断或管道 EOF 时自动补发 ACTION_CANCEL 防止主屏死锁在“按住态”
    private val activeDownLock = Any()
    private var activeDown: ActiveDown? = null
    @Volatile private var stopping = false

    // prepareMainLooper、setuid 在应用里不该用，但这里正是在应用之外以 root 运行
    @Suppress("DEPRECATION")
    @JvmStatic
    fun main(args: Array<String>) {
        val inputOnly = args.firstOrNull() == INPUT_ONLY_ARG
        try {
            val uid = Process.myUid()
            if (uid != Process.ROOT_UID && uid != Process.SYSTEM_UID) fail("needs root, uid=$uid")
            if (inputOnly) {
                if (Process.myUid() == Process.ROOT_UID) Os.setuid(Process.SYSTEM_UID)
                println(READY + INPUT_READY_TAG)
                System.out.flush()
                runCommandLoop(main = null)
                cancelActiveDown()
                exitProcess(0)
            }
            if (args.size < 5) fail("usage: authority token width height dpi")
            val t0 = SystemClock.elapsedRealtime()
            fun stage(name: String) {
                println("$STAGE$name(${SystemClock.elapsedRealtime() - t0}ms)")
                System.out.flush()
            }
            stage("main")
            if (Looper.getMainLooper() == null) Looper.prepareMainLooper()
            val width = args[2].toInt().coerceIn(320, 4096)
            val height = args[3].toInt().coerceIn(320, 4096)
            val dpi = args[4].toInt().coerceIn(120, 960)
            val displayName = resolveDisplayName(args)

            val target = acquireSurface(args[0], args[1]) ?: fail("surface unavailable")
            surface = target
            stage("surface")
            // system 身份才过得了 ADD_TRUSTED_DISPLAY 的校验
            if (Process.myUid() == Process.ROOT_UID) Os.setuid(Process.SYSTEM_UID)
            val created = create(target, width, height, dpi, displayName)
            stage("display")
            display = created
            val id = created.display.displayId
            val flags = created.display.flags
            if (id <= 0 || flags and REQUIRED_DISPLAY_FLAGS != REQUIRED_DISPLAY_FLAGS) {
                release()
                fail(
                    "display $id flags=0x${Integer.toHexString(flags)} lacks trusted/own-focus/no-steal",
                )
            }
            hideIme(id)?.let { problem ->
                release()
                fail(problem)
            }
            lockPortrait(id, displayName)
            stage("configured")
            println(READY + id)
            System.out.flush()
        } catch (t: Throwable) {
            val cause = (t as? java.lang.reflect.InvocationTargetException)?.cause ?: t
            println(ERROR + cause)
            System.out.flush()
            exitProcess(1)
        }

        val main = Handler(Looper.getMainLooper())
        thread(name = "vd-stdin", isDaemon = true) {
            runCommandLoop(main)
            cancelActiveDown()
            main.post {
                release()
                exitProcess(0)
            }
        }
        Looper.loop()
    }

    private fun runCommandLoop(main: Handler?) {
        val tasks = java.util.concurrent.LinkedBlockingQueue<() -> Unit>()
        val worker =
            thread(name = "vd-inject", isDaemon = true) {
                while (!stopping) {
                    val task =
                        try {
                            tasks.take()
                        } catch (_: InterruptedException) {
                            break
                        }
                    if (stopping) break
                    try {
                        task()
                    } catch (_: InterruptedException) {
                        break
                    } finally {
                        if (stopping) cancelActiveDown()
                    }
                }
                cancelActiveDown()
            }
        try {
            val input = BufferedReader(InputStreamReader(System.`in`, Charsets.UTF_8))
            while (true) {
                val line = input.readLine() ?: break
                val trimmed = line.trim()
                when {
                    trimmed == "release" -> break
                    trimmed == "sleep" && main != null ->
                        main.post { reply(ASLEEP) { setSurface(null) } }
                    // 先在外面取出留着的那份：lambda 里的 surface 会解析成 VirtualDisplay.getSurface()，休眠后是 null
                    trimmed == "wake" && main != null ->
                        main.post {
                            val retained = surface
                            reply(AWAKE) { setSurface(retained ?: fail("no surface")) }
                        }
                    trimmed.startsWith("move ") && main != null -> {
                        val parts = trimmed.split(' ')
                        val taskId = parts.getOrNull(1)?.toIntOrNull()
                        val targetDisplay = parts.getOrNull(2)?.toIntOrNull()
                        main.post {
                            replyAction(MOVED) {
                                if (taskId == null || targetDisplay == null) {
                                    fail("bad move args: $trimmed")
                                }
                                moveTaskViaAtm(taskId, targetDisplay)
                            }
                        }
                    }
                    trimmed.startsWith("tap_d ") || trimmed.startsWith("tap ") -> {
                        val parts = trimmed.split(' ')
                        val explicit = parts[0] == "tap_d"
                        val off = if (explicit) 2 else 1
                        val x = parts.getOrNull(off)?.toFloatOrNull()
                        val y = parts.getOrNull(off + 1)?.toFloatOrNull()
                        val duration =
                            (parts.getOrNull(off + 2)?.toLongOrNull() ?: if (explicit) 25L else 30L)
                                .coerceIn(5L, 5000L)
                        tasks.offer {
                            replyAction(INJECTED) {
                                val targetDisplay =
                                    if (explicit) parts.getOrNull(1)?.toIntOrNull()
                                    else display?.display?.displayId ?: fail("no display")
                                if (targetDisplay == null || x == null || y == null) {
                                    fail("bad ${parts[0]} args: $trimmed")
                                }
                                injectTap(targetDisplay, x, y, duration)
                            }
                        }
                    }
                    trimmed.startsWith("swipe_d ") || trimmed.startsWith("swipe ") -> {
                        val parts = trimmed.split(' ')
                        val explicit = parts[0] == "swipe_d"
                        val off = if (explicit) 2 else 1
                        val x1 = parts.getOrNull(off)?.toFloatOrNull()
                        val y1 = parts.getOrNull(off + 1)?.toFloatOrNull()
                        val x2 = parts.getOrNull(off + 2)?.toFloatOrNull()
                        val y2 = parts.getOrNull(off + 3)?.toFloatOrNull()
                        val duration =
                            (parts.getOrNull(off + 4)?.toLongOrNull() ?: 220L).coerceIn(30L, 5000L)
                        val pressMs =
                            (parts.getOrNull(off + 5)?.toLongOrNull() ?: 0L).coerceIn(0L, 5000L)
                        val holdMs =
                            (parts.getOrNull(off + 6)?.toLongOrNull() ?: 0L).coerceIn(0L, 5000L)
                        tasks.offer {
                            replyAction(INJECTED) {
                                val targetDisplay =
                                    if (explicit) parts.getOrNull(1)?.toIntOrNull()
                                    else display?.display?.displayId ?: fail("no display")
                                if (
                                    targetDisplay == null ||
                                        x1 == null ||
                                        y1 == null ||
                                        x2 == null ||
                                        y2 == null
                                ) {
                                    fail("bad ${parts[0]} args: $trimmed")
                                }
                                injectSwipe(
                                    targetDisplay,
                                    x1,
                                    y1,
                                    x2,
                                    y2,
                                    duration,
                                    pressMs,
                                    holdMs,
                                )
                            }
                        }
                    }
                    trimmed.startsWith("key_d ") || trimmed.startsWith("key ") -> {
                        val parts = trimmed.split(' ')
                        val explicit = parts[0] == "key_d"
                        val off = if (explicit) 2 else 1
                        val code = parts.getOrNull(off)?.toIntOrNull()
                        tasks.offer {
                            replyAction(INJECTED) {
                                val targetDisplay =
                                    if (explicit) parts.getOrNull(1)?.toIntOrNull()
                                    else display?.display?.displayId ?: fail("no display")
                                if (targetDisplay == null || code == null) {
                                    fail("bad ${parts[0]} args: $trimmed")
                                }
                                injectKey(targetDisplay, code)
                            }
                        }
                    }
                }
            }
        } catch (_: Throwable) {
            // 管道断开按释放处理
        } finally {
            stopping = true
            worker.interrupt()
            runCatching { worker.join(500L) }
            cancelActiveDown()
        }
    }

    private fun setActiveDown(value: ActiveDown?) {
        synchronized(activeDownLock) { activeDown = value }
    }

    private fun hasActiveDown(): Boolean = synchronized(activeDownLock) { activeDown != null }

    private fun cancelActiveDown() {
        val held =
            synchronized(activeDownLock) {
                val cur = activeDown ?: return
                activeDown = null
                cur
            }
        val now = SystemClock.uptimeMillis()
        val cancel =
            MotionEvent.obtain(held.downTime, now, MotionEvent.ACTION_CANCEL, held.x, held.y, 0)
                .apply { source = InputDevice.SOURCE_TOUCHSCREEN }
        try {
            runCatching { injectEvent(held.displayId, cancel) }
        } finally {
            cancel.recycle()
        }
    }

    private fun fail(message: String): Nothing = throw IllegalStateException(message)

    private fun reply(ok: String, action: VirtualDisplay.() -> Unit) {
        val error = runCatching { (display ?: fail("no display")).action() }.exceptionOrNull()
        println(if (error == null) ok else ERROR + error)
        System.out.flush()
    }

    private fun replyAction(ok: String, action: () -> Unit) {
        val error = runCatching(action).exceptionOrNull()
        val cause = (error as? java.lang.reflect.InvocationTargetException)?.cause ?: error
        println(if (cause == null) ok else ERROR + cause)
        System.out.flush()
    }

    private val inputManager: Pair<Any, java.lang.reflect.Method> by lazy {
        val cls =
            Class.forName(
                if (Build.VERSION.SDK_INT >= 34) "android.hardware.input.InputManagerGlobal"
                else "android.hardware.input.InputManager",
            )
        val inst = cls.getMethod("getInstance").invoke(null) ?: fail("no InputManager instance")
        val method =
            cls.getMethod("injectInputEvent", InputEvent::class.java, Int::class.javaPrimitiveType)
        inst to method
    }

    private val setDisplayIdMethod: java.lang.reflect.Method? by lazy {
        runCatching {
            InputEvent::class.java.getMethod("setDisplayId", Int::class.javaPrimitiveType)
        }
            .getOrNull()
    }

    private fun injectEvent(displayId: Int, event: InputEvent): Boolean {
        setDisplayIdMethod?.invoke(event, displayId)
        val (inst, method) = inputManager
        // MotionEvent 与 KeyEvent 统一走 mode = 0 (INJECT_INPUT_EVENT_MODE_ASYNC) 防目标 App ANR 时同步阻塞 5s
        // 触发超时误判
        return method.invoke(inst, event, 0) == true
    }

    private fun injectTap(displayId: Int, x: Float, y: Float, durationMs: Long) {
        val downTime = SystemClock.uptimeMillis()
        val down =
            MotionEvent.obtain(downTime, downTime, MotionEvent.ACTION_DOWN, x, y, 0).apply {
                source = InputDevice.SOURCE_TOUCHSCREEN
            }
        try {
            if (!injectEvent(displayId, down)) fail("inject down failed")
            setActiveDown(ActiveDown(displayId, downTime, x, y))
        } finally {
            down.recycle()
        }
        try {
            if (durationMs > 0) Thread.sleep(durationMs)
            val upTime = SystemClock.uptimeMillis()
            val up =
                MotionEvent.obtain(downTime, upTime, MotionEvent.ACTION_UP, x, y, 0).apply {
                    source = InputDevice.SOURCE_TOUCHSCREEN
                }
            try {
                if (!injectEvent(displayId, up)) fail("inject up failed")
                setActiveDown(null)
            } finally {
                up.recycle()
            }
        } finally {
            if (hasActiveDown()) cancelActiveDown()
        }
    }

    private fun injectSwipe(
        displayId: Int,
        x1: Float,
        y1: Float,
        x2: Float,
        y2: Float,
        durationMs: Long,
        pressMs: Long = 0L,
        holdMs: Long = 0L,
    ) {
        val downTime = SystemClock.uptimeMillis()
        val down =
            MotionEvent.obtain(downTime, downTime, MotionEvent.ACTION_DOWN, x1, y1, 0).apply {
                source = InputDevice.SOURCE_TOUCHSCREEN
            }
        try {
            if (!injectEvent(displayId, down)) fail("inject swipe down failed")
            setActiveDown(ActiveDown(displayId, downTime, x1, y1))
        } finally {
            down.recycle()
        }
        try {
            if (pressMs > 0L) Thread.sleep(pressMs)
            val moveStart = SystemClock.uptimeMillis()
            val steps = (durationMs / 16L).toInt().coerceIn(3, 60)
            for (i in 1..steps) {
                val targetTime = moveStart + durationMs * i / steps
                val sleepMs = targetTime - SystemClock.uptimeMillis()
                if (sleepMs > 0) Thread.sleep(sleepMs)
                val frac = i.toFloat() / steps.toFloat()
                val cx = x1 + (x2 - x1) * frac
                val cy = y1 + (y2 - y1) * frac
                val now = SystemClock.uptimeMillis()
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
            if (holdMs > 0L) Thread.sleep(holdMs)
            val upTime = SystemClock.uptimeMillis()
            val up =
                MotionEvent.obtain(downTime, upTime, MotionEvent.ACTION_UP, x2, y2, 0).apply {
                    source = InputDevice.SOURCE_TOUCHSCREEN
                }
            try {
                if (!injectEvent(displayId, up)) fail("inject swipe up failed")
                setActiveDown(null)
            } finally {
                up.recycle()
            }
        } finally {
            if (hasActiveDown()) cancelActiveDown()
        }
    }

    private fun injectKey(displayId: Int, keyCode: Int) {
        val now = SystemClock.uptimeMillis()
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
        if (!injectEvent(displayId, down) || !injectEvent(displayId, up)) {
            fail("inject key $keyCode failed")
        }
    }

    /** 二级移交：借辅助进程 system 身份直调 IActivityTaskManager 将任务栈迁往目标屏幕。 */
    private fun moveTaskViaAtm(taskId: Int, targetDisplayId: Int) {
        val atm =
            runCatching {
                Class.forName("android.app.ActivityTaskManager")
                    .getMethod("getService")
                    .invoke(null)
            }
                .getOrNull()
                ?: run {
                    val binder =
                        Class.forName("android.os.ServiceManager")
                            .getMethod("getService", String::class.java)
                            .invoke(null, "activity_task") as? IBinder
                            ?: fail("no activity_task service")
                    Class.forName("android.app.IActivityTaskManager\$Stub")
                        .getMethod("asInterface", IBinder::class.java)
                        .invoke(null, binder) ?: fail("no IActivityTaskManager")
                }
        val methods = atm.javaClass.methods
        val moveRoot = methods.firstOrNull {
            it.name == "moveRootTaskToDisplay" &&
                it.parameterCount == 2 &&
                it.parameterTypes[0] == Int::class.javaPrimitiveType &&
                it.parameterTypes[1] == Int::class.javaPrimitiveType
        }
        if (moveRoot != null) {
            moveRoot.invoke(atm, taskId, targetDisplayId)
            return
        }
        val moveStack =
            methods.firstOrNull {
                it.name == "moveStackToDisplay" &&
                    it.parameterCount == 2 &&
                    it.parameterTypes[0] == Int::class.javaPrimitiveType &&
                    it.parameterTypes[1] == Int::class.javaPrimitiveType
            } ?: fail("no moveRootTaskToDisplay/moveStackToDisplay on ATM")
        moveStack.invoke(atm, taskId, targetDisplayId)
    }

    private fun release() {
        runCatching { display?.release() }
        runCatching { surface?.release() }
        display = null
        surface = null
    }

    /** 以 root 身份连上 Zeta 的 [VdSurfaceProvider]，凭 token 取回 Surface。 */
    private fun acquireSurface(authority: String, token: String): Surface? {
        val am =
            Class.forName("android.app.ActivityManager").getMethod("getService").invoke(null)
                ?: return null
        val iam = Class.forName("android.app.IActivityManager")
        val binder: IBinder = Binder()
        val holder =
            iam.getMethod(
                    "getContentProviderExternal",
                    String::class.java,
                    Int::class.javaPrimitiveType,
                    IBinder::class.java,
                    String::class.java,
                )
                .invoke(am, authority, 0, binder, "ZetaBackgroundScreen") ?: return null
        try {
            val provider = holder.javaClass.getField("provider").get(holder) ?: return null
            val call =
                Class.forName("android.content.IContentProvider").methods.firstOrNull {
                    it.name == "call" && it.parameterCount == 5
                } ?: return null
            val attribution =
                AttributionSource.Builder(Process.myUid()).setPackageName("root").build()
            val reply =
                call.invoke(provider, attribution, authority, VdSurfaceProvider.METHOD, token, null)
                    as? Bundle ?: return null
            reply.classLoader = Surface::class.java.classLoader
            return reply.getParcelable(VdSurfaceProvider.EXTRA_SURFACE, Surface::class.java)
        } finally {
            runCatching {
                iam.getMethod(
                        "removeContentProviderExternalAsUser",
                        String::class.java,
                        IBinder::class.java,
                        Int::class.javaPrimitiveType,
                    )
                    .invoke(am, authority, binder, 0)
            }
        }
    }

    /** 解析可选的第 6 个参数作为虚拟屏名（用于区分正式版与测试版，未传时默认 [NAME]）。 */
    internal fun resolveDisplayName(args: Array<String>): String =
        args.getOrNull(5)?.trim()?.takeIf { it.isNotEmpty() } ?: NAME

    private fun create(
        surface: Surface,
        width: Int,
        height: Int,
        dpi: Int,
        displayName: String = NAME,
    ): VirtualDisplay {
        val activityThread = Class.forName("android.app.ActivityThread")
        val thread = activityThread.getMethod("systemMain").invoke(null)
        val context = activityThread.getMethod("getSystemContext").invoke(thread) as Context
        val config =
            VirtualDisplayConfig.Builder(displayName, width, height, dpi)
                .setSurface(surface)
                .setFlags(FLAGS)
                .build()
        val globalClass = Class.forName("android.hardware.display.DisplayManagerGlobal")
        val global = globalClass.getMethod("getInstance").invoke(null)
        val method =
            globalClass.methods.firstOrNull {
                it.name == "createVirtualDisplay" &&
                    it.parameterCount >= 3 &&
                    it.parameterTypes[0] == Context::class.java &&
                    it.parameterTypes[2] == VirtualDisplayConfig::class.java
            }
                ?: fail(
                    "no DisplayManagerGlobal.createVirtualDisplay(Context, MediaProjection, VirtualDisplayConfig, ...)",
                )
        val arguments = arrayOfNulls<Any?>(method.parameterCount)
        arguments[0] = context
        arguments[2] = config
        return method.invoke(global, *arguments) as? VirtualDisplay
            ?: fail("createVirtualDisplay returned null")
    }

    private fun windowManager(): Any? {
        val binder =
            Class.forName("android.os.ServiceManager")
                .getMethod("getService", String::class.java)
                .invoke(null, "window") as? IBinder ?: return null
        return Class.forName("android.view.IWindowManager\$Stub")
            .getMethod("asInterface", IBinder::class.java)
            .invoke(null, binder)
    }

    /**
     * 固定竖屏：不跟着应用要的方向转。不固定的话，只能横屏的应用（游戏、Steam Link 之类）一打开，这块屏就转成横的， 画面却还是竖的
     * Surface，截图里整个应用横躺着。固定以后这类应用按系统的兼容方式在竖屏里留边显示。 做法同 `cmd window fixed-to-user-rotation -d <屏>
     * enabled` 加 `cmd window user-rotation -d <屏> lock 0`。 做不成不算建屏失败，只记一条日志。
     */
    private fun lockPortrait(displayId: Int, displayName: String = NAME) {
        val failure =
            runCatching {
                val wms = windowManager() ?: fail("no window manager")
                val methods = wms.javaClass.methods
                // IWindowManager.FIXED_TO_USER_ROTATION_ENABLED = 2：只按“用户方向”转，不理会应用要的方向
                (methods.firstOrNull {
                        it.name == "setFixedToUserRotation" && it.parameterCount == 2
                    } ?: fail("no setFixedToUserRotation"))
                    .invoke(wms, displayId, FIXED_TO_USER_ROTATION_ENABLED)
                // 用户方向锁在 0（竖屏）。Android 15 起多一个 caller 参数
                val freeze = methods.firstOrNull {
                    it.name == "freezeDisplayRotation" && it.parameterCount == 3
                }
                if (freeze != null) {
                    freeze.invoke(wms, displayId, Surface.ROTATION_0, displayName)
                } else {
                    (methods.firstOrNull {
                            it.name == "freezeDisplayRotation" && it.parameterCount == 2
                        } ?: fail("no freezeDisplayRotation"))
                        .invoke(wms, displayId, Surface.ROTATION_0)
                }
            }
                .exceptionOrNull() ?: return
        val cause = (failure as? java.lang.reflect.InvocationTargetException)?.cause ?: failure
        Log.w(displayName, "display $displayId: could not lock portrait: $cause")
    }

    /** 这块屏上不弹输入法，也不退到主屏去弹。刚建好的屏在窗口管理那边可能还没就绪，稍等重试几次。返回失败原因。 */
    private fun hideIme(displayId: Int): String? {
        val wms = windowManager() ?: return "no window manager"
        val set =
            wms.javaClass.methods.firstOrNull {
                it.name == "setDisplayImePolicy" && it.parameterCount == 2
            } ?: return "no setDisplayImePolicy"
        val get =
            wms.javaClass.methods.firstOrNull {
                it.name == "getDisplayImePolicy" && it.parameterCount == 1
            } ?: return "no getDisplayImePolicy"
        var actual: Any? = null
        for (delay in longArrayOf(0, 15, 30, 50)) {
            if (delay > 0) Thread.sleep(delay)
            set.invoke(wms, displayId, IME_POLICY_HIDE)
            actual = get.invoke(wms, displayId)
            if (actual == IME_POLICY_HIDE) return null
        }
        return "ime policy=$actual"
    }
}
