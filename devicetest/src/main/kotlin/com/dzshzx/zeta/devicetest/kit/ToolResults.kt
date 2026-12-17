package com.dzshzx.zeta.devicetest.kit

import org.json.JSONArray
import org.json.JSONObject

/** 假 Claude 的一条工具结果：调用号、文字（成功时是各段文字连起来，出错时是那句话）、是否出错。 */
data class ToolResult(val id: String, val text: String, val error: Boolean) {
    companion object {
        /** 托管日志里 tool_result 那一行（user 消息）。 */
        fun of(line: JSONObject): ToolResult {
            val block = line.getJSONObject("message").getJSONArray("content").getJSONObject(0)
            val text =
                when (val content = block.opt("content")) {
                    is JSONArray ->
                        (0 until content.length())
                            .mapNotNull { content.optJSONObject(it)?.optString("text") }
                            .joinToString("\n")
                    null,
                    JSONObject.NULL -> ""
                    else -> content.toString()
                }
            return ToolResult(block.optString("tool_use_id"), text, block.optBoolean("is_error"))
        }
    }
}

/**
 * 这次测试里假 Claude 交回的全部工具结果，按先后、按调用号记。对话的 Claude Code 进程换了以后（意外退出、接着会话再起）同一份托管日志会重写，
 * 只读一次日志会丢掉前一个进程的那些，所以每次读到的都记下来。只看比 [since]（[ZetaRule] 在测试开头放的记号）新的、起的是假 Claude 的托管日志： 中枢查模型清单时另起的假
 * Claude 不调工具，混在一起也不影响。
 */
class ToolResults(private val since: String = RemoteHost.MARK) {
    private val seen = LinkedHashMap<String, ToolResult>()

    val all: List<ToolResult>
        get() = seen.values.toList()

    fun refresh(): List<ToolResult> {
        val hostsQ = Device.q(RemoteHost.hostsDir)
        val sinceQ = Device.q(since)
        val out =
            RemoteHost.run(
                    """
                    set -- ${'$'}(find $hostsQ -mindepth 2 -maxdepth 2 -name out.jsonl -newer $sinceQ 2>/dev/null)
                    [ ${'$'}# -gt 0 ] || exit 0
                    for f in ${'$'}(grep -l '"fake_claude":true' "${'$'}@" 2>/dev/null); do grep '"type":"tool_result"' "${'$'}f" || true; done
                    true
                    """
                        .trimIndent(),
                )
                .out
        for (line in out.lines().filter { it.isNotBlank() }) {
            val result = ToolResult.of(JSONObject(line))
            seen.putIfAbsent(result.id, result)
        }
        return all
    }

    /** 等到记下至少 [n] 个，返回第 [n] 个（从 1 起）。 */
    fun await(n: Int, timeoutMs: Long): ToolResult =
        waitFor("第 $n 个工具结果", timeoutMs, 300) { refresh().getOrNull(n - 1) }
}
