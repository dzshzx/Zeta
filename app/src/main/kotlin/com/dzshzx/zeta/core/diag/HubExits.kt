package com.dzshzx.zeta.core.diag

import java.io.File
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put

/** `zeta-hub` 子进程为什么结束，由退出码、是不是 Zeta 自己结束的、标准错误里有没有 Go 崩溃标记判断（[HubExit.kind]）。 */
enum class HubExitKind(val code: String) {
    /** 被信号结束：多为系统回收内存（低内存查杀发 SIGKILL）或 root 结束。 */
    Signal("signal"),

    /** Go 运行时崩溃：未恢复的 panic 或 `fatal error`，标准错误里有堆栈，退出码通常是 2。 */
    GoPanic("panic"),

    /** 进程自己以非零退出码退出（`zeta-hub` 的 `Run` 返回出错时是 1）。 */
    Error("error"),

    /** 进程自己以 0 退出：没收到 `shutdown` 却正常结束（比如标准输入被关）。 */
    Clean("clean"),

    /** 标准输出断了或握手不成后由 Zeta 结束的，退出码是 Zeta 发的信号。 */
    KilledByZeta("zeta"),

    /** 没拿到退出码。 */
    Unknown("unknown"),
}

/**
 * 一次 `zeta-hub` 子进程结束的记录。[exitCode] 是 `Process.exitValue()`：Android 与 OpenJDK 的 `UNIXProcess`
 * 在进程被信号结束时给 128 加信号号，所以 128 以上按信号解读（进程自己 `exit(137)` 与被 SIGKILL 结束分不开，`zeta-hub` 不会这样退出）。[started]
 * 为假是握手或 `init` 还没完成就结束了。
 */
data class HubExit(
    val at: Long,
    val pid: Long,
    val uptimeMs: Long,
    val exitCode: Int?,
    val killedByZeta: Boolean,
    val started: Boolean,
    val reason: String,
    val stderr: String,
) {
    val kind: HubExitKind
        get() = HubExits.classify(exitCode, killedByZeta, stderr)

    /** 结束它的信号号；不是被信号结束的为 null。 */
    val signal: Int?
        get() =
            exitCode?.takeIf { it in SIGNAL_BASE + 1..SIGNAL_BASE + MAX_SIGNAL }?.minus(SIGNAL_BASE)

    companion object {
        const val SIGNAL_BASE = 128
        private const val MAX_SIGNAL = 64
    }
}

/** 退出记录的纯函数：分类、信号名、时长与导出文字。单元测试覆盖。 */
object HubExits {
    private val PANIC_MARKERS = listOf("panic: ", "fatal error: ", "zeta-hub: panic: ")

    /** 堆栈从哪一行开始：最后一处 Go 崩溃标记；没有时为 -1。 */
    fun panicStart(lines: List<String>): Int = lines.indexOfLast { line ->
        PANIC_MARKERS.any { line.startsWith(it) }
    }

    /**
     * 退出记录里留的标准错误：有 Go 崩溃标记时从它起留整段堆栈（最多 [PANIC_LINES] 行），没有时留最后 [TAIL_LINES] 行；总长不超过 [MAX_CHARS]。
     */
    fun stderrExcerpt(lines: List<String>): String {
        val start = panicStart(lines)
        val kept =
            if (start >= 0) lines.drop(start).take(PANIC_LINES)
            else lines.dropLastWhile { it.isBlank() }.takeLast(TAIL_LINES)
        val text = kept.joinToString("\n").trim('\n')
        return if (text.length <= MAX_CHARS) text
        else if (start >= 0) text.take(MAX_CHARS) + "\n…" else "…\n" + text.takeLast(MAX_CHARS)
    }

    /** 一句话的原因：Go 崩溃时是崩溃那一行（`panic: …`），否则是标准错误最后一个非空行 [lastLine]。 */
    fun reason(lines: List<String>, lastLine: String): String =
        panicStart(lines).takeIf { it >= 0 }?.let { lines[it].trim() } ?: lastLine

    const val PANIC_LINES = 200
    const val TAIL_LINES = 40
    const val MAX_CHARS = 16_000

    fun classify(exitCode: Int?, killedByZeta: Boolean, stderr: String): HubExitKind {
        val panicked = panicStart(stderr.lines()) >= 0
        return when {
            killedByZeta -> HubExitKind.KilledByZeta
            exitCode == null -> if (panicked) HubExitKind.GoPanic else HubExitKind.Unknown
            exitCode > HubExit.SIGNAL_BASE -> {
                // GOTRACEBACK=crash 时 Go 崩溃后以 SIGABRT 结束
                if (panicked && exitCode == HubExit.SIGNAL_BASE + SIGABRT) HubExitKind.GoPanic
                else HubExitKind.Signal
            }
            panicked -> HubExitKind.GoPanic
            exitCode == 0 -> HubExitKind.Clean
            else -> HubExitKind.Error
        }
    }

    private const val SIGABRT = 6

    fun signalName(signal: Int): String =
        when (signal) {
            1 -> "SIGHUP"
            2 -> "SIGINT"
            3 -> "SIGQUIT"
            SIGABRT -> "SIGABRT"
            9 -> "SIGKILL"
            11 -> "SIGSEGV"
            13 -> "SIGPIPE"
            15 -> "SIGTERM"
            else -> "SIG$signal"
        }

    /** 「2时03分」「3分12秒」「800毫秒」这样的时长，日志与导出用。 */
    fun duration(ms: Long): String {
        val s = ms / 1000
        return when {
            ms < 1000 -> "${ms}毫秒"
            s < 60 -> "${s}秒"
            s < 3600 -> "${s / 60}分${s % 60}秒"
            s < 86400 -> "${s / 3600}时${s % 3600 / 60}分"
            else -> "${s / 86400}天${s % 86400 / 3600}时"
        }
    }

    /** 记进运行日志与导出用的一句：怎么结束的（含退出码或信号）。 */
    fun cause(exit: HubExit): String {
        val code = exit.exitCode
        val signal = exit.signal
        return when (exit.kind) {
            HubExitKind.Signal -> "被信号 $signal（${signalName(signal ?: 0)}）结束"
            HubExitKind.GoPanic -> "Go 崩溃" + if (code != null) "（退出码 $code）" else ""
            HubExitKind.Error -> "出错退出（退出码 $code）"
            HubExitKind.Clean -> "自行正常退出（退出码 0）"
            HubExitKind.KilledByZeta -> "无响应，由 Zeta 结束" + if (code != null) "（退出码 $code）" else ""
            HubExitKind.Unknown -> "已退出（没拿到退出码）"
        }
    }

    /** 运行日志里的一条：首行是摘要，接着是原因和标准错误末尾（运行日志单条有长度上限，全文在退出记录里）。 */
    fun logMessage(exit: HubExit, totalExits: Int): String = buildString {
        append("zeta-hub 子进程")
        append(if (exit.started) "退出：" else "启动中退出：")
        append(cause(exit))
        append(" · 已运行 ").append(duration(exit.uptimeMs))
        append(" · pid ").append(exit.pid)
        append(" · 累计退出 ").append(totalExits).append(" 次")
        if (exit.reason.isNotEmpty()) append("\n原因：").append(exit.reason)
        if (exit.stderr.isNotEmpty()) append("\n标准错误：\n").append(exit.stderr)
    }

    /**
     * 诊断包里的 `hub-exits.txt`。没退出过也写：开始计数的时刻、累计启动次数和 [running]（现在这一个已运行多久，[now] 是导出时刻）
     * 一起给出观察了多久，「多久退出一次」才算得出来。
     */
    fun exportText(
        state: HubExitState,
        zone: ZoneId,
        running: HubRun? = null,
        now: Long = System.currentTimeMillis(),
    ): String = buildString {
        append("zeta-hub 子进程退出记录\n")
        append("累计启动：").append(state.starts).append(" 次\n")
        append("累计退出：").append(state.exits).append(" 次\n")
        append("累计自动重启：").append(state.restarts).append(" 次\n")
        if (state.since > 0L) {
            append("自 ").append(time(state.since, zone)).append(" 起")
            append("（到导出时 ").append(duration((now - state.since).coerceAtLeast(0L))).append("）\n")
        }
        if (running != null) {
            append("现在：pid ").append(running.pid).append("，已运行 ")
            append(duration((now - running.at).coerceAtLeast(0L))).append('\n')
        } else {
            append("现在：没在运行\n")
        }
        state.recent.asReversed().forEach { exit ->
            append("\n== ").append(time(exit.at, zone)).append(" · ").append(cause(exit))
            append(" · 已运行 ").append(duration(exit.uptimeMs))
            append(" · pid ").append(exit.pid)
            if (!exit.started) append(" · 启动中")
            append(" ==\n")
            if (exit.reason.isNotEmpty()) append("原因：").append(exit.reason).append('\n')
            if (exit.stderr.isNotEmpty()) append(exit.stderr).append('\n')
        }
    }

    private val TIME = DateTimeFormatter.ofPattern("yyyy-MM-dd HH:mm:ss")

    private fun time(at: Long, zone: ZoneId) = TIME.format(Instant.ofEpochMilli(at).atZone(zone))
}

/**
 * 退出记录的全部内容：累计启动次数（握手成了才算，含 Zeta 重启后的头一次和自动重启）、累计退出次数、累计自动重启次数、
 * 开始计数的时刻（第一次启动；启动没成就退出时是那次退出）和最近几条，旧的在前。
 */
data class HubExitState(
    val starts: Int = 0,
    val exits: Int = 0,
    val restarts: Int = 0,
    val since: Long = 0L,
    val recent: List<HubExit> = emptyList(),
)

/** 正在运行的那个 `zeta-hub` 子进程：进程号和它起来的时刻。 */
data class HubRun(val pid: Long, val at: Long)

/**
 * `zeta-hub` 子进程的退出记录，存在应用数据的 [file] 里，Zeta 进程重启后累计次数接着算。[file] 为 null 时只在内存里（单元测试）。
 * 各线程都能调用；写文件在调用线程上做（每次退出一回，文件只有几十 KB）。
 */
class HubExitLog(file: File? = null) {
    private val lock = Any()
    private var target: File? = file
    private var state: HubExitState? = null
    private var run: HubRun? = null
    private val changes = MutableStateFlow(0L)

    /** 每记一次加一；诊断页据此重读 [snapshot]。 */
    val revision: StateFlow<Long>
        get() = changes

    /** 换到 [file]，从它读出以前的记录。应用启动时（`AndroidHubPlatform.attach`）调用一次，早于第一次起 `zeta-hub`。 */
    fun attach(file: File) {
        synchronized(lock) {
            if (target == file) return
            target = file
            state = null
        }
        changes.update { it + 1 }
    }

    fun snapshot(): HubExitState = synchronized(lock) { load() }

    /** 正在运行的那个子进程；没在运行（还没起、退出了还没重启）时是 null。只在内存里：Zeta 进程没了它也没了。 */
    fun running(): HubRun? = synchronized(lock) { run }

    /** 记一次启动成功（握手和 `init` 都成了），返回累计启动次数。头一次启动的时刻就是开始计数的时刻。 */
    fun started(pid: Long, at: Long = System.currentTimeMillis()): Int {
        val total =
            synchronized(lock) {
                val cur = load()
                val next =
                    cur.copy(starts = cur.starts + 1, since = cur.since.takeIf { it > 0L } ?: at)
                state = next
                run = HubRun(pid, at)
                save()
                next.starts
            }
        changes.update { it + 1 }
        return total
    }

    /** 记一次退出，返回记完后的累计退出次数。 */
    fun record(exit: HubExit): Int {
        val total =
            synchronized(lock) {
                val cur = load()
                if (run?.pid == exit.pid) run = null
                val next =
                    cur.copy(
                        exits = cur.exits + 1,
                        since = cur.since.takeIf { it > 0L } ?: exit.at,
                        recent = (cur.recent + exit).takeLast(KEEP),
                    )
                state = next
                save()
                next.exits
            }
        changes.update { it + 1 }
        return total
    }

    /** 记一次自动重启成功，返回累计次数。 */
    fun restarted(at: Long = System.currentTimeMillis()): Int {
        val total =
            synchronized(lock) {
                val cur = load()
                val next =
                    cur.copy(
                        restarts = cur.restarts + 1,
                        since = cur.since.takeIf { it > 0L } ?: at,
                    )
                state = next
                save()
                next.restarts
            }
        changes.update { it + 1 }
        return total
    }

    private fun load(): HubExitState {
        state?.let {
            return it
        }
        val loaded =
            target
                ?.takeIf { it.isFile }
                ?.let { f -> runCatching { decode(f.readText()) }.getOrNull() }
        return (loaded ?: HubExitState()).also { state = it }
    }

    private fun save() {
        val f = target ?: return
        val s = state ?: return
        runCatching {
            f.parentFile?.mkdirs()
            val temp = File(f.parentFile, f.name + ".tmp")
            temp.writeText(encode(s))
            if (!temp.renameTo(f)) {
                f.writeText(encode(s))
                temp.delete()
            }
        }
    }

    companion object {
        /** 留最近几条的全文。 */
        const val KEEP = 30

        /** 应用进程里共用的一份，[attach] 到 `files/diag/hub-exits.json`。 */
        val shared = HubExitLog()

        private val json = Json { ignoreUnknownKeys = true }

        fun encode(state: HubExitState): String = buildJsonObject {
            put("starts", state.starts)
            put("exits", state.exits)
            put("restarts", state.restarts)
            put("since", state.since)
            put(
                "recent",
                buildJsonArray {
                    state.recent.forEach { e ->
                        add(
                            buildJsonObject {
                                put("at", e.at)
                                put("pid", e.pid)
                                put("uptime_ms", e.uptimeMs)
                                e.exitCode?.let { put("code", it) }
                                put("by_zeta", e.killedByZeta)
                                put("started", e.started)
                                put("reason", e.reason)
                                put("stderr", e.stderr)
                            },
                        )
                    }
                },
            )
        }
            .toString()

        fun decode(text: String): HubExitState {
            val o = json.parseToJsonElement(text) as? JsonObject ?: return HubExitState()
            fun num(obj: JsonObject, key: String) = (obj[key] as? JsonPrimitive)?.longOrNull
            fun str(obj: JsonObject, key: String) =
                (obj[key] as? JsonPrimitive)?.contentOrNull.orEmpty()
            fun flag(obj: JsonObject, key: String) =
                (obj[key] as? JsonPrimitive)?.booleanOrNull ?: false
            val recent =
                (o["recent"] as? JsonArray).orEmpty().mapNotNull { item ->
                    val e = item as? JsonObject ?: return@mapNotNull null
                    HubExit(
                        at = num(e, "at") ?: return@mapNotNull null,
                        pid = num(e, "pid") ?: 0L,
                        uptimeMs = num(e, "uptime_ms") ?: 0L,
                        exitCode = (e["code"] as? JsonPrimitive)?.intOrNull,
                        killedByZeta = flag(e, "by_zeta"),
                        started = flag(e, "started"),
                        reason = str(e, "reason"),
                        stderr = str(e, "stderr"),
                    )
                }
            return HubExitState(
                starts = num(o, "starts")?.toInt() ?: 0,
                exits = num(o, "exits")?.toInt() ?: recent.size,
                restarts = num(o, "restarts")?.toInt() ?: 0,
                since = num(o, "since") ?: 0L,
                recent = recent,
            )
        }
    }
}
