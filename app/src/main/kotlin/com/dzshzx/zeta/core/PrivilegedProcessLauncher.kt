package com.dzshzx.zeta.core

import android.content.Context
import com.dzshzx.zeta.core.shizuku.ShizukuBridge

/**
 * 统一特权进程启动与脚本执行层（Root 优先，无 Root 时降级至已授权 Shizuku）。
 *
 * 关键不变量：
 * 1. [runPositionalScript] 在 Shizuku 模式下强制以 `""` 占住 `$1`，使业务参数从 `$2..$9` 与 [RootExec.busyboxScript]
 *    100% 对齐，避免无障碍等脚本误把 `$4` 当成 `$3` 覆盖 `enabled_accessibility_services`；
 * 2. [runShell] 与 [startAppProcessCommandForShizuku] 在 Shizuku 模式下直接继承 Shizuku 服务端环境变量，绝不读取
 *    `/proc/$(pidof system_server)/environ`（`u:r:shell:s0` 下受 DAC/SELinux 拦截）；
 * 3. [startAppProcessCommandForShizuku] 使用 `exec app_process ... 2>/dev/null` 原地替换 sh PID 并消除
 *    stderr 64KB 堵管风险。
 */
object PrivilegedProcessLauncher {
    const val SHIZUKU_SHELL_BIN = "/system/bin/sh"
    const val SHIZUKU_ARGV0 = "zeta-shizuku"
    const val NO_BACKEND_ERROR = "no privileged backend"

    private val VALID_MAIN_CLASS = Regex("^[A-Za-z0-9_.$]+$")

    enum class Backend {
        ROOT,
        SHIZUKU,
        NONE,
    }

    @Volatile private var appContext: Context? = null
    @Volatile private var hasRootProvider: () -> Boolean = RootExec::hasRoot
    @Volatile
    private var shizukuReadyProvider: (Context?) -> Boolean = { context ->
        val effectiveCtx = context ?: appContext
        if (ShizukuBridge.snapshot().isReady) {
            true
        } else {
            if (effectiveCtx != null && ShizukuProbe.isManagerInstalled(effectiveCtx)) {
                ShizukuBridge.requestBinder(effectiveCtx)
            }
            ShizukuBridge.isPermissionGranted()
        }
    }

    /** 绑定进程级 Application Context，确保冷启后台调用（无显式 Context）也能唤醒已授权 Shizuku。 */
    fun bindAppContext(context: Context) {
        appContext = context.applicationContext ?: context
    }

    internal fun effectiveContext(context: Context?): Context? = context ?: appContext

    @Volatile
    private var shizukuUidProvider: () -> Int? = {
        ShizukuBridge.snapshot().serverUid.takeIf { it >= 0 }
    }
    @Volatile
    private var rootRunner: (String, Long, String?) -> CommandResult = { script, timeoutMs, stdin ->
        RootExec.run(script, timeoutMs, stdin)
    }
    @Volatile
    private var shizukuRunner: (Array<String>, Long, String?) -> CommandResult =
        { cmd, timeoutMs, stdin ->
            ShizukuBridge.runProcess(
                cmd = cmd,
                timeoutMs = timeoutMs,
                stdin = stdin?.toByteArray(Charsets.UTF_8),
            )
        }

    /** 裁决当前可用特权后端（Root 始终优先于 Shizuku）。 */
    fun activeBackend(context: Context? = null): Backend =
        when {
            hasRootProvider() -> Backend.ROOT
            shizukuReadyProvider(context) -> Backend.SHIZUKU
            else -> Backend.NONE
        }

    /** 返回当前生效特权后端的执行 UID（Root 为 0，Shizuku 通常为 2000 或 0，不可用时返回 null）。 */
    fun activeUid(context: Context? = null): Int? =
        when (activeBackend(context)) {
            Backend.ROOT -> 0
            Backend.SHIZUKU -> shizukuUidProvider()
            Backend.NONE -> null
        }

    /**
     * 构造 Shizuku 模式的位置参数脚本命令： `$0 = "zeta-shizuku"`、`$1 = ""`（空占位，对齐 [RootExec.busyboxScript] 的 `$1
     * = "$BB"`）、`$2..$9 = args`。
     */
    internal fun buildShizukuPositionalCommand(
        script: String,
        vararg args: String,
    ): Array<String> = arrayOf(SHIZUKU_SHELL_BIN, "-c", script, SHIZUKU_ARGV0, "", *args)

    /** 构造 Shizuku 模式的普通 shell 命令（不读 `/proc/<system_server>/environ`）。 */
    internal fun buildShizukuShellCommand(command: String): Array<String> =
        arrayOf(SHIZUKU_SHELL_BIN, "-c", command)

    /**
     * 执行带位置参数（`$2..$9`）的特权脚本。
     * - Root：经 [RootExec.busyboxScript] 传入 `$1 = "$BB"`、`$2..$9 = args`；
     * - Shizuku：经 `/system/bin/sh -c <script> zeta-shizuku "" <args...>` 保证 `$2..$9` 严格对齐。
     */
    fun runPositionalScript(
        script: String,
        vararg args: String,
        timeoutMs: Long = 15_000L,
        context: Context? = null,
    ): CommandResult =
        when (activeBackend(context)) {
            Backend.ROOT -> rootRunner(RootExec.busyboxScript(script, *args), timeoutMs, null)
            Backend.SHIZUKU ->
                shizukuRunner(buildShizukuPositionalCommand(script, *args), timeoutMs, null)
            Backend.NONE -> CommandResult(-1, "", NO_BACKEND_ERROR)
        }

    /**
     * 执行普通特权 shell 命令。
     * - Root：走 `su -c <command>`；
     * - Shizuku：走 `/system/bin/sh -c <command>`，直接继承 Shizuku 环境变量。
     */
    fun runShell(
        command: String,
        timeoutMs: Long = 15_000L,
        stdin: String? = null,
        context: Context? = null,
    ): CommandResult =
        when (activeBackend(context)) {
            Backend.ROOT -> rootRunner(command, timeoutMs, stdin)
            Backend.SHIZUKU -> shizukuRunner(buildShizukuShellCommand(command), timeoutMs, stdin)
            Backend.NONE -> CommandResult(-1, "", NO_BACKEND_ERROR)
        }

    /**
     * 构造经 Shizuku 拉起本 APK 内 Java 守护进程（`app_process`）的命令行：
     * - 不读 `/proc/<system_server>/environ`，直接继承 Shizuku 环境变量；
     * - `CLASSPATH="$1"` 经位置参数传入，零 shell 拼接注入；
     * - `uid` 非空时（`Shizuku-Root` `serverUid == 0`），优先在打开 `/dev/binder` 之前通过 BusyBox `nsenter -t 1
     *   -m -S $uid -G $uid -- app_process` 切换内核 `euid`/`egid`，避免 `Binder.getCallingUid()` 固化为 `0`
     *   导致 `ClipboardService` 拒访与 `WmsCaptureExcludeHook` 拒认；
     * - `exec app_process ... 2>/dev/null` 原地替换 sh PID 防孤儿进程并避免 stderr 64KB 堵管。
     */
    fun startAppProcessCommandForShizuku(
        apkPath: String,
        mainClass: String,
        args: List<String> = emptyList(),
        discardStderr: Boolean = true,
        uid: Int? = null,
    ): Array<String> {
        require(apkPath.isNotEmpty()) { "apkPath must not be empty" }
        require(VALID_MAIN_CLASS.matches(mainClass)) { "invalid mainClass: $mainClass" }
        require(uid == null || uid > 0) { "uid must be positive when specified: $uid" }
        val positionalArgs =
            args.indices.joinToString("") { idx ->
                val index = idx + 2
                if (index <= 9) " \"\$$index\"" else " \"\${$index}\""
            }
        val stderrRedirect = if (discardStderr) " 2>/dev/null" else ""
        val script =
            if (uid == null) {
                "CLASSPATH=\"\$1\" exec app_process /system/bin $mainClass$positionalArgs$stderrRedirect"
            } else {
                "BB=; for b in /data/adb/ksu/bin/busybox /data/adb/magisk/busybox /data/adb/ap/bin/busybox; do " +
                    "[ -x \"\$b\" ] && BB=\$b && break; done; " +
                    "CLASSPATH=\"\$1\"; export CLASSPATH; " +
                    "if [ -n \"\$BB\" ]; then exec \"\$BB\" nsenter -t 1 -m -S $uid -G $uid -- app_process /system/bin $mainClass$positionalArgs$stderrRedirect; " +
                    "else exec app_process /system/bin $mainClass$positionalArgs$stderrRedirect; fi"
            }
        return arrayOf(
            SHIZUKU_SHELL_BIN,
            "-c",
            script,
            SHIZUKU_ARGV0,
            apkPath,
            *args.toTypedArray(),
        )
    }

    /** 经 Shizuku 启动长驻 `app_process` 进程，返回标准 [Process] 句柄。 */
    fun startShizukuAppProcess(
        apkPath: String,
        mainClass: String,
        args: List<String> = emptyList(),
        discardStderr: Boolean = true,
        uid: Int? = null,
    ): Process =
        ShizukuBridge.startRemoteProcess(
            startAppProcessCommandForShizuku(apkPath, mainClass, args, discardStderr, uid),
        )

    /** 纯 JVM 单测注入入口。 */
    internal fun configureForTest(
        hasRoot: () -> Boolean = { false },
        shizukuReady: (Context?) -> Boolean = { false },
        shizukuUid: () -> Int? = { null },
        onRootRun: (String, Long, String?) -> CommandResult = { _, _, _ ->
            CommandResult(-1, "", "unexpected root call")
        },
        onShizukuRun: (Array<String>, Long, String?) -> CommandResult = { _, _, _ ->
            CommandResult(-1, "", "unexpected shizuku call")
        },
    ) {
        hasRootProvider = hasRoot
        shizukuReadyProvider = shizukuReady
        shizukuUidProvider = shizukuUid
        rootRunner = onRootRun
        shizukuRunner = onShizukuRun
    }

    /** 恢复生产默认实现（单测 `@After` 调用）。 */
    internal fun resetForTest() {
        appContext = null
        hasRootProvider = RootExec::hasRoot
        shizukuReadyProvider = { context ->
            val effectiveCtx = context ?: appContext
            if (ShizukuBridge.snapshot().isReady) {
                true
            } else {
                if (effectiveCtx != null && ShizukuProbe.isManagerInstalled(effectiveCtx)) {
                    ShizukuBridge.requestBinder(effectiveCtx)
                }
                ShizukuBridge.isPermissionGranted()
            }
        }
        shizukuUidProvider = { ShizukuBridge.snapshot().serverUid.takeIf { it >= 0 } }
        rootRunner = { script, timeoutMs, stdin -> RootExec.run(script, timeoutMs, stdin) }
        shizukuRunner = { cmd, timeoutMs, stdin ->
            ShizukuBridge.runProcess(
                cmd = cmd,
                timeoutMs = timeoutMs,
                stdin = stdin?.toByteArray(Charsets.UTF_8),
            )
        }
    }
}
