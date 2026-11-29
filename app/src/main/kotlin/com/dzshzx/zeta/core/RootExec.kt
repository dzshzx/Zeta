package com.dzshzx.zeta.core

import com.dzshzx.zeta.i18n.Strings
import java.io.ByteArrayOutputStream
import kotlin.concurrent.thread

class CommandResult(val exitCode: Int, val stdout: String, val stderr: String) {
    /** 到了时限还没结束、已经结束掉了（[RootExec] 的各个 run 这样标：退出码 -1，stderr 是 [TIMEOUT]，stdout 是到那时为止的输出）。 */
    val timedOut: Boolean
        get() = exitCode == -1 && stderr == TIMEOUT

    /**
     * Zeta 的 root 脚本失败时给用户看的原因：脚本自己报的 `@zeta error` 那一行，没有就用 stderr、再是 stdout，都空时是通用的失败说法；成功时是
     * null。
     */
    fun problem(): String? {
        if (exitCode == 0) return null
        return stdout
            .lineSequence()
            .firstOrNull { it.startsWith(ERROR_PREFIX) }
            ?.removePrefix(ERROR_PREFIX)
            ?: stderr.ifBlank { stdout }.trim().ifBlank { Strings.coreFailed() }
    }

    /** 进手机 Debian 跑的命令没跑成时给人看的原因：超时、stderr 的末尾，都没有时是 [fallback]（默认说退出码）。 */
    fun debianProblem(
        fallback: () -> String = { Strings.coreHostDebianExit(exitCode.toString()) },
    ): String =
        if (timedOut) Strings.coreHostDebianTimeout()
        else stderr.trim().takeLast(200).ifEmpty(fallback)

    companion object {
        const val TIMEOUT = "timeout"
        const val ERROR_PREFIX = "@zeta error "
    }
}

/** 同 [CommandResult]，标准输出是原样的字节（[RootExec.runBytes]）。 */
class BytesResult(val exitCode: Int, val stdout: ByteArray, val stderr: String) {
    val timedOut: Boolean
        get() = exitCode == -1 && stderr == CommandResult.TIMEOUT
}

/**
 * 纯 Android 侧的 root 执行层：进程启动、输出捕获、超时查杀与 BusyBox 包装，不涉及 Debian 镜像挂载。 手机工具、无障碍守护、权限修复、应用更新等纯 Android
 * 功能走这里；需要碰 Debian 镜像或 rootfs 的脚本走 [LinuxEnv]。
 */
object RootExec {
    /** 找到 root 管理器自带的 BusyBox（KernelSU / Magisk / APatch）；找不到以 126 退出。 */
    const val FIND_BUSYBOX =
        "BB=; for b in /data/adb/ksu/bin/busybox /data/adb/magisk/busybox /data/adb/ap/bin/busybox; do " +
            "[ -x \"\$b\" ] && BB=\$b && break; done; [ -n \"\$BB\" ] || { echo 'zeta: busybox not found' >&2; exit 126; }; "

    /**
     * 本应用所在的 Android 用户的编号（uid 按用户分段，一段 UserHandle.PER_USER_RANGE 个），拼
     * /data/user/<n>、/data/media/<n> 用。
     */
    val androidUser: Int
        get() = AppPackage.current.androidUser

    fun quote(s: String): String = "'" + s.replace("'", "'\\''") + "'"

    /**
     * 给 `su -c` 的整段脚本：在 Android 一侧（全局挂载命名空间）用管理器的 BusyBox 执行 [script]，不触发 Debian 镜像挂载。 脚本收到的 $1 是
     * BusyBox 的路径，后面是 [arguments]。
     */
    fun busyboxScript(script: String, vararg arguments: String): String =
        FIND_BUSYBOX + busyboxInvocation(script, "zeta-root", *arguments)

    /** 在已定位 `$BB` 的前提下进入全局挂载命名空间并执行 [script]（`$1` 是 BusyBox，后面是 [arguments]）。 */
    internal fun busyboxInvocation(
        script: String,
        argv0: String,
        vararg arguments: String,
    ): String =
        "exec \"\$BB\" nsenter -t 1 -m -- \"\$BB\" sh -c " +
            quote(script) +
            " $argv0 \"\$BB\"" +
            arguments.joinToString("") { " " + quote(it) }

    /** 仅用纯 BusyBox 结束 [pid] 及其全部子进程，不触发 Debian 镜像挂载。 */
    internal fun killTreeScript(pid: Int): String =
        FIND_BUSYBOX +
            "kt() { for c in \$(\"\$BB\" pgrep -P \"\$1\"); do kt \"\$c\"; done; kill -9 \"\$1\" 2>/dev/null; }; kt $pid"

    /**
     * 结束一个经 su 启动的进程，连同它派生的子进程。 这些进程以 root 或 Debian 里的用户身份运行，应用自己发的信号到不了它们，[Process.destroy]
     * 只是关掉管道，所以要再经 root 去杀。
     */
    fun kill(process: Process) {
        val pid = Regex("pid=(\\d+)").find(process.toString())?.groupValues?.get(1)?.toIntOrNull()
        val alive = runCatching { process.isAlive }.getOrDefault(true)
        process.destroy()
        if (pid == null || !alive) return
        thread(isDaemon = true) {
            runCatching {
                // 这条命令自己超时就算了，不再去杀它（否则会没完没了）
                capture(
                    start(killTreeScript(pid), mergeStderr = false),
                    null,
                    5_000,
                    onTimeout = Process::destroy,
                )
            }
        }
    }

    /** 以 root 启动一段脚本，默认合并 stderr 到 stdout；需要分开读两路输出时传 [mergeStderr] = false。 */
    fun start(script: String, mergeStderr: Boolean = true): Process =
        ProcessBuilder("su", "-c", script).redirectErrorStream(mergeStderr).start()

    /** 以 root 在 Android 侧直接执行一段脚本（不进 Debian）。[stdin] 不进命令行，别的进程从进程列表里看不到。 */
    fun run(script: String, timeoutMs: Long = 15_000, stdin: String? = null): CommandResult =
        capture(start(script, mergeStderr = false), stdin?.toByteArray(), timeoutMs)

    /** 同 [run]，标准输出按字节原样收（以 root 读文件用），不经文本、不在别处落盘。 */
    fun runBytes(script: String, timeoutMs: Long = 15_000): BytesResult =
        captureBytes(start(script, mergeStderr = false), null, timeoutMs, drainMs = 5_000)

    /**
     * 收齐 [process] 的输出（见 [captureBytes]），到 [timeoutMs] 还没结束就交给 [onTimeout] 结束它（默认经 root，[kill]）。
     */
    fun capture(
        process: Process,
        stdin: ByteArray?,
        timeoutMs: Long,
        onTimeout: (Process) -> Unit = ::kill,
    ): CommandResult =
        captureBytes(process, stdin, timeoutMs, onTimeout).let {
            CommandResult(it.exitCode, it.stdout.toString(Charsets.UTF_8), it.stderr)
        }

    /**
     * 收齐 [process] 的输出：到 [timeoutMs] 还没结束就交给 [onTimeout] 结束它（默认经 root，[kill]），结果标成超时。
     * 进程结束后再等读输出的线程最多 [drainMs]，管道里剩下的读完。
     */
    internal fun captureBytes(
        process: Process,
        stdin: ByteArray?,
        timeoutMs: Long,
        onTimeout: (Process) -> Unit = ::kill,
        drainMs: Long = 2_000,
    ): BytesResult {
        val out = ByteArrayOutputStream()
        val err = StringBuilder()
        val t1 = Thread {
            runCatching { process.inputStream.use { it.copyTo(out) } }
        }
            .apply { start() }
        val t2 = Thread {
            runCatching { err.append(process.errorStream.bufferedReader().readText()) }
        }
            .apply { start() }
        runCatching {
            process.outputStream.use { if (stdin != null) it.write(stdin) }
        }
        if (!process.exitsWithin(timeoutMs)) {
            onTimeout(process)
            return BytesResult(-1, out.toByteArray(), CommandResult.TIMEOUT)
        }
        // 两路共用一个截止时间：孙进程拿着管道不放时，最多多等 drainMs，而不是两路各等一份
        val drainUntil = System.nanoTime() + drainMs * 1_000_000
        t1.join(drainMs)
        t2.join(((drainUntil - System.nanoTime()) / 1_000_000).coerceAtLeast(1))
        return BytesResult(process.exitValue(), out.toByteArray(), err.toString())
    }

    /** 能否拿到 root。没授权时 `su` 会直接失败或不存在。 */
    fun hasRoot(): Boolean = runCatching {
        run("id -u", 30_000).let { it.exitCode == 0 && it.stdout.trim() == "0" }
    }
        .getOrDefault(false)
}
