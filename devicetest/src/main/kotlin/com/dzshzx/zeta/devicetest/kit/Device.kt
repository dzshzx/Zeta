package com.dzshzx.zeta.devicetest.kit

import android.app.Instrumentation
import android.app.UiAutomation
import android.os.ParcelFileDescriptor
import android.os.SystemClock
import android.util.Base64
import android.util.Log
import androidx.test.platform.app.InstrumentationRegistry
import androidx.test.uiautomator.Configurator
import androidx.test.uiautomator.StaleObjectException
import androidx.test.uiautomator.UiDevice
import androidx.test.uiautomator.UiObject2
import kotlin.concurrent.thread
import org.json.JSONObject

/**
 * 设备这一侧：以 root 跑 shell、按事件等、拿 UiAutomator。
 *
 * root：tools/devicetest 经 adb 以 root 跑 `am instrument`（模拟器的 adbd 是 root）。`am instrument` 起的那个进程持有
 * UiAutomation 的连接，[UiAutomation.executeShellCommandRwe] 的命令在那个进程里执行，所以也是 root（u:r:su:s0）， 测试包本身不用
 * su 授权。手机上不跑：adbd 不是 root，这里的命令都会失败。
 */
object Device {
    val instrumentation: Instrumentation
        get() = InstrumentationRegistry.getInstrumentation()

    /**
     * 连 UiAutomation 时不压下别的无障碍服务：默认的连法会让系统停掉全部无障碍服务，Zeta 的悬浮层（胶囊、结果卡片）和手机工具都挂在它自己的
     * 无障碍服务上。整个测试进程只用这一种连法，换一种系统会重连一次。
     */
    private const val AUTOMATION_FLAGS = UiAutomation.FLAG_DONT_SUPPRESS_ACCESSIBILITY_SERVICES

    val automation: UiAutomation
        get() = instrumentation.getUiAutomation(AUTOMATION_FLAGS)

    /**
     * 主屏（屏号 0）上的 UiAutomator。不等界面空闲：UiAutomator 默认每次找控件前等界面闲下来，最多 10 秒，Zeta 流式出字、转圈时一直不闲，
     * 每一步都白等满；要等什么用 [waitFor] 或 `ui.wait(Until…)` 明着等。
     */
    val ui: UiDevice by lazy {
        Configurator.getInstance().apply {
            uiAutomationFlags = AUTOMATION_FLAGS
            waitForIdleTimeout = 0
        }
        UiDevice.getInstance(instrumentation)
    }

    fun arg(name: String): String? = InstrumentationRegistry.getArguments().getString(name)

    class Result(val out: String, val err: String, val code: Int) {
        val ok: Boolean
            get() = code == 0

        override fun toString() = "退出码 $code，输出：${out.trim().take(400)}，错误：${err.trim().take(400)}"
    }

    private const val RC = "@@zeta-rc="

    /**
     * 以 root 在设备上跑一段 shell 脚本（可以多行、带 here-doc），最多 [timeoutSec] 秒（到点退出码 124），返回输出和退出码。 脚本经标准输入交给
     * sh：[UiAutomation.executeShellCommand] 的命令行按空白切分、不认引号，复杂的命令不能直接写在命令行上。
     */
    fun run(script: String, timeoutSec: Int = 60): Result {
        val began = SystemClock.uptimeMillis()
        val fds = automation.executeShellCommandRwe("sh")
        val (stdout, stdin, stderr) = fds
        var err = ""
        val errReader = thread {
            err = ParcelFileDescriptor.AutoCloseInputStream(stderr).use { String(it.readBytes()) }
        }
        ParcelFileDescriptor.AutoCloseOutputStream(stdin).use {
            val body =
                "timeout $timeoutSec sh -s <<'@@ZETA_SCRIPT@@'\n$script\n@@ZETA_SCRIPT@@\necho \"$RC$?\" >&2\n"
            it.write(body.toByteArray())
        }
        val out = ParcelFileDescriptor.AutoCloseInputStream(stdout).use { String(it.readBytes()) }
        errReader.join()
        val at = err.lastIndexOf(RC)
        val code = if (at < 0) -1 else err.substring(at + RC.length).trim().toIntOrNull() ?: -1
        trace("sh", began, script.lineSequence().first())
        return Result(out, if (at < 0) err else err.substring(0, at), code)
    }

    /** 和 [run] 一样，退出码不是 0 时失败；返回标准输出。 */
    fun sh(script: String, timeoutSec: Int = 60): String {
        val r = run(script, timeoutSec)
        if (!r.ok) throw AssertionError("设备上的命令失败：${script.take(300)}\n$r")
        return r.out
    }

    fun writeFile(path: String, data: ByteArray, mode: String = "644") {
        val encoded = Base64.encodeToString(data, Base64.DEFAULT)
        sh(
            "base64 -d > ${q(path)} <<'@@ZETA_DATA@@'\n$encoded@@ZETA_DATA@@\nchmod $mode ${q(path)}",
        )
    }

    /** 以 root 读设备上的文件 [path]（按字节，适合录像这类二进制文件）。路径里不能有空白：命令行按空白切分。 */
    fun readFile(path: String): ByteArray {
        require(path.none { it.isWhitespace() }) { "路径里有空白：$path" }
        val began = SystemClock.uptimeMillis()
        val out = automation.executeShellCommand("cat $path")
        return ParcelFileDescriptor.AutoCloseInputStream(out)
            .use { it.readBytes() }
            .also {
                trace("读文件", began, "$path（${it.size} 字节）")
            }
    }

    fun q(s: String): String = "'" + s.replace("'", "'\"'\"'") + "'"

    fun back() {
        val began = SystemClock.uptimeMillis()
        ui.pressBack()
        trace("按", began, "返回键")
    }

    const val DEFAULT_ARTIFACTS_DIR = "/data/local/tmp/zeta-devicetest/manual"

    fun artifactsDir(fallback: Boolean = true): String? {
        val dir = arg("artifacts") ?: if (fallback) DEFAULT_ARTIFACTS_DIR else return null
        sh("mkdir -p ${q(dir)}")
        return dir
    }

    fun artifactScreenshot(fileName: String, fallback: Boolean = true): String? {
        val dir = artifactsDir(fallback = fallback) ?: return null
        val path = "$dir/$fileName"
        screenshot(path)
        return path
    }

    fun screenshot(path: String) {
        run("screencap -p > ${q(path)}")
    }
}

/**
 * 等一件事发生：每 [pollMs] 毫秒看一次 [probe]，不为 null 就返回它；[timeoutMs] 毫秒还没有就以「等了几秒没等到 [what]」失败， 给了 [seen]
 * 时再带上它说的现场（等不到时看到的是什么）。用它等界面、窗口、进程、日志里的事件，不写固定的 sleep：设备忙时慢多少都不影响结果， 事件一到马上往下走。
 */
fun <T : Any> waitFor(
    what: String,
    timeoutMs: Long,
    pollMs: Long = 200,
    seen: (() -> String)? = null,
    probe: () -> T?,
): T {
    val deadline = SystemClock.uptimeMillis() + timeoutMs
    while (true) {
        if (Thread.currentThread().isInterrupted) throw InterruptedException("等待被打断：$what")
        probe()?.let {
            trace("等到", deadline - timeoutMs, what)
            return it
        }
        if (SystemClock.uptimeMillis() >= deadline) {
            val now = seen?.let { "（现在：${runCatching(it).getOrElse { e -> "读不到：$e" }}）" }.orEmpty()
            throw AssertionError("等了 ${timeoutMs / 1000.0} 秒没等到：$what$now")
        }
        if (pollMs > 0) Thread.sleep(pollMs)
    }
}

fun waitUntil(
    what: String,
    timeoutMs: Long,
    pollMs: Long = 200,
    seen: (() -> String)? = null,
    condition: () -> Boolean,
) {
    waitFor(what, timeoutMs, pollMs, seen) { if (condition()) Unit else null }
}

/** 连续两次采样均返回满足 [accept] 且相等的 [key] 时返回最终采样值；读活体节点遇 [StaleObjectException] 时继续轮询。 */
fun <T : Any, K : Any> waitSettled(
    what: String,
    timeoutMs: Long,
    pollMs: Long = 200,
    key: (T) -> K,
    accept: (K) -> Boolean = { true },
    sample: () -> T?,
): T {
    var last: K? = null
    return waitFor(what, timeoutMs, pollMs) {
        try {
            val value = sample()
            val k = value?.let(key)?.takeIf(accept)
            val ready = k != null && k == last
            last = k
            if (ready) value else null
        } catch (_: StaleObjectException) {
            last = null
            null
        }
    }
}

/** 等节点坐标停稳并点击；若在停稳后点击瞬间节点因重组失效，在超时内自动重查重试。 */
fun <K : Any> tapSettled(
    what: String,
    timeoutMs: Long,
    pollMs: Long = 200,
    key: (UiObject2) -> K,
    accept: (K) -> Boolean = { true },
    find: () -> UiObject2?,
) {
    val deadline = SystemClock.uptimeMillis() + timeoutMs
    while (true) {
        val remaining = (deadline - SystemClock.uptimeMillis()).coerceAtLeast(1L)
        val obj =
            waitSettled("$what 坐标停稳", remaining, pollMs, key = key, accept = accept, sample = find)
        try {
            obj.tap(what)
            return
        } catch (_: StaleObjectException) {
            if (SystemClock.uptimeMillis() >= deadline) {
                throw AssertionError("等了 ${timeoutMs / 1000.0} 秒未能点中停稳节点：$what")
            }
        }
    }
}

fun UiObject2.tap(what: String) {
    val began = SystemClock.uptimeMillis()
    click()
    trace("点", began, what)
}

/** 文本解成 JSON 对象，空的（文件不在、没有输出）当空对象。 */
fun jsonOrEmpty(text: String): JSONObject =
    text.trim().let { if (it.isEmpty()) JSONObject() else JSONObject(it) }

internal fun trace(kind: String, since: Long, what: String) {
    Log.d("ZetaDeviceTest", "$kind ${SystemClock.uptimeMillis() - since}ms ${what.take(120)}")
}

/** 和 [waitUntil] 一样等，到点没等到时返回 false 而不是失败：等不到还要重试的地方用。 */
fun within(what: String, timeoutMs: Long, pollMs: Long = 200, condition: () -> Boolean): Boolean =
    try {
        waitUntil(what, timeoutMs, pollMs, condition = condition)
        true
    } catch (_: AssertionError) {
        trace("没等到", SystemClock.uptimeMillis() - timeoutMs, what)
        false
    }
