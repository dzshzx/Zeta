package com.dzshzx.zeta.core.diag

import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.i18n.Strings

/** 诊断页列出的日志文件类别，口径与核心的 `diag.files`（`helper/diag.go`）一致。 */
enum class LogKind(val code: String) {
    /** 正在跑的对话进程的标准错误输出（`~/.cache/<名字>/hosts/<标识>/err.log`）。 */
    Running("running"),

    /** 已经结束的对话进程留下的那份（host-run 存到 `~/.cache/<名字>/stderr/`）。 */
    Finished("finished"),

    /** 各工具的调试日志（核心 `diag.files` 给的，日志在哪由核心里各工具的实现定）。 */
    Debug("debug");

    /** 界面上的名字，按界面语言取。 */
    val label: String
        get() =
            when (this) {
                Running -> Strings.diagLogRunning()
                Finished -> Strings.diagLogFinished()
                Debug -> Strings.diagLogDebug()
            }
}

/**
 * 某台设备上的一个日志文件。[modified] 是毫秒；[title] 是对话标题（只有运行中的有）；[harness] 是调试日志属于哪种工具（核心给的工具名， 别的类别和不知道时为空）。
 */
data class LogFile(
    val kind: LogKind,
    val path: String,
    val size: Long,
    val modified: Long,
    val title: String = "",
    val harness: String = "",
) {
    val name: String
        get() = path.substringAfterLast('/')
}

/** 手机本机 Debian 环境查一次得到的版本号。日志文件改由核心 `diag.files` 提供。 */
data class LinuxProbe(
    val claude: String,
    val node: String,
    val debian: String,
    val agy: String = "",
    val codex: String = "",
)

/** 手机本机诊断页在 Debian 里跑的版本号探测脚本（以配置里的 Linux 用户身份）与解析纯函数。只读。 */
object DiagScripts {
    /** 看日志、打包时每个文件只取最后这么多字节（与核心 `diag.tail` 一致）。 */
    const val TAIL_BYTES = 64 * 1024

    /** 结束的对话进程留几份、调试日志列几个（与核心 `diag.files` 一致）。 */
    const val FINISHED_LIMIT = 20
    const val DEBUG_LIMIT = 30

    /** 探测手机本机 Debian 里安装的程序版本号。 */
    val PROBE: String =
        """
        PATH="${'$'}PATH:${'$'}HOME/.local/bin"
        echo "claude=${'$'}(claude --version 2>/dev/null | head -n 1)"
        echo "agy=${'$'}(agy --version 2>/dev/null | head -n 1)"
        echo "codex=${'$'}(codex --version 2>/dev/null | head -n 1)"
        echo "node=${'$'}(node --version 2>/dev/null | head -n 1)"
        echo "debian=${'$'}(cat /etc/debian_version 2>/dev/null)"
        exit 0
        """
            .trimIndent()

    fun parseProbe(stdout: String): LinuxProbe {
        var claude = ""
        var agy = ""
        var codex = ""
        var node = ""
        var debian = ""
        for (line in stdout.lineSequence()) {
            when {
                line.startsWith("claude=") ->
                    claude = line.removePrefix("claude=").trim().substringBefore(" (")
                line.startsWith("agy=") ->
                    agy = line.removePrefix("agy=").trim().substringBefore(" (")
                line.startsWith("codex=") ->
                    codex = line.removePrefix("codex=").trim().substringBefore(" (")
                line.startsWith("node=") ->
                    node = line.removePrefix("node=").trim().removePrefix("v")
                line.startsWith("debian=") -> debian = line.removePrefix("debian=").trim()
            }
        }
        return LinuxProbe(claude, node, debian, agy, codex)
    }

    /** 文件大小给人看（见 [formatBytes]）。 */
    fun size(bytes: Long): String = formatBytes(bytes)
}

/** 诊断包里的文件：名字 → 内容。全部打过码。纯函数。 */
object DiagBundle {
    /**
     * [info] 环境与权限，[log] 运行日志，[logcat] 本应用的 logcat，[tails] 所选设备各日志文件的尾部（键是
     * [LogFile]，值是内容），[hubExits] 是 `zeta-hub`
     * 子进程的退出记录（应用里总是给，没退出过也有开始计数的时刻和现在这一个已运行多久；空时不放）。同名的文件加序号区分。
     */
    fun files(
        info: String,
        log: String,
        logcat: String,
        tails: Map<LogFile, String>,
        hubExits: String = "",
    ): Map<String, String> {
        val out = LinkedHashMap<String, String>()
        out["info.txt"] = info
        out["zeta-log.txt"] = log
        out["logcat.txt"] = logcat
        if (hubExits.isNotEmpty()) out["hub-exits.txt"] = hubExits
        for ((file, text) in tails) {
            val dir = entryDir(file)
            val base =
                if (file.kind == LogKind.Running)
                    file.path.substringBeforeLast("/err.log").substringAfterLast('/') + ".log"
                else file.name
            val name = uniqueEntryName(out, dir, safeName(base))
            val note =
                if (file.size > DiagScripts.TAIL_BYTES)
                    "# 原文件 ${DiagScripts.size(file.size)}，这里只有最后 ${DiagScripts.TAIL_BYTES / 1024} KB：${file.path}\n"
                else "# ${file.path}\n"
            out[name] = note + text
        }
        return out.mapValues { (_, text) -> Redact.text(text) }
    }

    private fun entryDir(file: LogFile): String {
        val base = if (file.kind == LogKind.Debug) "debug" else "stderr"
        val prefixed = if (file.harness.isNotEmpty()) "${file.harness}-$base" else base
        return if (file.kind == LogKind.Running) "$prefixed/running" else prefixed
    }

    private fun uniqueEntryName(out: Map<String, String>, dir: String, safe: String): String {
        var name = "$dir/$safe"
        var n = 2
        while (name in out) {
            val dot = safe.lastIndexOf('.')
            name =
                if (dot > 0) "$dir/${safe.substring(0, dot)}-$n${safe.substring(dot)}"
                else "$dir/$safe-$n"
            n++
        }
        return name
    }

    /** 包里的文件名只留安全的字符。 */
    fun safeName(name: String): String =
        name.replace(Regex("[^A-Za-z0-9._-]"), "_").trim('.').ifEmpty { "file" }.take(100)
}
