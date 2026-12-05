package com.dzshzx.zeta.devicetest.kit

import org.json.JSONArray
import org.json.JSONObject

/**
 * 假 Claude（tools/fake-claude/fake-claude.sh，随测试包的 assets 带过来）：测试版的 host-run 看到 Debian 里
 * ~/.config/zeta-dev/fake-claude/scenario.jsonl 就起它，按剧本回话，不连模型、不写会话记录。剧本一行一轮，步骤的写法见脚本开头； 用 [turn] 和
 * [Step] 拼。[play] 放剧本，[mark] 放下剧本里 `{"wait": 名字}` 等的标记，[off] 撤下（测试结束时 [ZetaRule] 撤）。
 */
object FakeClaude {
    val dir: String
        get() = "${Zeta.home}/.config/zeta-dev/fake-claude"

    private val script: ByteArray by lazy {
        Device.instrumentation.context.assets.open("fake-claude.sh").use { it.readBytes() }
    }

    /** 之后测试版起的对话都用按 [turns] 回话的假 Claude，进度从第一轮算起。 */
    fun play(vararg turns: JSONObject) {
        val cfg = "${Zeta.home}/.config/zeta-dev"
        Device.sh(
            "rm -rf $dir/marks $dir/scenario.jsonl.turn $dir/scenario.jsonl && mkdir -p $dir/marks",
        )
        // 脚本先于剧本落地：host-run 看到剧本时脚本已经在了
        Device.writeFile("$dir/fake-claude.sh", script, mode = "755")
        Device.writeFile(
            "$dir/scenario.jsonl.tmp",
            turns.joinToString("") { "$it\n" }.toByteArray(),
        )
        // 文件是 root 写的：交给 Linux 用户（假 Claude 以他的身份跑，要在这里记进度）
        Device.sh(
            "o=$(stat -c %u:%g ${Zeta.home}) && chown \$o $cfg && chown -R \$o $dir && mv $dir/scenario.jsonl.tmp $dir/scenario.jsonl",
        )
    }

    /** 放下剧本里 `{"wait": [name]}` 等的标记，假 Claude 接着往下走。 */
    fun mark(name: String) {
        Device.sh("[ -d $dir/marks ] && touch $dir/marks/$name")
    }

    /** 撤下假 Claude：之后起的是真的 claude，闲着的假 Claude 看到剧本没了自己退出。 */
    fun off() {
        Device.sh("rm -rf $dir")
    }
}

/** 剧本里的一轮：[title] 是 Zeta 要标题时答的标题。 */
fun turn(title: String, vararg steps: JSONObject): JSONObject =
    JSONObject().put("title", title).put("steps", JSONArray(steps.toList()))

/** 剧本的步骤，写法见 tools/fake-claude/fake-claude.sh 开头。 */
object Step {
    fun text(text: String, chunk: Int = 6, delay: Int = 30): JSONObject =
        JSONObject().put("text", text).put("chunk", chunk).put("delay", delay)

    fun thinking(text: String, chunk: Int = 4): JSONObject =
        JSONObject().put("thinking", text).put("chunk", chunk)

    /** 经 Zeta 真调一次手机工具 [tool]。 */
    fun phone(tool: String, vararg input: Pair<String, Any>): JSONObject =
        JSONObject().put("phone", tool).put("input", JSONObject(input.toMap()))

    /** 等测试放下标记 [mark]（[FakeClaude.mark]），最多 [ms] 毫秒。 */
    fun wait(mark: String, ms: Int = 60_000): JSONObject =
        JSONObject().put("wait", mark).put("ms", ms)

    fun pause(ms: Int): JSONObject = JSONObject().put("pause", ms)

    /** 这一轮出错结束。 */
    fun error(message: String, status: Int): JSONObject =
        JSONObject().put("error", message).put("status", status)

    /** 假 Claude 的进程立即退出（退出码 [code]），测对话的进程意外结束。 */
    fun exit(code: Int): JSONObject = JSONObject().put("exit", code)
}

/**
 * 这次测试里假 Claude 的托管日志（[Zeta.hosts] 下某个对话的 out.jsonl）。只认比 [since]（设备上的一个文件，[ZetaRule] 在测试开头放）新的、
 * 起的是假 Claude 的那几份，其中已经答过一轮的优先：中枢查模型清单时会另起一个不发消息的假 Claude，对话答出第一轮之前选中的可能是它， 所以在那之前每次都重新找。
 */
class FakeLog(private val since: String = ZetaRule.MARK) {
    var path: String? = null
        private set

    /**
     * 日志里带 `"type":"<type>"` 的各行，一条 shell 读完：已经认定的日志里有这种行就直接读它；还没有时重新找一遍日志（[path] 跟着换）再读。 找的规则见类说明。
     */
    private fun read(type: String): List<JSONObject> {
        val pattern = "'\"type\":\"$type\"'"
        val lines =
            Device.run(
                    """
                    p=${path.orEmpty()}
                    if [ -z "${'$'}p" ] || ! grep -q $pattern "${'$'}p"; then
                      set -- ${'$'}(find ${Zeta.hosts} -mindepth 2 -maxdepth 2 -name out.jsonl -newer $since 2>/dev/null)
                      [ ${'$'}# -gt 0 ] && set -- ${'$'}(grep -l '"fake_claude":true' "${'$'}@")
                      if [ ${'$'}# -gt 0 ]; then
                        answered=${'$'}(grep -l '"type":"result"' "${'$'}@")
                        [ -z "${'$'}answered" ] || set -- ${'$'}answered
                        p=${'$'}(ls -t "${'$'}@" | head -n 1)
                      fi
                    fi
                    [ -n "${'$'}p" ] || exit 0
                    echo "@@path ${'$'}p"
                    grep $pattern "${'$'}p"
                    true
                    """
                        .trimIndent(),
                )
                .out
                .lines()
        lines.firstOrNull { it.startsWith("@@path ") }?.let { path = it.removePrefix("@@path ") }
        return lines.filter { it.startsWith("{") }.map(::JSONObject)
    }

    /** 日志里带 `"type":"<type>"` 的各行（工具结果 tool_result 在 user 消息里面，也认得出）。还没认定日志时先找。 */
    fun lines(type: String): List<JSONObject> = read(type)

    /** 等到第 [n] 轮结束（日志里第 n 个 result），返回那一行。 */
    fun awaitResult(n: Int, timeoutMs: Long): JSONObject =
        waitFor(
            "第 $n 轮的 result（日志：${path ?: "还没有假 Claude 的日志，测试版起的可能是真的 claude"}）",
            timeoutMs,
            300,
        ) {
            read("result").getOrNull(n - 1)
        }

    /** 这次对话的全部工具结果（tool_result），按先后。 */
    fun toolResults(): List<JSONObject> = lines("tool_result")

    /** 等日志里出现第一行带 `"type":"<type>"` 的（比如一轮还没答完时的 assistant），返回那一行。 */
    fun awaitLine(type: String, timeoutMs: Long): JSONObject =
        waitFor("假 Claude 日志里的 $type（日志：${path ?: "还没找到"}）", timeoutMs, 300) {
            read(type).firstOrNull()
        }

    /** 托管这次对话的进程（假 Claude）的进程号，记在日志所在目录的 meta.json 里；还没找到日志或没有这个文件时为 null。 */
    fun hostPid(): Int? {
        val dir = path?.substringBeforeLast('/') ?: return null
        val text = Device.run("cat $dir/meta.json").out.trim()
        if (text.isEmpty()) return null
        return runCatching { JSONObject(text).optInt("pid").takeIf { it > 0 } }.getOrNull()
    }
}
