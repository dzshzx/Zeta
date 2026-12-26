package com.dzshzx.zeta.phone

import android.content.AttributionSource
import android.content.Context
import android.hardware.display.VirtualDisplay
import android.hardware.display.VirtualDisplayConfig
import android.os.Binder
import android.os.Bundle
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.Process
import android.os.SystemClock
import android.system.Os
import android.util.Log
import android.view.Surface
import java.io.BufferedReader
import java.io.InputStreamReader
import java.util.Base64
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

    // DisplayManager.VIRTUAL_DISPLAY_FLAG_*；其中 SECURE 允许在后台虚拟屏直接渲染 FLAG_SECURE 窗口，
    // DESTROY_CONTENT_ON_REMOVAL 防止释放时屏上的应用被系统挪到主屏最上面
    private const val FLAGS =
        (1 shl 0) or // PUBLIC
            (1 shl 2) or // SECURE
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
    internal const val REQUIRED_DISPLAY_FLAGS = (1 shl 7) or (1 shl 11) or (1 shl 12)

    private const val IME_POLICY_HIDE = 2
    private const val FIXED_TO_USER_ROTATION_ENABLED = 2

    // 静态强引用：防止等待期间被回收而提前销毁虚拟屏；Surface 休眠时也留着，唤醒时装回去
    @Volatile private var display: VirtualDisplay? = null
    @Volatile private var surface: Surface? = null

    private val actions: PrivilegedActions by lazy { PrivilegedActions() }
    private val stdoutLock = Any()
    @Volatile private var stopping = false

    // prepareMainLooper、setuid 在应用里不该用，但这里正是在应用之外以 root 运行
    @Suppress("DEPRECATION")
    @JvmStatic
    fun main(args: Array<String>) {
        try {
            val uid = Process.myUid()
            if (uid != Process.ROOT_UID && uid != Process.SYSTEM_UID) fail("needs root, uid=$uid")
            if (args.size < 5) fail("usage: authority token width height dpi")
            val t0 = SystemClock.elapsedRealtime()
            fun stage(name: String) {
                writeLine("$STAGE$name(${SystemClock.elapsedRealtime() - t0}ms)")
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
            writeLine(READY + id)
        } catch (t: Throwable) {
            val cause = (t as? java.lang.reflect.InvocationTargetException)?.cause ?: t
            writeLine(ERROR + cause)
            exitProcess(1)
        }

        val main = Handler(Looper.getMainLooper())
        thread(name = "vd-stdin", isDaemon = true) {
            runCommandLoop(main)
            actions.cancelActiveDown()
            main.post {
                release()
                exitProcess(0)
            }
        }
        Looper.loop()
    }

    private fun runCommandLoop(main: Handler) {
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
                        if (stopping) actions.cancelActiveDown()
                    }
                }
                actions.cancelActiveDown()
            }
        try {
            val input = BufferedReader(InputStreamReader(System.`in`, Charsets.UTF_8))
            while (true) {
                val line = input.readLine() ?: break
                val trimmed = line.trim()
                when {
                    trimmed == "release" -> break
                    trimmed == "sleep" -> main.post { reply(ASLEEP) { setSurface(null) } }
                    // 先在外面取出留着的那份：lambda 里的 surface 会解析成 VirtualDisplay.getSurface()，休眠后是 null
                    trimmed == "wake" ->
                        main.post {
                            val retained = surface
                            reply(AWAKE) { setSurface(retained ?: fail("no surface")) }
                        }
                    trimmed.startsWith("move ") -> {
                        val parts = trimmed.split(' ')
                        val taskId = parts.getOrNull(1)?.toIntOrNull()
                        val targetDisplay = parts.getOrNull(2)?.toIntOrNull()
                        main.post {
                            replyAction(MOVED) {
                                if (taskId == null || targetDisplay == null) {
                                    fail("bad move args: $trimmed")
                                }
                                actions.moveTask(taskId, targetDisplay)
                            }
                        }
                    }
                    trimmed.startsWith("tap ") -> {
                        val parts = trimmed.split(' ')
                        val x = parts.getOrNull(1)?.toFloatOrNull()
                        val y = parts.getOrNull(2)?.toFloatOrNull()
                        val duration =
                            (parts.getOrNull(3)?.toLongOrNull() ?: 30L).coerceIn(5L, 5000L)
                        tasks.offer {
                            replyAction(INJECTED) {
                                val targetDisplay =
                                    display?.display?.displayId ?: fail("no display")
                                if (x == null || y == null) {
                                    fail("bad tap args: $trimmed")
                                }
                                actions.injectTap(targetDisplay, x, y, duration)
                            }
                        }
                    }
                    trimmed.startsWith("multi_tap ") -> {
                        val parts = trimmed.split(' ')
                        val x = parts.getOrNull(1)?.toFloatOrNull()
                        val y = parts.getOrNull(2)?.toFloatOrNull()
                        val count = parts.getOrNull(3)?.toIntOrNull()
                        val gapMs =
                            (parts.getOrNull(4)?.toLongOrNull() ?: MultiTap.GAP_MS).coerceIn(
                                10L,
                                500L,
                            )
                        val tapMs =
                            (parts.getOrNull(5)?.toLongOrNull() ?: MultiTap.TAP_MS).coerceIn(
                                5L,
                                500L,
                            )
                        tasks.offer {
                            replyAction(INJECTED) {
                                val targetDisplay =
                                    display?.display?.displayId ?: fail("no display")
                                if (x == null || y == null || count == null) {
                                    fail("bad multi_tap args: $trimmed")
                                }
                                actions.injectMultiTap(targetDisplay, x, y, count, gapMs, tapMs)
                            }
                        }
                    }
                    trimmed.startsWith("swipe ") -> {
                        val parts = trimmed.split(' ')
                        val x1 = parts.getOrNull(1)?.toFloatOrNull()
                        val y1 = parts.getOrNull(2)?.toFloatOrNull()
                        val x2 = parts.getOrNull(3)?.toFloatOrNull()
                        val y2 = parts.getOrNull(4)?.toFloatOrNull()
                        val duration =
                            (parts.getOrNull(5)?.toLongOrNull() ?: 220L).coerceIn(30L, 5000L)
                        val pressMs = (parts.getOrNull(6)?.toLongOrNull() ?: 0L).coerceIn(0L, 5000L)
                        val holdMs = (parts.getOrNull(7)?.toLongOrNull() ?: 0L).coerceIn(0L, 5000L)
                        tasks.offer {
                            replyAction(INJECTED) {
                                val targetDisplay =
                                    display?.display?.displayId ?: fail("no display")
                                if (x1 == null || y1 == null || x2 == null || y2 == null) {
                                    fail("bad swipe args: $trimmed")
                                }
                                actions.injectSwipe(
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
                    trimmed.startsWith("key ") -> {
                        val parts = trimmed.split(' ')
                        val code = parts.getOrNull(1)?.toIntOrNull()
                        tasks.offer {
                            replyAction(INJECTED) {
                                val targetDisplay =
                                    display?.display?.displayId ?: fail("no display")
                                if (code == null) {
                                    fail("bad key args: $trimmed")
                                }
                                actions.injectKey(targetDisplay, code)
                            }
                        }
                    }
                    trimmed.startsWith("text_ascii ") -> {
                        val b64 = trimmed.substringAfter("text_ascii ").trim()
                        tasks.offer {
                            replyAction(INJECTED) {
                                val targetDisplay =
                                    display?.display?.displayId ?: fail("no display")
                                if (b64.isEmpty()) {
                                    fail("bad text_ascii args: $trimmed")
                                }
                                val text =
                                    try {
                                        String(Base64.getDecoder().decode(b64), Charsets.UTF_8)
                                    } catch (e: IllegalArgumentException) {
                                        throw PrivilegedActions.ActionException(
                                            PrivilegedActions.ERR_BAD_ARGS,
                                            "bad text_ascii base64",
                                            e,
                                        )
                                    }
                                actions.injectTextAscii(targetDisplay, text)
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
            try {
                worker.join(500L)
            } catch (_: Throwable) {}
            actions.cancelActiveDown()
        }
    }

    private fun writeLine(line: String) {
        synchronized(stdoutLock) {
            println(line)
            System.out.flush()
        }
    }

    private fun fail(message: String): Nothing = throw IllegalStateException(message)

    private fun reply(ok: String, action: VirtualDisplay.() -> Unit) {
        val error = runCatching { (display ?: fail("no display")).action() }.exceptionOrNull()
        writeLine(if (error == null) ok else ERROR + sanitizeLine(error.toString()))
    }

    private fun replyAction(ok: String, action: () -> Unit) {
        val error = runCatching(action).exceptionOrNull()
        val cause = (error as? java.lang.reflect.InvocationTargetException)?.cause ?: error
        val line =
            when (cause) {
                null -> ok
                is PrivilegedActions.ActionException ->
                    "$ERROR${cause.code}: ${sanitizeLine(cause.message.orEmpty())}"
                else -> ERROR + sanitizeLine(cause.toString())
            }
        writeLine(line)
    }

    private fun sanitizeLine(raw: String): String = raw.replace('\r', ' ').replace('\n', ' ').trim()

    private fun release() {
        try {
            display?.release()
        } catch (_: Throwable) {}
        try {
            surface?.release()
        } catch (_: Throwable) {}
        display = null
        surface = null
    }

    /** 根据当前进程 UID 选择 [AttributionSource] 包名：`SYSTEM_UID(1000)` 在 AppOps 校验下必须传 `"android"`。 */
    internal fun attributionPackageForUid(uid: Int): String =
        if (uid == Process.SYSTEM_UID) "android" else "root"

    /** 以 root/system 身份连上 Zeta 的 [VdSurfaceProvider]，凭 token 取回 Surface。 */
    internal fun acquireSurface(authority: String, token: String): Surface? {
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
            val uid = Process.myUid()
            val attribution =
                AttributionSource.Builder(uid).setPackageName(attributionPackageForUid(uid)).build()
            val reply =
                call.invoke(provider, attribution, authority, VdSurfaceProvider.METHOD, token, null)
                    as? Bundle ?: return null
            reply.classLoader = Surface::class.java.classLoader
            return reply.getParcelable(VdSurfaceProvider.EXTRA_SURFACE, Surface::class.java)
        } finally {
            try {
                iam.getMethod(
                        "removeContentProviderExternalAsUser",
                        String::class.java,
                        IBinder::class.java,
                        Int::class.javaPrimitiveType,
                    )
                    .invoke(am, authority, binder, 0)
            } catch (_: Throwable) {}
        }
    }

    /** 解析可选的第 6 个参数作为虚拟屏名（用于区分正式版与测试版，未传时默认 [NAME]）。 */
    internal fun resolveDisplayName(args: Array<String>): String =
        args.getOrNull(5)?.trim()?.takeIf { it.isNotEmpty() } ?: NAME

    internal fun create(
        surface: Surface,
        width: Int,
        height: Int,
        dpi: Int,
        displayName: String = NAME,
        systemContext: Context? = null,
    ): VirtualDisplay {
        val context =
            systemContext
                ?: run {
                    val activityThread = Class.forName("android.app.ActivityThread")
                    val thread = activityThread.getMethod("systemMain").invoke(null)
                    activityThread.getMethod("getSystemContext").invoke(thread) as Context
                }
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
    internal fun lockPortrait(displayId: Int, displayName: String = NAME) {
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
    internal fun hideIme(displayId: Int): String? {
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
