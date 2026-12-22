package com.dzshzx.zeta.devicetest.kit

import org.json.JSONArray
import org.json.JSONObject

/**
 * 假 AGY（纯 Go `tools/fake-agy`，由 `tools/devicetest` 编译进远端临时目录并经 `ZETA_AGY_BIN` 注入）： `agybridge` 经
 * `ZETA_AGY_BIN` 拉起它，启动后自动读取 `$HOME/.config/zeta-dev/fake-agy/scenario.jsonl`， 按剧本以 ACP JSON-RPC
 * 2.0 回话，并通过 `FAKE_AGY_MCP_BIN` 调用 `zeta-phone-use`。 剧本一行一轮，用 [turn] 和 [Step] 拼；[play] 放剧本，[mark]
 * 放下剧本里 `waitMark` 等的标记，[off] 撤下并结束残留进程（测试结束时 [ZetaRule] 撤）。
 */
object FakeAgy {
    val dir: String
        get() = "${RemoteHost.home}/.config/zeta-dev/fake-agy"

    /** 之后测试版起的对话都用按 [turns] 回话的假 AGY，进度从第一轮算起。 */
    fun play(vararg turns: JSONObject) {
        RemoteHost.preflight()
        val d = Device.q(dir)
        RemoteHost.sh(
            "rm -rf $d/marks $d/scenario.jsonl.turn $d/scenario.jsonl.turn.lock $d/scenario.jsonl && mkdir -p $d/marks",
        )
        RemoteHost.writeFile(
            "$dir/scenario.jsonl.tmp",
            turns.joinToString("") { "$it\n" }.toByteArray(),
        )
        RemoteHost.sh("mv $d/scenario.jsonl.tmp $d/scenario.jsonl")
    }

    fun mark(name: String) {
        val d = Device.q(dir)
        val m = Device.q("$dir/marks/$name")
        RemoteHost.sh("[ -d $d/marks ] && touch $m")
    }

    /** 生成精确匹配 [bin] 进程 `argv[0]`（遍历 proc 数字目录的 cmdline）的 shell 循环，匹配时执行 [onMatch]。 */
    internal fun matchAgyArgv0Loop(bin: String, onMatch: String): String {
        val binQ = Device.q(bin)
        // 只核对 argv[0]：devicetest-ctl 命令行参数里带 --agy-bin <path>，不能按全参数匹配
        return """
            for f in /proc/[0-9]*/cmdline; do
              IFS= read -r -d '' arg0 < "${'$'}f" 2>/dev/null || continue
              if [ "${'$'}arg0" = $binQ ]; then
                $onMatch
              fi
            done
            """
            .trimIndent()
    }

    /** 撤下假 AGY 剧本并结束本次夹具拉起的残留 fake-agy 进程。 */
    fun off() {
        if (!RemoteHost.configured) return
        val stopAgy =
            RemoteHost.agyBin?.let { bin ->
                matchAgyArgv0Loop(
                    bin,
                    "p=${'$'}{f#/proc/}; p=${'$'}{p%/cmdline}; kill \"${'$'}p\" 2>/dev/null || true",
                )
            } ?: ":"
        RemoteHost.sh("rm -rf ${Device.q(dir)}\n$stopAgy\ntrue")
    }
}

fun turn(title: String, vararg steps: JSONObject): JSONObject =
    JSONObject().put("title", title).put("steps", JSONArray(steps.toList()))

object Step {
    fun text(text: String, chunk: Int = 6, delayMs: Int = 30): JSONObject =
        JSONObject().put("text", text).put("chunk", chunk).put("delayMs", delayMs)

    fun thinking(text: String, chunk: Int = 4, delayMs: Int = 0): JSONObject =
        JSONObject().put("thinking", text).put("chunk", chunk).apply {
            if (delayMs > 0) put("delayMs", delayMs)
        }

    fun tool(
        name: String,
        title: String = name,
        kind: String = "read",
        rawInput: Map<String, Any> = emptyMap(),
        locations: List<String> = emptyList(),
        outputText: String = "",
    ): JSONObject =
        JSONObject()
            .put(
                "tool",
                JSONObject()
                    .put("name", name)
                    .put("title", title)
                    .put("kind", kind)
                    .put("status", "completed")
                    .apply {
                        if (rawInput.isNotEmpty()) put("rawInput", JSONObject(rawInput))
                        if (locations.isNotEmpty()) {
                            put(
                                "locations",
                                JSONArray(locations.map { JSONObject().put("path", it) }),
                            )
                        }
                        if (outputText.isNotEmpty()) {
                            put(
                                "content",
                                JSONArray()
                                    .put(
                                        JSONObject()
                                            .put("type", "content")
                                            .put(
                                                "content",
                                                JSONObject()
                                                    .put("type", "text")
                                                    .put("text", outputText),
                                            ),
                                    ),
                            )
                        }
                    },
            )

    fun phone(tool: String, vararg input: Pair<String, Any>): JSONObject =
        JSONObject()
            .put(
                "mcpCall",
                JSONObject().put("toolName", tool).put("arguments", JSONObject(input.toMap())),
            )

    /** 等测试放下标记 [mark]（[FakeAgy.mark]），最多 [ms] 毫秒。 */
    fun wait(mark: String, ms: Int = 60_000): JSONObject =
        JSONObject().put("waitMark", mark).put("waitMs", ms)

    fun pause(ms: Int): JSONObject = JSONObject().put("pauseMs", ms)

    /** 让当前 `session/prompt` 返回 JSON-RPC 错误（`agybridge` 随之写出失败的 `turn_result`）。 */
    fun rpcError(message: String, code: Int = -32000): JSONObject =
        JSONObject().put("rpcError", JSONObject().put("code", code).put("message", message))

    /** 假 AGY 进程立即退出（退出码 [code]），测对话的进程意外结束。 */
    fun exit(code: Int): JSONObject = JSONObject().put("exitCode", code)
}

/**
 * 这次测试里假 AGY 的托管日志（[RemoteHost.hostsDir] 下某个对话的 `out.jsonl`，格式为 `bridgeproto` v2：`bus_protocol: 2`、
 * `harness: "agy"`、`kind` 与 `payload`）。只认比 [since]（远端上的记号文件，[ZetaRule] 在测试开头放）新的、属于 `agy`
 * 的那几份，其中已经答过一轮（出现 `turn_result`）的优先：中枢查模型清单时会另起一个不发消息的假 AGY，对话答出第一轮之前选中的可能是它， 所以在那之前每次都重新找。
 */
class FakeLog(private val since: String = RemoteHost.MARK) {
    var path: String? = null
        private set

    /**
     * 日志里匹配 [grepPattern] 的各行（`bridgeproto` v2 帧），一条远端 shell 读完：已经认定的日志里有匹配行就直接读它；
     * 还没有时重新找一遍日志（[path] 跟着换）再读。找的规则见类说明。
     */
    private fun readMatching(grepPattern: String): List<JSONObject> {
        val patternQ = Device.q(grepPattern)
        val hostsQ = Device.q(RemoteHost.hostsDir)
        val sinceQ = Device.q(since)
        val pathQ = Device.q(path.orEmpty())
        val lines =
            RemoteHost.run(
                    """
                    p=$pathQ
                    if [ -z "${'$'}p" ] || ! grep -qE $patternQ "${'$'}p" 2>/dev/null; then
                      set -- ${'$'}(find $hostsQ -mindepth 2 -maxdepth 2 -name out.jsonl -newer $sinceQ 2>/dev/null)
                      [ ${'$'}# -gt 0 ] && set -- ${'$'}(grep -l '"harness":"agy"' "${'$'}@" 2>/dev/null)
                      if [ ${'$'}# -gt 0 ]; then
                        answered=${'$'}(grep -l '"kind":"turn_result"' "${'$'}@" 2>/dev/null)
                        [ -z "${'$'}answered" ] || set -- ${'$'}answered
                        p=${'$'}(ls -t "${'$'}@" | head -n 1)
                      fi
                    fi
                    [ -n "${'$'}p" ] || exit 0
                    echo "@@path ${'$'}p"
                    grep -E $patternQ "${'$'}p" || true
                    true
                    """
                        .trimIndent(),
                )
                .out
                .lines()
        lines.firstOrNull { it.startsWith("@@path ") }?.let { path = it.removePrefix("@@path ") }
        return lines.filter { it.startsWith("{") }.map(::JSONObject)
    }

    /** 日志里带 `"kind":"<kind>"` 的各帧（`bridgeproto` v2）。还没认定日志时先找。 */
    fun lines(kind: String): List<JSONObject> = readMatching("\"kind\":\"$kind\"")

    /** 等到第 [n] 轮结束（日志里第 n 个 `turn_result`），返回那一帧。 */
    fun awaitResult(n: Int, timeoutMs: Long): JSONObject =
        waitFor(
            "第 $n 轮的 turn_result（日志：${path ?: "还没有假 AGY 的日志，测试版起的可能是真的 agy"}）",
            timeoutMs,
            300,
        ) {
            lines("turn_result").getOrNull(n - 1)
        }

    /**
     * 本份日志里已收到的全部助手正文（拼接 `content_delta` 中 `block_kind == "text"` 的增量，缺省回退到 `assistant_message`）。
     */
    fun assistantText(): String {
        val deltas =
            lines("content_delta").mapNotNull { frame ->
                val payload = frame.optJSONObject("payload") ?: return@mapNotNull null
                payload.optString("delta").takeIf { payload.optString("block_kind") == "text" }
            }
        if (deltas.isNotEmpty()) return deltas.joinToString("")
        return lines("assistant_message")
            .flatMap { frame ->
                val blocks =
                    frame.optJSONObject("payload")?.optJSONArray("blocks")
                        ?: return@flatMap emptyList()
                (0 until blocks.length()).mapNotNull { idx ->
                    val blk = blocks.optJSONObject(idx) ?: return@mapNotNull null
                    blk.optString("text").takeIf { blk.optString("type") == "text" }
                }
            }
            .joinToString("")
    }

    /** 本份日志里的工具结果（兼容 `tool_result` 帧与 `fake-agy` 的 `mcpCall` 文本回传帧）。 */
    fun toolResults(): List<ToolResult> =
        readMatching("\"kind\":\"(tool_result|content_delta)\"").mapNotNull {
            ToolResult.fromFrameOrNull(it)
        }

    /** 等日志里出现第一行带 `"kind":"<kind>"` 的帧（比如一轮还没答完时的 `content_delta`），返回那一帧。 */
    fun awaitLine(kind: String, timeoutMs: Long): JSONObject =
        waitFor("假 AGY 日志里的 $kind（日志：${path ?: "还没找到"}）", timeoutMs, 300) {
            lines(kind).firstOrNull()
        }

    /** 托管这次对话的进程在远端主机上的进程号，记在日志所在目录的 `meta.json` 里；还没找到日志或没有这个文件时为 null。 */
    fun hostPid(): Int? {
        val dir = path?.substringBeforeLast('/') ?: return null
        val text = RemoteHost.run("cat ${Device.q("$dir/meta.json")} 2>/dev/null").out.trim()
        if (text.isEmpty()) return null
        return runCatching { JSONObject(text).optInt("pid").takeIf { it > 0 } }.getOrNull()
    }
}
