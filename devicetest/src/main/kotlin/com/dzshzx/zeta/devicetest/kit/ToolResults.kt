package com.dzshzx.zeta.devicetest.kit

import org.json.JSONArray
import org.json.JSONObject

/** 假 AGY 的一条工具结果：调用号、文字（成功时是各段文字连起来，出错时是那句话）、是否出错。 */
data class ToolResult(val id: String, val text: String, val error: Boolean) {
    companion object {
        /**
         * 从一条 `bridgeproto` v2 帧解析工具结果：
         * - `kind == "tool_result"`：`agybridge` 写出的结构化工具终态帧（`ToolResultBody`）；
         * - `kind == "content_delta"`：`fake-agy` 的 `mcpCall` 步骤调用 `zeta-phone-use` 后以 MCP
         *   `tools/call` JSON 结果（含 `content` 数组或 `isError` 布尔）回传的增量帧。
         */
        fun fromFrameOrNull(frame: JSONObject): ToolResult? {
            val payload = frame.optJSONObject("payload") ?: return null
            return when (frame.optString("kind")) {
                "tool_result" -> parseToolResultFrame(frame, payload)
                "content_delta" -> parseMcpDeltaFrame(frame, payload)
                else -> null
            }
        }

        private fun parseToolResultFrame(frame: JSONObject, payload: JSONObject): ToolResult {
            val id =
                payload.optString("tool_call_id").ifEmpty {
                    "tool:${frame.optString("session_id")}:${frame.optLong("seq")}:${frame.optLong("ts_ms")}"
                }
            val text =
                payload.optString("text").ifEmpty {
                    extractContentText(payload.optJSONArray("content"))
                }
            val isError = payload.optBoolean("is_error") || payload.optString("status") == "failed"
            return ToolResult(id, text, isError)
        }

        private fun parseMcpDeltaFrame(frame: JSONObject, payload: JSONObject): ToolResult? {
            if (payload.optString("block_kind") != "text") return null
            val raw = payload.optString("delta").trim()
            if (!raw.startsWith("{") || !raw.endsWith("}")) return null
            val mcp = runCatching { JSONObject(raw) }.getOrNull() ?: return null
            val content = mcp.optJSONArray("content")
            if (content == null && !mcp.has("isError")) return null
            val id =
                "mcp:${frame.optString("session_id")}:${frame.optLong("seq")}:${frame.optLong("ts_ms")}"
            val text = extractContentText(content)
            return ToolResult(id, text, mcp.optBoolean("isError"))
        }

        private fun extractContentText(array: JSONArray?): String {
            if (array == null) return ""
            return (0 until array.length())
                .mapNotNull { idx ->
                    val item = array.optJSONObject(idx) ?: return@mapNotNull null
                    item.optString("text").takeIf { it.isNotEmpty() }
                }
                .joinToString("\n")
        }
    }
}

/**
 * 这次测试里假 AGY 交回的全部工具结果，按先后、按调用号记。对话的 AGY 进程换了以后（意外退出、接着会话再起）同一份托管日志会重写，
 * 只读一次日志会丢掉前一个进程的那些，所以每次读到的都记下来。只看比 [since]（[ZetaRule] 在测试开头放的记号）新的、`harness` 为 `"agy"`
 * 的托管日志：中枢查模型清单时另起的假 AGY 不调工具，混在一起也不影响。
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
                    for f in ${'$'}(grep -l '"harness":"agy"' "${'$'}@" 2>/dev/null); do grep -E '"kind":"(tool_result|content_delta)"' "${'$'}f" || true; done
                    true
                    """
                        .trimIndent(),
                )
                .out
        for (line in out.lines().filter { it.isNotBlank() }) {
            val result = ToolResult.fromFrameOrNull(JSONObject(line)) ?: continue
            seen.putIfAbsent(result.id, result)
        }
        return all
    }

    /** 等到记下至少 [n] 个，返回第 [n] 个（从 1 起）。 */
    fun await(n: Int, timeoutMs: Long): ToolResult =
        waitFor("第 $n 个工具结果", timeoutMs, 300) { refresh().getOrNull(n - 1) }
}
